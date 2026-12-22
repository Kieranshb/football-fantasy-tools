// Package app wires the data sources, model and solver together.
package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/espn"
	"github.com/Kieranshb/football-fantasy-tools/internal/lineup"
	"github.com/Kieranshb/football-fantasy-tools/internal/model"
	"github.com/Kieranshb/football-fantasy-tools/internal/scoring"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
	"github.com/Kieranshb/football-fantasy-tools/internal/weather"
)

type Options struct {
	Username string
	LeagueID string
	Season   string // default: Sleeper state
	Week     int    // default: Sleeper state
	DvPWeeks int    // trailing weeks for defense-vs-position
	Now      time.Time
	Weights  model.Weights

	Prospects  string // CSV of rookies; default is the built-in board
	Model      string // folder with a trained outlook model; see loadModel
	DraftOrder string // "record" (default) or "maxpf"
}

type Deps struct {
	Sleeper *sleeper.Client
	ESPN    *espn.Client
	Weather *weather.Client
}

type PlayerEval struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Pos      string         `json:"pos"`
	Team     string         `json:"team"`
	Opp      string         `json:"opp"`
	Kickoff  time.Time      `json:"kickoff,omitempty"`
	Base     float64        `json:"base_proj"`
	Score    float64        `json:"score"`
	Factors  []model.Factor `json:"factors"`
	Notes    string         `json:"notes"`
	Weather  string         `json:"weather"`
	Locked   bool           `json:"locked"`
	Injury   string         `json:"injury,omitempty"`
	eligible []string
}

type SlotPick struct {
	Slot   string      `json:"slot"`
	Player *PlayerEval `json:"player"`
}

type Report struct {
	League       string        `json:"league"`
	LeagueID     string        `json:"league_id"`
	Season       string        `json:"season"`
	Week         int           `json:"week"`
	Optimal      []SlotPick    `json:"optimal"`
	Current      []SlotPick    `json:"current"`
	Bench        []*PlayerEval `json:"bench"`
	OptimalTotal float64       `json:"optimal_total"`
	CurrentTotal float64       `json:"current_total"`
	StartIn      []*PlayerEval `json:"start"`
	SitOut       []*PlayerEval `json:"sit"`
	Warnings     []string      `json:"warnings,omitempty"`
}

// ErrPickLeague is returned when the user has several leagues and didn't choose.
type ErrPickLeague struct{ Leagues []sleeper.League }

func (e ErrPickLeague) Error() string {
	var b strings.Builder
	b.WriteString("you're in several leagues; pass --league <id>:\n")
	for _, l := range e.Leagues {
		kind := "redraft"
		if l.IsDynasty() {
			kind = "dynasty"
		}
		fmt.Fprintf(&b, "  %s  %s (%s)\n", l.LeagueID, l.Name, kind)
	}
	return b.String()
}

func Run(ctx context.Context, opt Options, d Deps) (*Report, error) {
	if opt.Now.IsZero() {
		opt.Now = time.Now()
	}
	if opt.DvPWeeks == 0 {
		opt.DvPWeeks = 6
	}
	rep := &Report{}
	warn := func(format string, a ...any) { rep.Warnings = append(rep.Warnings, fmt.Sprintf(format, a...)) }

	// 1-2. Season, week, league and roster.
	tm, err := loadTeam(ctx, &opt, d)
	if err != nil {
		return nil, err
	}
	league, mine := tm.league, tm.mine
	rep.Season, rep.Week = opt.Season, opt.Week
	rep.League, rep.LeagueID = league.Name, league.LeagueID
	sc := scoring.Settings(league.ScoringSettings)

	// 3. Player DB, projections, schedule (concurrently).
	var (
		players          map[string]sleeper.Player
		projs            []sleeper.StatLine
		sched            espn.Schedule
		pErr, jErr, sErr error
		wg               sync.WaitGroup
	)
	wg.Add(3)
	go func() { defer wg.Done(); players, pErr = d.Sleeper.Players(ctx) }()
	go func() { defer wg.Done(); projs, jErr = d.Sleeper.Projections(ctx, opt.Season, opt.Week) }()
	go func() { defer wg.Done(); sched, sErr = d.ESPN.Week(ctx, opt.Season, opt.Week) }()
	wg.Wait()
	if pErr != nil {
		return nil, fmt.Errorf("players: %w", pErr)
	}
	if jErr != nil {
		return nil, fmt.Errorf("projections: %w", jErr)
	}
	projByID := map[string]sleeper.StatLine{}
	for _, p := range projs {
		projByID[p.PlayerID] = p
	}
	if sErr == nil && len(sched) == 0 {
		sErr = errors.New("no games returned") // otherwise everyone looks like they're on bye
	}
	if sErr != nil {
		warn("ESPN schedule unavailable (%v): no Vegas lines, kickoff locks or weather", sErr)
		sched = scheduleFromProjections(projs)
	}

	posOf := func(id string) string { return players[id].Position }

	// 4. Defense-vs-position and first-down rates from trailing weeks of actual stats.
	var dvp *model.DvP
	weeks := trailingStats(ctx, d.Sleeper, opt, tm.nflWeek, warn)
	if len(weeks) > 0 {
		dvp = model.BuildDvP(weeks, sc, posOf)
	}
	firstDowns := model.LearnFirstDowns(weeks, posOf)

	// 5. Evaluate every active (non-taxi, non-IR) rostered player.
	inactive := toSet(mine.Taxi, mine.Reserve)
	var evals []*PlayerEval
	byID := map[string]*PlayerEval{}
	for _, id := range mine.Players {
		if inactive[id] {
			continue
		}
		pl, ok := players[id]
		if !ok {
			pl = sleeper.Player{PlayerID: id, Position: "DEF", Team: id, FantasyPositions: []string{"DEF"}}
		}
		pos := pl.Position
		elig := pl.FantasyPositions
		if len(elig) == 0 {
			elig = []string{pos}
		}
		team := pl.Team
		proj := projByID[id]
		if team == "" {
			team = proj.Team
		}
		ev := &PlayerEval{ID: id, Name: pl.Name(), Pos: pos, Team: team, Injury: pl.InjuryStatus, eligible: elig}
		ev.Base = round1(sc.Points(firstDowns.Fix(proj.Stats, pos), pos))

		if game := sched[team]; game != nil {
			ev.Opp = game.Opponent(team)
			ev.Kickoff = game.Kickoff
			ev.Locked = !game.Kickoff.IsZero() && !opt.Now.Before(game.Kickoff)
		}
		evals = append(evals, ev)
		byID[id] = ev
	}

	// 6. Weather, one lookup per home stadium.
	wxByHome := fetchWeather(ctx, d.Weather, sched, evals, warn)

	for _, ev := range evals {
		game := sched[ev.Team]
		in := model.Input{Pos: ev.Pos, Team: ev.Team, Base: ev.Base, InjuryStatus: ev.Injury, Game: game, DvPRatio: 1}
		if game != nil {
			in.Weather = wxByHome[game.Home]
			in.DvPRatio = dvp.Ratio(ev.Opp, ev.Pos)
			ev.Weather = in.Weather.String()
		}
		res := model.Evaluate(in, opt.Weights)
		ev.Score = round1(res.Score)
		ev.Factors = res.Factors
		ev.Notes = res.Notes()
	}

	// 7. Current lineup.
	var slots []string
	for _, s := range league.RosterPositions {
		if lineup.IsStartingSlot(s) {
			slots = append(slots, s)
		}
	}
	current := make([]*PlayerEval, len(slots))
	for i := range slots {
		if i < len(mine.Starters) {
			current[i] = byID[mine.Starters[i]] // "0" / unknown => nil
		}
	}

	// 8. Optimise: locked starters stay put, locked bench players can't come in.
	optimal := make([]*PlayerEval, len(slots))
	used := map[string]bool{}
	var openSlots []int
	for i := range slots {
		if p := current[i]; p != nil && p.Locked {
			optimal[i] = p
			used[p.ID] = true
		} else {
			openSlots = append(openSlots, i)
		}
	}
	var pool []*PlayerEval
	var cands []lineup.Candidate
	for _, ev := range evals {
		if used[ev.ID] || ev.Locked {
			continue
		}
		pool = append(pool, ev)
		cands = append(cands, lineup.Candidate{ID: ev.ID, Positions: ev.eligible, Score: ev.Score})
	}
	openNames := make([]string, len(openSlots))
	for k, i := range openSlots {
		openNames[k] = slots[i]
	}
	for k, j := range lineup.Solve(openNames, cands) {
		if j >= 0 {
			optimal[openSlots[k]] = pool[j]
		}
	}

	// 9. Assemble report.
	starting := map[string]bool{}
	wasStarting := map[string]bool{}
	for i, s := range slots {
		rep.Optimal = append(rep.Optimal, SlotPick{s, optimal[i]})
		rep.Current = append(rep.Current, SlotPick{s, current[i]})
		if p := optimal[i]; p != nil {
			rep.OptimalTotal += p.Score
			starting[p.ID] = true
		} else {
			warn("no eligible player for %s slot", s)
		}
		if p := current[i]; p != nil {
			rep.CurrentTotal += p.Score
			wasStarting[p.ID] = true
		}
	}
	for _, ev := range evals {
		if !starting[ev.ID] {
			rep.Bench = append(rep.Bench, ev)
		}
		if starting[ev.ID] && !wasStarting[ev.ID] {
			rep.StartIn = append(rep.StartIn, ev)
		}
		if wasStarting[ev.ID] && !starting[ev.ID] {
			rep.SitOut = append(rep.SitOut, ev)
		}
	}
	sort.Slice(rep.Bench, func(i, j int) bool { return rep.Bench[i].Score > rep.Bench[j].Score })
	rep.OptimalTotal, rep.CurrentTotal = round1(rep.OptimalTotal), round1(rep.CurrentTotal)
	for _, ev := range evals {
		if ev.Base == 0 && ev.Opp != "" && starting[ev.ID] {
			warn("%s has no projection this week", ev.Name)
		}
	}
	return rep, nil
}

type team struct {
	league  sleeper.League
	rosters []sleeper.Roster
	mine    *sleeper.Roster
	state   sleeper.State
	nflWeek int // the week Sleeper says it is; earlier weeks are final
}

// loadTeam fills in the default season and week, then finds the user's roster.
func loadTeam(ctx context.Context, opt *Options, d Deps) (*team, error) {
	st, err := d.Sleeper.State(ctx)
	if err != nil {
		return nil, fmt.Errorf("nfl state: %w", err)
	}
	if opt.Season == "" {
		opt.Season = st.Season
	}
	if opt.Week == 0 {
		opt.Week = st.Week
		if opt.Week == 0 {
			opt.Week = st.DisplayWeek
		}
	}
	t := &team{state: st, nflWeek: st.Week}
	if opt.Season < st.Season {
		t.nflWeek = 99 // a past season is all final
	}
	user, err := d.Sleeper.User(ctx, opt.Username)
	if err != nil {
		return nil, err
	}
	if t.league, err = pickLeague(ctx, d.Sleeper, user.UserID, *opt); err != nil {
		return nil, err
	}
	if t.rosters, err = d.Sleeper.Rosters(ctx, t.league.LeagueID); err != nil {
		return nil, fmt.Errorf("rosters: %w", err)
	}
	for i := range t.rosters {
		if t.rosters[i].OwnedBy(user.UserID) {
			t.mine = &t.rosters[i]
			return t, nil
		}
	}
	return nil, fmt.Errorf("no roster owned by %s in %s", opt.Username, t.league.Name)
}

func pickLeague(ctx context.Context, c *sleeper.Client, userID string, opt Options) (sleeper.League, error) {
	if opt.LeagueID != "" {
		return c.League(ctx, opt.LeagueID)
	}
	leagues, err := c.Leagues(ctx, userID, opt.Season)
	if err != nil {
		return sleeper.League{}, fmt.Errorf("leagues: %w", err)
	}
	if len(leagues) == 0 {
		return sleeper.League{}, fmt.Errorf("no %s leagues for this user", opt.Season)
	}
	if len(leagues) == 1 {
		return leagues[0], nil
	}
	var dyn []sleeper.League
	for _, l := range leagues {
		if l.IsDynasty() {
			dyn = append(dyn, l)
		}
	}
	if len(dyn) == 1 {
		return dyn[0], nil
	}
	return sleeper.League{}, ErrPickLeague{leagues}
}

func trailingStats(ctx context.Context, c *sleeper.Client, opt Options, nflWeek int,
	warn func(string, ...any)) [][]sleeper.StatLine {
	first := opt.Week - opt.DvPWeeks
	if first < 1 {
		first = 1
	}
	n := opt.Week - first
	if n <= 0 {
		return nil
	}
	weeks := make([][]sleeper.StatLine, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for k := 0; k < n; k++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			weeks[k], errs[k] = c.Stats(ctx, opt.Season, first+k, first+k < nflWeek)
		}(k)
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		warn("some stat weeks failed to load; matchup data is partial (%v)", err)
	}
	return weeks
}

func fetchWeather(ctx context.Context, w *weather.Client, sched espn.Schedule, evals []*PlayerEval,
	warn func(string, ...any)) map[string]weather.Conditions {
	homes := map[string]*espn.Game{}
	for _, ev := range evals {
		if g := sched[ev.Team]; g != nil && !ev.Locked && !g.Kickoff.IsZero() {
			homes[g.Home] = g
		}
	}
	out := map[string]weather.Conditions{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for home, g := range homes {
		wg.Add(1)
		go func(home string, g *espn.Game) {
			defer wg.Done()
			c, err := w.ForGame(ctx, home, g.Kickoff, g.Indoor)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				warn("weather for %s@%s: %v", g.Away, home, err)
				return
			}
			out[home] = c
		}(home, g)
	}
	wg.Wait()
	return out
}

// scheduleFromProjections is the fallback when ESPN is unreachable: Sleeper
// projection records carry team + opponent, so we at least know who plays whom
// (and who's on bye). Home/away and kickoff are unknown.
func scheduleFromProjections(projs []sleeper.StatLine) espn.Schedule {
	s := espn.Schedule{}
	for _, p := range projs {
		if p.Team == "" || p.Opponent == "" || s[p.Team] != nil {
			continue
		}
		g := &espn.Game{Home: p.Team, Away: p.Opponent}
		s[p.Team], s[p.Opponent] = g, g
	}
	return s
}

func toSet(lists ...[]string) map[string]bool {
	m := map[string]bool{}
	for _, l := range lists {
		for _, id := range l {
			m[id] = true
		}
	}
	return m
}

func round1(x float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 1, 64), 64)
	return v
}
