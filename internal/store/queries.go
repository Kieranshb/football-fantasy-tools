package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Mover is a player whose expert value changed.
type Mover struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Pos    string  `json:"pos"`
	Team   string  `json:"team"`
	Age    float64 `json:"age"`
	Before float64 `json:"before"`
	Now    float64 `json:"now"`
	Change float64 `json:"change"`
	Status string  `json:"status"` // "mine", "free agent" or "taken"
	Owner  string  `json:"owner,omitempty"`
}

type Movers struct {
	From    string  `json:"from"`
	To      string  `json:"to"`
	Risers  []Mover `json:"risers"`
	Fallers []Mover `json:"fallers"`
}

// Movers compares the newest expert values with those at least days earlier.
func (s *Store) Movers(ctx context.Context, l League, days, limit int) (Movers, error) {
	out := Movers{Risers: []Mover{}, Fallers: []Mover{}}
	var from, to sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		SELECT (SELECT max(day) FROM prices WHERE source = 'experts' AND day <= m.d - $1::int), m.d
		FROM (SELECT max(day) AS d FROM prices WHERE source = 'experts') m`, days).Scan(&from, &to)
	if err != nil || !from.Valid || !to.Valid {
		return out, err
	}
	out.From, out.To = date(from.Time), date(to.Time)
	rows, err := s.db.QueryContext(ctx, `
		WITH value AS (
			SELECT asset, day, CASE WHEN $4 THEN superflex ELSE one_qb END AS v
			FROM prices WHERE source = 'experts' AND day IN ($1, $2)
		), change AS (
			SELECT asset, coalesce(max(v) FILTER (WHERE day = $1), 0) AS before, coalesce(max(v) FILTER (WHERE day = $2), 0) AS now
			FROM value GROUP BY asset
		), held AS (
			SELECT p AS player, roster_id, team FROM rosters, unnest(players) AS p
			WHERE league = $3 AND day = (SELECT max(day) FROM rosters WHERE league = $3)
		)
		SELECT c.asset, pl.name, pl.pos, pl.team, pl.age, c.before, c.now, c.now - c.before,
			CASE WHEN h.player IS NULL THEN 'free agent' WHEN h.roster_id = $5 THEN 'mine' ELSE 'taken' END, coalesce(h.team, '')
		FROM change c JOIN players pl ON pl.id = c.asset LEFT JOIN held h ON h.player = c.asset
		WHERE c.now <> c.before
		ORDER BY c.now - c.before DESC, c.asset`,
		out.From, out.To, l.ID, l.Superflex, l.MyRoster)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var all []Mover
	for rows.Next() {
		var m Mover
		if err := rows.Scan(&m.ID, &m.Name, &m.Pos, &m.Team, &m.Age, &m.Before, &m.Now, &m.Change, &m.Status, &m.Owner); err != nil {
			return out, err
		}
		all = append(all, m)
	}
	// Cap each group separately, so big names elsewhere don't crowd out my
	// players and free agents.
	keep := func(m Mover, seen map[string]int) bool {
		seen[m.Status]++
		return seen[m.Status] <= limit
	}
	up, down := map[string]int{}, map[string]int{}
	for i := range all {
		if m := all[i]; m.Change > 0 && keep(m, up) {
			out.Risers = append(out.Risers, m)
		}
		if m := all[len(all)-1-i]; m.Change < 0 && keep(m, down) {
			out.Fallers = append(out.Fallers, m)
		}
	}
	return out, rows.Err()
}

// TeamDay is one team's total expert value on one day. Picks aren't included,
// because Sleeper doesn't say who held them in the past.
type TeamDay struct {
	Day   string  `json:"day"`
	Value float64 `json:"value"`
	Rank  int     `json:"rank"`
}

type TeamHistory struct {
	RosterID int       `json:"roster_id"`
	Team     string    `json:"team"`
	Mine     bool      `json:"mine"`
	Days     []TeamDay `json:"days"`
}

func (s *Store) TeamValues(ctx context.Context, l League) ([]TeamHistory, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH days AS (
			SELECT d.day, (SELECT max(p.day) FROM prices p WHERE p.source = 'experts' AND p.day <= d.day AND p.day > d.day - 60) AS priced
			FROM (SELECT DISTINCT day FROM rosters WHERE league = $1) d
		), total AS (
			SELECT r.day, r.roster_id, sum(coalesce(CASE WHEN $2 THEN p.superflex ELSE p.one_qb END, 0)) AS v
			FROM rosters r JOIN days ON days.day = r.day AND days.priced IS NOT NULL
			CROSS JOIN LATERAL unnest(r.players) AS pl
			LEFT JOIN prices p ON p.source = 'experts' AND p.day = days.priced AND p.asset = pl
			WHERE r.league = $1 GROUP BY r.day, r.roster_id
		)
		SELECT day, roster_id, v, rank() OVER (PARTITION BY day ORDER BY v DESC),
			(SELECT team FROM rosters n WHERE n.league = $1 AND n.roster_id = total.roster_id ORDER BY n.day DESC LIMIT 1)
		FROM total ORDER BY roster_id, day`, l.ID, l.Superflex)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamHistory{}
	for rows.Next() {
		var day time.Time
		var id int
		var d TeamDay
		var team string
		if err := rows.Scan(&day, &id, &d.Value, &d.Rank, &team); err != nil {
			return nil, err
		}
		d.Day = date(day)
		if len(out) == 0 || out[len(out)-1].RosterID != id {
			out = append(out, TeamHistory{RosterID: id, Team: team, Mine: id == l.MyRoster})
		}
		t := &out[len(out)-1]
		t.Days = append(t.Days, d)
	}
	return out, rows.Err()
}

// Bucket compares what the model said with what happened, for players it gave
// similar chances.
type Bucket struct {
	Label  string  `json:"label"`
	Count  int     `json:"count"`
	Said   float64 `json:"said"`
	Actual float64 `json:"actual"`
}

type SeasonScore struct {
	Season  int     `json:"season"`
	Players int     `json:"players"`
	Skill   float64 `json:"skill"` // 0 = guessing the average, 1 = perfect
	Live    bool    `json:"live"`  // a real forecast, not a test on past seasons
	Final   bool    `json:"final"`
}

type Call struct {
	Season int     `json:"season"`
	Name   string  `json:"name"`
	Pos    string  `json:"pos"`
	Said   float64 `json:"said"`
}

type ReportCard struct {
	Seasons   []SeasonScore `json:"seasons"`
	Buckets   []Bucket      `json:"buckets"`
	Misses    []Call        `json:"misses"`    // confident, but he didn't start
	Surprises []Call        `json:"surprises"` // written off, but he did
}

// scored joins each season's last forecast before results came in to those
// results. A live season replaces the built-in test for the same year.
const scored = `
	WITH picked AS (
		SELECT for_season, league, max(made_on) AS made_on,
			row_number() OVER (PARTITION BY for_season ORDER BY league DESC) AS n
		FROM forecasts f WHERE league IN ('', $1) AND made_on < make_date(for_season, 9, 15) -- before it could be known
			AND EXISTS (SELECT 1 FROM outcomes o WHERE o.league = f.league AND o.season = f.for_season)
		GROUP BY for_season, league
	), done AS (
		SELECT league, season, bool_and(final) AS final FROM outcomes GROUP BY league, season
	), scored AS (
		SELECT f.for_season AS season, f.name, f.pos, f.next_year AS said, coalesce(o.starter, false) AS starter, f.league <> '' AS live, done.final
		FROM picked JOIN forecasts f USING (for_season, league, made_on)
		JOIN done ON done.league = f.league AND done.season = f.for_season
		LEFT JOIN outcomes o ON o.league = f.league AND o.season = f.for_season AND o.player = f.player
		WHERE picked.n = 1
	) `

func (s *Store) ReportCard(ctx context.Context, league string, limit int) (ReportCard, error) {
	out := ReportCard{Seasons: []SeasonScore{}, Buckets: []Bucket{}, Misses: []Call{}, Surprises: []Call{}}
	err := s.each(ctx, func(scan func(...any) error) error {
		var x SeasonScore
		if err := scan(&x.Season, &x.Players, &x.Skill, &x.Live, &x.Final); err != nil {
			return err
		}
		out.Seasons = append(out.Seasons, x)
		return nil
	}, scored+`, avg AS (SELECT season, avg(starter::int) AS rate FROM scored GROUP BY season)
		SELECT season, count(*), coalesce(1 - avg((said - starter::int) ^ 2) / nullif(avg((rate - starter::int) ^ 2), 0), 0), bool_or(live), bool_and(final)
		FROM scored JOIN avg USING (season) GROUP BY season ORDER BY season`, league)
	if err != nil {
		return out, err
	}
	err = s.each(ctx, func(scan func(...any) error) error {
		var x Bucket
		if err := scan(&x.Label, &x.Count, &x.Said, &x.Actual); err != nil {
			return err
		}
		out.Buckets = append(out.Buckets, x)
		return nil
	}, scored+`SELECT (b * 20) || '-' || (b * 20 + 20) || '%', count(*), avg(said), avg(starter::int)
		FROM (SELECT *, least(4, floor(said * 5)::int) AS b FROM scored WHERE final) t GROUP BY b ORDER BY b`, league)
	if err != nil {
		return out, err
	}
	for _, q := range []struct {
		into *[]Call
		sql  string
	}{
		{&out.Misses, `SELECT season, name, pos, said FROM scored WHERE final AND NOT starter ORDER BY said DESC, name LIMIT $2`},
		{&out.Surprises, `SELECT season, name, pos, said FROM scored WHERE final AND starter ORDER BY said, name LIMIT $2`},
	} {
		if err := s.each(ctx, func(scan func(...any) error) error {
			var c Call
			if err := scan(&c.Season, &c.Name, &c.Pos, &c.Said); err != nil {
				return err
			}
			*q.into = append(*q.into, c)
			return nil
		}, scored+q.sql, league, limit); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *Store) each(ctx context.Context, row func(scan func(...any) error) error, q string, args ...any) error {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ErrNoLeague means nothing has been collected yet, or the ID is wrong.
var ErrNoLeague = errors.New("league not found")

// League finds one by ID, or the only one there is if id is empty.
func (s *Store) League(ctx context.Context, id string) (League, error) {
	ls, err := s.Leagues(ctx)
	if err != nil {
		return League{}, err
	}
	for _, l := range ls {
		if l.ID == id || id == "" && len(ls) == 1 {
			return l, nil
		}
	}
	return League{}, ErrNoLeague
}
