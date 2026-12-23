package app

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/analysis"
	"github.com/Kieranshb/football-fantasy-tools/internal/lineup"
	"github.com/Kieranshb/football-fantasy-tools/internal/outlook"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
	"github.com/Kieranshb/football-fantasy-tools/internal/trade"
)

type TradeReport struct {
	League   string        `json:"league"`
	Season   string        `json:"season"`
	Judged   *trade.Trade  `json:"judged,omitempty"`
	Ideas    []trade.Trade `json:"ideas,omitempty"`
	Warnings []string      `json:"warnings,omitempty"`
	Credit   string        `json:"credit"`
}

// BadInput is a mistake in what the user asked for, so its message is meant for
// them.
type BadInput string

func (b BadInput) Error() string { return string(b) }

// Trade judges the trade described by give and get, or suggests some if both
// are empty.
func Trade(ctx context.Context, opt Options, d Deps, give, get string, limit int) (*TradeReport, error) {
	if (give == "") != (get == "") {
		return nil, fmt.Errorf("use -give and -get together, or neither for ideas")
	}
	tm, err := loadTeam(ctx, &opt, d)
	if err != nil {
		return nil, err
	}
	players, err := d.Sleeper.Players(ctx)
	if err != nil {
		return nil, fmt.Errorf("players: %w", err)
	}
	raw, err := d.Sleeper.F.GetBytes(ctx, trade.ValuesURL, 12*time.Hour)
	if err != nil {
		return nil, err
	}
	values, err := trade.ParseValues(raw)
	if err != nil {
		return nil, err
	}
	all, warnings, err := forecast(ctx, opt, d, tm)
	if err != nil {
		return nil, err
	}
	rep := &TradeReport{League: tm.league.Name, Season: opt.Season, Warnings: warnings, Credit: trade.Credit}
	traded, err := d.Sleeper.TradedPicks(ctx, tm.league.LeagueID)
	if err != nil {
		return nil, fmt.Errorf("traded picks: %w", err)
	}
	bracket, _ := d.Sleeper.WinnersBracket(ctx, tm.league.LeagueID) // without it, every slot is approximate
	users, _ := d.Sleeper.LeagueUsers(ctx, tm.league.LeagueID)
	if !isSuperflex(tm.league) {
		rep.Warnings = append(rep.Warnings, "these trade values suit superflex leagues, so quarterbacks are priced too high for yours")
	}
	if dl := tm.league.Settings.TradeDeadline; dl > 0 && dl < 30 && tm.nflWeek > dl && tm.nflWeek < 30 {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("your trade deadline was week %d, so these may have to wait until trading reopens", dl))
	}

	season, _ := strconv.Atoi(opt.Season)
	name := teamNames(tm.rosters, users)
	picks := analysis.Picks(analysis.Input{League: tm.league, Rosters: tm.rosters, Mine: *tm.mine, TeamName: name}, season, opt.DraftOrder == "maxpf", traded, bracket)
	lg := tradeLeague(tm.league, tm.rosters, players, all, values, picks, name)
	if give == "" {
		rep.Ideas = lg.Find(tm.mine.RosterID, limit)
		return rep, nil
	}
	me, out, err := lg.Lookup(give, tm.mine.RosterID, true)
	if err != nil {
		return nil, BadInput(err.Error())
	}
	them, in, err := lg.Lookup(get, tm.mine.RosterID, false)
	if err != nil {
		return nil, BadInput(err.Error())
	}
	t := lg.Judge(me, them, out, in)
	rep.Judged = &t
	return rep, nil
}

func tradeLeague(l sleeper.League, rosters []sleeper.Roster, players map[string]sleeper.Player, all map[string]outlook.Outlook,
	values trade.Values, picks []analysis.Pick, name func(int) string) trade.League {
	owned := map[string]bool{}
	for _, r := range rosters {
		for _, id := range r.Players {
			owned[id] = true
		}
	}
	free := freeAgentValue(values, owned)

	var lg trade.League
	for _, s := range l.RosterPositions {
		if lineup.IsStartingSlot(s) && s != "K" && s != "DEF" {
			lg.Slots = append(lg.Slots, s)
		}
	}
	for _, r := range rosters {
		t := trade.Team{ID: r.RosterID, Name: name(r.RosterID)}
		for _, id := range r.Players {
			p := players[id]
			o, known := all[id]
			elig := p.FantasyPositions
			if len(elig) == 0 {
				elig = []string{p.Position}
			}
			m := values.Player[id]
			t.Assets = append(t.Assets, trade.Asset{ID: id, Name: p.Name(), Pos: p.Position, Team: p.Team, Market: m, Value: max(0, m-free),
				Years: o.Years, Age: p.Age, Eligible: elig, NoRead: !known})
		}
		for _, p := range picks {
			if p.OwnerID != r.RosterID {
				continue
			}
			m := values.Pick(p, len(rosters))
			a := trade.Asset{ID: fmt.Sprintf("pick-%d-%d-%s", p.Season, p.Round, p.From), Name: fmt.Sprintf("%d %s", p.Season, trade.Ordinal(p.Round)),
				Pos: trade.Ordinal(p.Round), Market: m, Value: max(0, m-free), Pick: true, Season: p.Season}
			if p.Slot > 0 {
				a.Alias = fmt.Sprintf("%d %d.%02d", p.Season, p.Round, p.Slot)
				about := ""
				if p.Approx {
					about = "~"
				}
				a.Name += fmt.Sprintf(" (%s%d.%02d)", about, p.Round, p.Slot)
			}
			if !p.Own {
				a.Name += " from " + p.From
			}
			t.Assets = append(t.Assets, a)
		}
		lg.Teams = append(lg.Teams, t)
	}
	lg.PricePicks(l.SeasonYear())
	return lg
}

// freeAgentValue is what a roster spot is worth in this league: roughly the
// fifth-best player nobody has.
func freeAgentValue(v trade.Values, owned map[string]bool) float64 {
	var vs []float64
	for id, x := range v.Player {
		if !owned[id] {
			vs = append(vs, x)
		}
	}
	if len(vs) == 0 {
		return 0
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(vs)))
	return vs[min(4, len(vs)-1)]
}
