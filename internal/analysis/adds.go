package analysis

import (
	"fmt"
	"math"

	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// Add is a free agent worth considering.
type Add struct {
	*Player
	Gain  float64  `json:"lineup_gain"` // points this week over your best lineup
	Stash float64  `json:"stash_score"` // 0-100, long-term appeal
	Why   []string `json:"why"`
}

type Adds struct {
	StartNow  []Add     `json:"start_now"`
	Stashes   []Add     `json:"stashes"`
	Drops     []*Player `json:"drops"` // your most replaceable players, weakest first
	OpenSpots int       `json:"open_spots"`
	OpenIR    int       `json:"open_ir"`
	MoveToIR  []*Player `json:"move_to_ir"` // frees a bench spot at no cost
	FAABLeft  int       `json:"faab_left"`
	FAABTotal int       `json:"faab_total"`
}

func FindAdds(in Input, limit int) Adds {
	b := newBoard(in)
	gap := map[string]bool{}
	for _, p := range b.gaps().Positions {
		gap[p.Pos] = p.Gap
	}
	rostered := map[string]bool{}
	for _, r := range in.Rosters {
		// Sleeper normally lists taxi and IR players in Players too; be safe.
		for _, ids := range [][]string{r.Players, r.Taxi, r.Reserve} {
			for _, id := range ids {
				rostered[id] = true
			}
		}
	}

	mine := b.pick(active(in.Mine))
	starters, base := b.best(mine, thisWeek)
	mostAdds := 1
	for id, n := range in.Adds {
		if b.players[id] != nil && !rostered[id] {
			mostAdds = max(mostAdds, n)
		}
	}
	myBacks := map[string]string{} // NFL team -> my lead back there
	for _, p := range mine {
		if p.Pos == "RB" && p.depth == 1 {
			myBacks[p.Team] = p.Name
		}
	}

	var all []*Player
	gains, stash := map[string]float64{}, map[string]float64{}
	for id, p := range b.players {
		if rostered[id] || p.Team == "" {
			continue
		}
		if p.Proj == 0 && p.Games == 0 && p.ADP == 0 && p.Adds == 0 {
			continue
		}
		all = append(all, p)
		if thisWeek(p) > 0 {
			_, with := b.best(append(append([]*Player{}, mine...), p), thisWeek)
			gains[id] = with - base
		}
		stash[id] = stashScore(p, gap[p.Pos], float64(p.Adds)/float64(mostAdds))
	}

	wrap := func(p *Player) Add {
		return Add{Player: p, Gain: gains[p.ID], Stash: stash[p.ID], Why: why(p, gap[p.Pos], myBacks)}
	}
	var out Adds
	sortBy(all, thisWeek)
	sortBy(all, func(p *Player) float64 { return math.Round(gains[p.ID]*10) / 10 })
	for _, p := range all {
		if len(out.StartNow) < limit && gains[p.ID] >= 0.1 {
			out.StartNow = append(out.StartNow, wrap(p))
		}
	}
	sortBy(all, func(p *Player) float64 { return stash[p.ID] })
	for _, p := range all {
		if len(out.Stashes) < limit && stash[p.ID] > 0 {
			out.Stashes = append(out.Stashes, wrap(p))
		}
	}

	// Drops: neither starting this week nor in the best healthy lineup.
	healthy, _ := b.best(mine, byRating)
	for _, p := range mine {
		if !starters[p.ID] && !healthy[p.ID] {
			out.Drops = append(out.Drops, p)
		}
	}
	sortBy(out.Drops, func(p *Player) float64 { return -keepScore(p) })
	if len(out.Drops) > 5 {
		out.Drops = out.Drops[:5]
	}

	set := in.League.Settings
	bench := 0
	for _, s := range in.League.RosterPositions {
		if s != "IR" && s != "TAXI" {
			bench++
		}
	}
	out.OpenSpots = max(0, bench-len(active(in.Mine)))
	out.OpenIR = max(0, set.ReserveSlots-len(in.Mine.Reserve))
	if out.OpenIR > 0 {
		for _, p := range mine {
			if irEligible(p.Injury, set) {
				out.MoveToIR = append(out.MoveToIR, p)
			}
		}
	}
	out.FAABTotal = set.WaiverBudget
	out.FAABLeft = set.WaiverBudget - in.Mine.Settings.WaiverBudgetUsed
	return out
}

// stashScore weighs what tends to turn a free agent into a dynasty asset:
// market value, a growing role, youth, and whether you need the position.
func stashScore(p *Player, gap bool, addShare float64) float64 {
	s := 40 * math.Min(1, math.Sqrt(p.Value()/15)) // free agents rarely rank inside the top 100
	if p.Pos == "QB" {
		s += 25 * p.Snaps // a quarterback who starts is scarce in superflex
	} else {
		s += 15*math.Min(1, p.Opps/12) + 10*clamp01(p.OppsUp/5)
	}
	s += 15 * math.Sqrt(addShare)
	if gap {
		s += 10
	}
	return s * youth(p)
}

func keepScore(p *Player) float64 { return 2*p.Rating + p.Value()*youth(p) + 5*youth(p) }

// youth fades players past the age their position usually declines.
func youth(p *Player) float64 {
	if p.Age == 0 {
		return 0.8
	}
	peak := map[string]float64{"QB": 31, "RB": 25, "WR": 27, "TE": 28}[p.Pos]
	if peak == 0 {
		peak = 28
	}
	return math.Max(0.2, 1-0.15*math.Max(0, p.Age-peak))
}

func why(p *Player, gap bool, myBacks map[string]string) []string {
	var w []string
	if gap {
		w = append(w, "fills a gap")
	}
	if p.ADP > 0 {
		w = append(w, fmt.Sprintf("dynasty ADP %.0f", p.ADP))
	}
	if p.Pos != "QB" && p.OppsUp >= 2 {
		w = append(w, fmt.Sprintf("role growing: %.0f touches+targets lately (%+.0f)", p.Opps, p.OppsUp))
	}
	if p.Snaps >= 0.6 {
		w = append(w, fmt.Sprintf("%.0f%% of snaps", 100*p.Snaps))
	}
	if lead := myBacks[p.Team]; p.Pos == "RB" && lead != "" && p.depth == 2 {
		w = append(w, "backs up your "+lead)
	}
	if p.Adds >= 1000 {
		w = append(w, fmt.Sprintf("%dk adds in 3 days", p.Adds/1000))
	}
	if p.Injury != "" {
		w = append(w, p.Injury)
	}
	return w
}

func irEligible(status string, s sleeper.LeagueSettings) bool {
	switch status {
	case "IR", "PUP":
		return true
	case "Out":
		return s.ReserveAllowOut == 1
	case "Doubtful":
		return s.ReserveAllowDoubtful == 1
	case "Sus":
		return s.ReserveAllowSus == 1
	}
	return false
}

func clamp01(x float64) float64 { return math.Max(0, math.Min(1, x)) }
