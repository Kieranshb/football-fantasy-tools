package app

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/Kieranshb/football-fantasy-tools/internal/analysis"
	"github.com/Kieranshb/football-fantasy-tools/internal/model"
	"github.com/Kieranshb/football-fantasy-tools/internal/prospects"
	"github.com/Kieranshb/football-fantasy-tools/internal/scoring"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// TeamReport is the roster-building view behind the gaps and adds commands.
type TeamReport struct {
	League   string         `json:"league"`
	Season   string         `json:"season"`
	Week     int            `json:"week"`
	Gaps     analysis.Gaps  `json:"gaps"`
	Adds     analysis.Adds  `json:"adds"`
	Draft    analysis.Draft `json:"draft"`
	Warnings []string       `json:"warnings,omitempty"`
}

// Analyze fetches the whole season so far and compares every roster.
func Analyze(ctx context.Context, opt Options, d Deps, limit int) (*TeamReport, error) {
	tm, err := loadTeam(ctx, &opt, d)
	if err != nil {
		return nil, err
	}
	rep := &TeamReport{League: tm.league.Name, Season: opt.Season, Week: opt.Week}
	warn := func(format string, a ...any) { rep.Warnings = append(rep.Warnings, fmt.Sprintf(format, a...)) }

	var (
		players                map[string]sleeper.Player
		projs, season          []sleeper.StatLine
		adds                   map[string]int
		users                  []sleeper.LeagueUser
		weeks                  [][]sleeper.StatLine
		pErr, jErr, sErr, aErr error
		uErr, tErr, bErr       error
		traded                 []sleeper.TradedPick
		bracket                []sleeper.BracketGame
		wg                     sync.WaitGroup
	)
	do := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	do(func() { players, pErr = d.Sleeper.Players(ctx) })
	do(func() { projs, jErr = d.Sleeper.Projections(ctx, opt.Season, opt.Week) })
	do(func() { season, sErr = d.Sleeper.SeasonProjections(ctx, opt.Season) })
	do(func() { adds, aErr = d.Sleeper.Trending(ctx, 72, 200) })
	do(func() { users, uErr = d.Sleeper.LeagueUsers(ctx, tm.league.LeagueID) })
	do(func() { traded, tErr = d.Sleeper.TradedPicks(ctx, tm.league.LeagueID) })
	do(func() { bracket, bErr = d.Sleeper.WinnersBracket(ctx, tm.league.LeagueID) })
	do(func() {
		all := opt
		all.DvPWeeks = opt.Week // every week so far
		weeks = trailingStats(ctx, d.Sleeper, all, tm.nflWeek, warn)
	})
	wg.Wait()
	if pErr != nil {
		return nil, fmt.Errorf("players: %w", pErr)
	}
	for what, err := range map[string]error{"weekly projections": jErr, "dynasty rankings": sErr, "trending adds": aErr, "team names": uErr,
		"traded picks": tErr, "playoff bracket": bErr} {
		if err != nil {
			warn("%s unavailable (%v)", what, err)
		}
	}

	sc := scoring.Settings(tm.league.ScoringSettings)
	posOf := func(id string) string { return players[id].Position }
	fds := model.LearnFirstDowns(weeks, posOf)
	proj := map[string]float64{}
	for _, l := range projs {
		pos := posOf(l.PlayerID)
		proj[l.PlayerID] = sc.Points(fds.Fix(l.Stats, pos), pos)
	}

	in := analysis.Input{League: tm.league, Rosters: tm.rosters, Mine: *tm.mine, Players: players,
		Weeks: weeks, Season: season, Proj: proj, Adds: adds, TeamName: teamNames(tm.rosters, users)}
	rep.Gaps = analysis.FindGaps(in)
	rep.Adds = analysis.FindAdds(in, limit)

	rookieModel, err := loadModel(opt, tm.league.LeagueID)
	if err != nil {
		return nil, err
	}
	year, _ := strconv.Atoi(opt.Season)
	class, err := prospects.Load(opt.Prospects, strconv.Itoa(year+1))
	if err != nil {
		if opt.Prospects != "" {
			return nil, err
		}
		warn("%v", err)
	}
	if opt.Prospects == "" && !isSuperflex(tm.league) {
		warn("the built-in rookie board is for superflex leagues, so quarterbacks rank too high for yours; use -prospects")
	}
	rep.Draft = analysis.PlanDraft(in, year, opt.DraftOrder == "maxpf", traded, bracket, class, rep.Gaps, rookieModel.RookieOdds)
	return rep, nil
}

func teamNames(rosters []sleeper.Roster, users []sleeper.LeagueUser) func(int) string {
	byUser := map[string]string{}
	for _, u := range users {
		byUser[u.UserID] = u.DisplayName
		if t := u.Metadata.TeamName; t != "" {
			byUser[u.UserID] = fmt.Sprintf("%s (%s)", t, u.DisplayName)
		}
	}
	return func(id int) string {
		for _, r := range rosters {
			if r.RosterID == id && byUser[r.OwnerID] != "" {
				return byUser[r.OwnerID]
			}
		}
		return fmt.Sprintf("Team %d", id)
	}
}
