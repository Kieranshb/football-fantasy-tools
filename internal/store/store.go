// Package store keeps the history that Sleeper and the value sites don't:
// prices, rosters and forecasts, day by day, in Postgres.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"time"

	"github.com/lib/pq"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct{ db *sql.DB }

// Open connects and brings the schema up to date. It waits up to 30 seconds,
// because in Docker the database often starts after the app.
func Open(ctx context.Context, url string) (*Store, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	for try := 0; ; try++ {
		if err = db.PingContext(ctx); err == nil {
			break
		}
		if try == 30 || ctx.Err() != nil {
			db.Close()
			return nil, fmt.Errorf("database: %w", err)
		}
		time.Sleep(time.Second)
	}
	s := &Store{db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("database schema: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) migrate(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		// The lock stops two copies of the app migrating at once.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(72601)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS migrations (name text PRIMARY KEY, applied timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		files, err := fs.Glob(migrations, "migrations/*.sql") // sorted by name
		if err != nil {
			return err
		}
		for _, f := range files {
			var done bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM migrations WHERE name = $1)`, f).Scan(&done); err != nil {
				return err
			}
			if done {
				continue
			}
			b, err := migrations.ReadFile(f)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, string(b)); err != nil {
				return fmt.Errorf("%s: %w", f, err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO migrations (name) VALUES ($1)`, f); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type Player struct {
	ID, Name, Pos, Team string
	Age                 float64
}

func (s *Store) SavePlayers(ctx context.Context, ps []Player) error {
	var id, name, pos, team []string
	var age []float64
	for _, p := range ps {
		id, name, pos, team, age = append(id, p.ID), append(name, p.Name), append(pos, p.Pos), append(team, p.Team), append(age, p.Age)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO players (id, name, pos, team, age)
		SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::real[])
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, pos = excluded.pos, team = excluded.team, age = excluded.age`,
		pq.Array(id), pq.Array(name), pq.Array(pos), pq.Array(team), pq.Array(age))
	return err
}

// Price is one asset's value on one day. OneQB is negative when the source
// doesn't give one.
type Price struct {
	Asset     string
	Superflex float64
	OneQB     float64
}

func (s *Store) SavePrices(ctx context.Context, source string, day time.Time, ps []Price) error {
	var asset []string
	var sf, one []float64
	for _, p := range ps {
		asset, sf, one = append(asset, p.Asset), append(sf, p.Superflex), append(one, p.OneQB)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO prices (source, day, asset, superflex, one_qb)
		SELECT $1, $2, a, sf, CASE WHEN o >= 0 THEN o END FROM unnest($3::text[], $4::real[], $5::real[]) AS t (a, sf, o)
		ON CONFLICT (source, day, asset) DO UPDATE SET superflex = excluded.superflex, one_qb = excluded.one_qb`,
		source, date(day), pq.Array(asset), pq.Array(sf), pq.Array(one))
	return err
}

// PriceDays lists the days already saved for a source.
func (s *Store) PriceDays(ctx context.Context, source string) (map[string]bool, error) {
	return s.days(ctx, `SELECT DISTINCT day FROM prices WHERE source = $1`, source)
}

func (s *Store) RosterDays(ctx context.Context, league string) (map[string]bool, error) {
	return s.days(ctx, `SELECT DISTINCT day FROM rosters WHERE league = $1`, league)
}

func (s *Store) days(ctx context.Context, q string, args ...any) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out[date(d)] = true
	}
	return out, rows.Err()
}

type League struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Season    int    `json:"season"`
	Superflex bool   `json:"superflex"`
	MyRoster  int    `json:"my_roster"`
}

// SaveLeague records the league. previous is last season's ID: when Sleeper
// rolls a league over to a new ID, its history moves with it.
func (s *Store) SaveLeague(ctx context.Context, l League, previous string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO leagues (id, name, season, superflex, my_roster) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, season = excluded.season, superflex = excluded.superflex, my_roster = excluded.my_roster`,
			l.ID, l.Name, l.Season, l.Superflex, l.MyRoster); err != nil {
			return err
		}
		if previous == "" || previous == l.ID {
			return nil
		}
		for _, q := range []string{
			`UPDATE rosters SET league = $1 WHERE league = $2`,
			`UPDATE forecasts SET league = $1 WHERE league = $2`,
			`UPDATE outcomes SET league = $1 WHERE league = $2`,
		} {
			if _, err := tx.ExecContext(ctx, q, l.ID, previous); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM leagues WHERE id = $1`, previous)
		return err
	})
}

func (s *Store) Leagues(ctx context.Context) ([]League, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, season, superflex, my_roster FROM leagues ORDER BY season DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []League{}
	for rows.Next() {
		var l League
		if err := rows.Scan(&l.ID, &l.Name, &l.Season, &l.Superflex, &l.MyRoster); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

type Roster struct {
	ID      int
	Team    string
	Players []string
}

func (s *Store) SaveRosters(ctx context.Context, league string, day time.Time, rs []Roster) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, r := range rs {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO rosters (league, day, roster_id, team, players) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (league, day, roster_id) DO UPDATE SET team = excluded.team, players = excluded.players`,
				league, date(day), r.ID, r.Team, pq.Array(r.Players)); err != nil {
				return err
			}
		}
		return nil
	})
}

type Forecast struct {
	Player, Name, Pos string
	Next              float64
	Years, Star       float64 // negative if not forecast
}

func (s *Store) SaveForecasts(ctx context.Context, league string, madeOn time.Time, forSeason int, fs []Forecast) error {
	var id, name, pos []string
	var next, years, star []float64
	for _, f := range fs {
		id, name, pos = append(id, f.Player), append(name, f.Name), append(pos, f.Pos)
		next, years, star = append(next, f.Next), append(years, f.Years), append(star, f.Star)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO forecasts (league, made_on, for_season, player, name, pos, next_year, years, star)
		SELECT $1, $2, $3, i, n, p, x, CASE WHEN y >= 0 THEN y END, CASE WHEN z >= 0 THEN z END
		FROM unnest($4::text[], $5::text[], $6::text[], $7::real[], $8::real[], $9::real[]) AS t (i, n, p, x, y, z)
		ON CONFLICT (league, for_season, made_on, player) DO UPDATE SET next_year = excluded.next_year, years = excluded.years, star = excluded.star`,
		league, date(madeOn), forSeason, pq.Array(id), pq.Array(name), pq.Array(pos), pq.Array(next), pq.Array(years), pq.Array(star))
	return err
}

// SaveOutcomes replaces a season's results: played maps everyone who appeared
// to whether he had a starter season.
func (s *Store) SaveOutcomes(ctx context.Context, league string, season int, played map[string]bool, final bool) error {
	var id []string
	var ok []bool
	for p, starter := range played {
		id, ok = append(id, p), append(ok, starter)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM outcomes WHERE league = $1 AND season = $2`, league, season); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO outcomes (league, season, player, starter, final)
			SELECT $1, $2, i, s, $3 FROM unnest($4::text[], $5::bool[]) AS t (i, s)`,
			league, season, final, pq.Array(id), pq.Array(ok))
		return err
	})
}

func date(t time.Time) string { return t.Format("2006-01-02") }

// LastForecast is when a season was last forecast, or the zero time.
func (s *Store) LastForecast(ctx context.Context, league string, forSeason int) (time.Time, error) {
	var t sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT max(made_on) FROM forecasts WHERE league = $1 AND for_season = $2`, league, forSeason).Scan(&t)
	return t.Time, err
}

// LastCollected is the newest roster day, or the zero time.
func (s *Store) LastCollected(ctx context.Context) (time.Time, error) {
	var t sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT max(day) FROM rosters`).Scan(&t)
	return t.Time, err
}
