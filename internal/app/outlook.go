package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/lineup"
	"github.com/Kieranshb/football-fantasy-tools/internal/outlook"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

type OutlookRow struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Team  string  `json:"team"`
	Age   float64 `json:"age"`
	Owner string  `json:"owner,omitempty"`
	outlook.Outlook
}

type OutlookReport struct {
	League     string       `json:"league"`
	Season     string       `json:"season"`
	Mine       []OutlookRow `json:"mine"`
	FreeAgents []OutlookRow `json:"free_agents"`
	Buy        []OutlookRow `json:"buy"`  // others' players the model likes more than the market
	Sell       []OutlookRow `json:"sell"` // yours the market likes more than the model
	NoRead     []string     `json:"no_read,omitempty"`
	Warnings   []string     `json:"warnings,omitempty"`
}

// Outlook forecasts every player in the league for the next three seasons.
func Outlook(ctx context.Context, opt Options, d Deps, limit int) (*OutlookReport, error) {
	tm, err := loadTeam(ctx, &opt, d)
	if err != nil {
		return nil, err
	}
	players, err := d.Sleeper.Players(ctx)
	if err != nil {
		return nil, fmt.Errorf("players: %w", err)
	}
	rep := &OutlookReport{League: tm.league.Name, Season: opt.Season}
	all, warnings, err := forecast(ctx, opt, d, tm)
	if err != nil {
		return nil, err
	}
	rep.Warnings = warnings
	users, _ := d.Sleeper.LeagueUsers(ctx, tm.league.LeagueID) // falls back to "Team n"
	rep.fill(all, players, tm.rosters, tm.mine.RosterID, teamNames(tm.rosters, users), limit)
	return rep, nil
}

// forecast runs the outlook model on this season's stats, by Sleeper ID.
func forecast(ctx context.Context, opt Options, d Deps, tm *team) (all map[string]outlook.Outlook, warnings []string, err error) {
	m, err := loadModel(opt, tm.league.LeagueID)
	if err != nil {
		return nil, nil, err
	}
	if opt.Season != strconv.Itoa(m.Season) {
		return nil, nil, fmt.Errorf("the outlook model was trained for %d; run: python training/train.py --season %s --league %s", m.Season, opt.Season, tm.league.LeagueID)
	}
	f := d.Sleeper.F
	stats, err := f.GetBytes(ctx, fmt.Sprintf(outlook.StatsURL, m.Season), 12*time.Hour)
	if err != nil {
		return nil, nil, err
	}
	ids, err := f.GetBytes(ctx, outlook.IDsURL, 24*time.Hour)
	if err != nil {
		return nil, nil, err
	}
	if diff := m.Mismatch(tm.league.ScoringSettings, tm.league.RosterPositions, tm.league.TotalRosters); len(diff) > 0 {
		warnings = append(warnings, fmt.Sprintf("these forecasts are for a league with different %s. For your own, run: python training/train.py --season %s --league %s",
			strings.Join(diff, ", "), opt.Season, tm.league.LeagueID))
	}
	values, vErr := f.GetBytes(ctx, outlook.ValuesURL, 24*time.Hour)
	all, err = m.BySleeperID(stats, ids, values, isSuperflex(tm.league))
	if all == nil {
		return nil, nil, err
	}
	if vErr != nil {
		err = vErr
	}
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("forecasts use stats alone, without expert values (%v)", err))
	}
	return all, warnings, nil
}

// loadModel prefers the folder given, then one trained for this league, then
// the built-in model.
func loadModel(opt Options, leagueID string) (*outlook.Model, error) {
	if opt.Model != "" {
		return outlook.Load(opt.Model)
	}
	dir := filepath.Join("models", leagueID)
	if _, err := os.Stat(filepath.Join(dir, "model.json")); err == nil {
		return outlook.Load(dir)
	}
	return outlook.Load("")
}

func (rep *OutlookReport) fill(all map[string]outlook.Outlook, players map[string]sleeper.Player, rosters []sleeper.Roster, mine int, name func(int) string, limit int) {
	owner := map[string]int{}
	for _, r := range rosters {
		for _, id := range r.Players {
			owner[id] = r.RosterID
			if _, ok := all[id]; !ok && r.RosterID == mine {
				rep.NoRead = append(rep.NoRead, players[id].Name())
			}
		}
	}
	for id, o := range all {
		p := players[id]
		row := OutlookRow{ID: id, Name: p.Name(), Team: p.Team, Age: p.Age, Outlook: o}
		who, owned := owner[id]
		switch {
		case owned && who == mine:
			rep.Mine = append(rep.Mine, row)
			if o.Gap() <= -8 {
				rep.Sell = append(rep.Sell, row)
			}
		case !owned:
			if p.Team != "" {
				rep.FreeAgents = append(rep.FreeAgents, row)
			}
		case o.Gap() >= 8:
			row.Owner = name(who)
			rep.Buy = append(rep.Buy, row)
		}
	}
	by := func(rows []OutlookRow, key func(OutlookRow) float64) {
		sort.Slice(rows, func(i, j int) bool {
			if a, b := key(rows[i]), key(rows[j]); a != b {
				return a > b
			}
			return rows[i].ID < rows[j].ID
		})
	}
	years := func(r OutlookRow) float64 { return r.Years }
	by(rep.Mine, years)
	by(rep.FreeAgents, years)
	by(rep.Buy, func(r OutlookRow) float64 { return r.Next })
	by(rep.Sell, func(r OutlookRow) float64 { return float64(-r.Gap()) })
	rep.FreeAgents = rep.FreeAgents[:min(limit, len(rep.FreeAgents))]
	rep.Buy = rep.Buy[:min(limit, len(rep.Buy))]
	sort.Strings(rep.NoRead)
}

func isSuperflex(l sleeper.League) bool {
	n := 0
	for _, s := range l.RosterPositions {
		for _, p := range lineup.Eligible[s] {
			if p == "QB" {
				n++
			}
		}
	}
	return n > 1
}
