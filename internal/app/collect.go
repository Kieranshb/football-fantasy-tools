package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/outlook"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
	"github.com/Kieranshb/football-fantasy-tools/internal/store"
	"github.com/Kieranshb/football-fantasy-tools/internal/trade"
)

const (
	experts = "experts" // DynastyProcess
	trades  = "trades"  // Dynasty Dealer
)

// History is where past expert values come from. Tests replace it.
type History struct {
	CommitsURL string // GitHub API, newest first; %d is the page
	FileURL    string // %s is the commit
}

var DefaultHistory = History{
	CommitsURL: "https://api.github.com/repos/dynastyprocess/data/commits?path=files/values-players.csv&per_page=100&page=%d",
	FileURL:    "https://raw.githubusercontent.com/dynastyprocess/data/%s/files/values-players.csv",
}

// Collect saves today's players, rosters, prices and forecasts. One source
// being down doesn't stop the others: whatever failed is in the error.
func Collect(ctx context.Context, opt Options, d Deps, st *store.Store) error {
	tm, err := loadTeam(ctx, &opt, d)
	if err != nil {
		return err
	}
	season, _ := strconv.Atoi(opt.Season)
	today := time.Now().UTC()
	players, err := d.Sleeper.Players(ctx)
	if err != nil {
		return fmt.Errorf("players: %w", err)
	}
	if err := st.SavePlayers(ctx, skillPlayers(players)); err != nil {
		return fmt.Errorf("save players: %w", err)
	}
	league := tm.league.LeagueID
	if err := st.SaveLeague(ctx, store.League{ID: league, Name: tm.league.Name, Season: season, Superflex: isSuperflex(tm.league),
		MyRoster: tm.mine.RosterID}, tm.league.Previous); err != nil {
		return fmt.Errorf("save league: %w", err)
	}
	users, _ := d.Sleeper.LeagueUsers(ctx, league)
	name := teamNames(tm.rosters, users)
	var rs []store.Roster
	for _, r := range tm.rosters {
		rs = append(rs, store.Roster{ID: r.RosterID, Team: name(r.RosterID), Players: r.Players})
	}
	if err := st.SaveRosters(ctx, league, today, rs); err != nil {
		return fmt.Errorf("save rosters: %w", err)
	}

	f := d.Sleeper.F
	var errs []error
	step := func(what string, do func() error) {
		if err := do(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
	}
	step("expert prices", func() error {
		values, err := f.GetBytes(ctx, outlook.ValuesURL, time.Hour)
		if err != nil {
			return err
		}
		return saveExperts(ctx, d, st, values, today)
	})
	step("trade prices", func() error {
		raw, err := f.GetBytes(ctx, trade.ValuesURL, time.Hour)
		if err != nil {
			return err
		}
		v, err := trade.ParseValues(raw)
		if err != nil {
			return err
		}
		var ps []store.Price
		for id, x := range v.Player {
			ps = append(ps, store.Price{Asset: id, Superflex: x, OneQB: -1})
		}
		for pick, x := range v.Picks() {
			ps = append(ps, store.Price{Asset: "pick:" + pick, Superflex: x, OneQB: -1})
		}
		return st.SavePrices(ctx, trades, today, ps)
	})
	step("forecasts", func() error {
		// Weekly is plenty: they move slowly.
		if last, err := st.LastForecast(ctx, league, season+1); err != nil || today.Sub(last) < 7*24*time.Hour {
			return err
		}
		all, _, err := forecast(ctx, opt, d, tm)
		if err != nil {
			return err
		}
		var fs []store.Forecast
		for id, o := range all {
			fs = append(fs, store.Forecast{Player: id, Name: players[id].Name(), Pos: o.Pos, Next: o.Next, Years: o.Years, Star: o.Star})
		}
		return st.SaveForecasts(ctx, league, today, season+1, fs)
	})
	step("results", func() error {
		m, err := loadModel(opt, league)
		if err != nil {
			return err
		}
		stats, err := f.GetBytes(ctx, fmt.Sprintf(outlook.StatsURL, season), 12*time.Hour)
		if err != nil {
			return err
		}
		ids, err := f.GetBytes(ctx, outlook.IDsURL, 24*time.Hour)
		if err != nil {
			return err
		}
		played, err := m.Results(stats, ids)
		if err != nil {
			return err
		}
		return st.SaveOutcomes(ctx, league, season, played, seasonOver(tm.state, opt.Season))
	})
	return errors.Join(errs...)
}

// seasonOver is true once the regular season's stats can't change much more.
func seasonOver(s sleeper.State, season string) bool {
	return season < s.Season || season == s.Season && (s.SeasonType == "post" || s.SeasonType == "off")
}

func skillPlayers(all map[string]sleeper.Player) []store.Player {
	var out []store.Player
	for id, p := range all {
		switch p.Position {
		case "QB", "RB", "WR", "TE":
			out = append(out, store.Player{ID: id, Name: p.Name(), Pos: p.Position, Team: p.Team, Age: p.Age})
		}
	}
	return out
}

func saveExperts(ctx context.Context, d Deps, st *store.Store, values []byte, fallback time.Time) error {
	ids, err := d.Sleeper.F.GetBytes(ctx, outlook.IDsURL, 24*time.Hour)
	if err != nil {
		return err
	}
	day, worth, err := outlook.ExpertValues(values, ids)
	if err != nil {
		return err
	}
	if day.IsZero() {
		day = fallback
	}
	var ps []store.Price
	for id, v := range worth {
		ps = append(ps, store.Price{Asset: id, Superflex: v[0], OneQB: v[1]})
	}
	return st.SavePrices(ctx, experts, day, ps)
}

// Backfill loads what can be recovered from before the first Collect: expert
// prices since 2020, weekly rosters from every past season of the league, and
// the model's tested forecasts. Run Collect first. It skips what's already
// there, so it's safe to run again if it stops halfway.
func Backfill(ctx context.Context, opt Options, d Deps, st *store.Store, h History) error {
	tm, err := loadTeam(ctx, &opt, d)
	if err != nil {
		return err
	}
	return errors.Join(
		wrap("past forecasts", backfillForecasts(ctx, opt, tm, st)),
		wrap("past rosters", backfillRosters(ctx, d, tm, st)),
		wrap("past prices", backfillPrices(ctx, d, st, h)))
}

func wrap(what string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func backfillForecasts(ctx context.Context, opt Options, tm *team, st *store.Store) error {
	m, err := loadModel(opt, tm.league.LeagueID)
	if err != nil {
		return err
	}
	past, err := m.Backtest()
	if err != nil {
		return err
	}
	forecasts, results := map[int][]store.Forecast{}, map[int]map[string]bool{}
	for _, p := range past {
		id := "gsis:" + p.Player
		forecasts[p.Season] = append(forecasts[p.Season], store.Forecast{Player: id, Name: p.Name, Pos: p.Pos, Next: p.Next, Years: -1, Star: -1})
		if results[p.Season] == nil {
			results[p.Season] = map[string]bool{}
		}
		results[p.Season][id] = p.Starter
	}
	current, _ := strconv.Atoi(tm.state.Season)
	for season, fs := range forecasts {
		madeOn := time.Date(season, 2, 1, 0, 0, 0, 0, time.UTC)
		if err := st.SaveForecasts(ctx, "", madeOn, season, fs); err != nil {
			return err
		}
		final := season < current || seasonOver(tm.state, strconv.Itoa(season))
		if err := st.SaveOutcomes(ctx, "", season, results[season], final); err != nil {
			return err
		}
	}
	return nil
}

func backfillRosters(ctx context.Context, d Deps, tm *team, st *store.Store) error {
	have, err := st.RosterDays(ctx, tm.league.LeagueID)
	if err != nil {
		return err
	}
	users, _ := d.Sleeper.LeagueUsers(ctx, tm.league.LeagueID)
	name := teamNames(tm.rosters, users) // roster numbers carry over from season to season
	l, saved := tm.league, 0
	for {
		season := l.SeasonYear()
		last := 17
		if l.Season == tm.state.Season {
			last = min(last, tm.state.Week-1)
		}
		for week := 1; week <= last; week++ {
			day := weekEnd(season, week)
			if have[day.Format("2006-01-02")] || day.After(time.Now()) {
				continue
			}
			ws, err := d.Sleeper.Matchups(ctx, l.LeagueID, week)
			if err != nil {
				return err
			}
			var rs []store.Roster
			for _, w := range ws {
				if len(w.Players) > 0 {
					rs = append(rs, store.Roster{ID: w.RosterID, Team: name(w.RosterID), Players: w.Players})
				}
			}
			if err := st.SaveRosters(ctx, tm.league.LeagueID, day, rs); err != nil {
				return err
			}
			saved++
		}
		if l.Previous == "" || l.Previous == "0" {
			log.Printf("backfill: %d past weeks of rosters", saved)
			return nil
		}
		prev, err := d.Sleeper.League(ctx, l.Previous)
		if err != nil {
			return err
		}
		if prev.LeagueID == "" { // deleted
			return nil
		}
		l = prev
	}
}

// weekEnd is the Monday that closes an NFL week. Week 1 starts the Thursday
// after Labor Day, the first Monday of September.
func weekEnd(season, week int) time.Time {
	d := time.Date(season, 9, 1, 0, 0, 0, 0, time.UTC)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	return d.AddDate(0, 0, 7*week)
}

func backfillPrices(ctx context.Context, d Deps, st *store.Store, h History) error {
	have, err := st.PriceDays(ctx, experts)
	if err != nil {
		return err
	}
	saved, skipped := 0, 0
	for page := 1; ; page++ {
		var commits []struct {
			SHA    string `json:"sha"`
			Commit struct {
				Committer struct {
					Date time.Time `json:"date"`
				} `json:"committer"`
			} `json:"commit"`
		}
		if err := d.Sleeper.F.GetJSON(ctx, fmt.Sprintf(h.CommitsURL, page), 0, &commits); err != nil {
			return err
		}
		if len(commits) == 0 {
			break
		}
		for _, c := range commits {
			// The prices are dated the day they were gathered, which is the
			// day of the commit or just before.
			day := c.Commit.Committer.Date
			if have[day.Format("2006-01-02")] || have[day.AddDate(0, 0, -1).Format("2006-01-02")] {
				continue
			}
			b, err := d.Sleeper.F.GetBytes(ctx, fmt.Sprintf(h.FileURL, c.SHA), 0)
			if err != nil {
				return err
			}
			if err := saveExperts(ctx, d, st, b, day); err != nil {
				if ctx.Err() != nil {
					return err
				}
				skipped++ // the oldest files have no player IDs
				continue
			}
			if saved++; saved%50 == 0 {
				log.Printf("backfill: %d price snapshots so far", saved)
			}
		}
	}
	log.Printf("backfill: %d price snapshots, %d too old to use", saved, skipped)
	return nil
}
