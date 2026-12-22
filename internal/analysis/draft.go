package analysis

import (
	"sort"

	"github.com/Kieranshb/football-fantasy-tools/internal/prospects"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// Pick is one rookie pick. Slot is 0 for drafts too far off to project.
type Pick struct {
	Season  int    `json:"season"`
	Round   int    `json:"round"`
	Slot    int    `json:"slot,omitempty"`
	Overall int    `json:"overall,omitempty"`
	Approx  bool   `json:"approx,omitempty"` // a playoff team's slot, not settled yet
	From    string `json:"from"`
	Owner   string `json:"owner"`
	Mine    bool   `json:"mine"`
	Own     bool   `json:"own"` // still with its original team
	OwnerID int    `json:"owner_id"`

	Targets []Target `json:"targets,omitempty"`
}

type Target struct {
	prospects.Prospect
	Need    bool    `json:"need"`
	Starter float64 `json:"starter_odds,omitempty"` // a starter season in three years
	Star    float64 `json:"star_odds,omitempty"`
}

type Draft struct {
	Season int        `json:"season"`
	Mine   []Pick     `json:"mine"`
	First  []Pick     `json:"first_round"`
	Later  []Pick     `json:"later"` // yours in the drafts after next
	Needs  []Position `json:"needs"`
	Board  []Target   `json:"board"`
}

// DraftOrder projects rookie draft slots, first pick first, and reports how
// many of them are settled. Teams that missed the playoffs go first: worst
// regular-season record first with ties to whoever scored less, or, with maxPF,
// fewest potential points first. Sleeper doesn't say which a league uses.
// Playoff teams follow: first-round losers by record, then fourth, third,
// runner-up and champion once the bracket is decided.
func DraftOrder(rosters []sleeper.Roster, bracket []sleeper.BracketGame, maxPF bool) (order []int, settled int) {
	playoff, finish := map[int]bool{}, map[int]int{}
	for _, g := range bracket {
		for _, t := range []int{g.T1, g.T2} {
			if t != 0 {
				playoff[t] = true
			}
		}
		if (g.Place == 1 || g.Place == 3) && g.Winner != 0 {
			finish[g.Winner], finish[g.Loser] = 5-g.Place, 4-g.Place // champion 4 ... fourth 1
		}
	}
	rs := append([]sleeper.Roster{}, rosters...)
	sort.SliceStable(rs, func(i, j int) bool {
		a, b := rs[i], rs[j]
		if playoff[a.RosterID] != playoff[b.RosterID] {
			return !playoff[a.RosterID]
		}
		if maxPF && !playoff[a.RosterID] {
			return a.Settings.PotentialPoints < b.Settings.PotentialPoints
		}
		if x, y := finish[a.RosterID], finish[b.RosterID]; x != y {
			return x < y
		}
		if x, y := 2*a.Settings.Wins+a.Settings.Ties, 2*b.Settings.Wins+b.Settings.Ties; x != y {
			return x < y
		}
		return a.Settings.Points < b.Settings.Points
	})
	for _, r := range rs {
		order = append(order, r.RosterID)
	}
	if len(finish) == 4 {
		return order, len(order)
	}
	if len(playoff) == 0 {
		return order, 0
	}
	return order, len(order) - len(playoff)
}

// PlanDraft lists your picks and who is likely to be there for each.
func PlanDraft(in Input, season int, maxPF bool, traded []sleeper.TradedPick, bracket []sleeper.BracketGame, class []prospects.Prospect, gaps Gaps, odds func(pos, projection string) (starter, star float64, ok bool)) Draft {
	d := Draft{Season: season + 1}
	need := map[string]bool{}
	for _, p := range gaps.Positions {
		if p.Gap {
			need[p.Pos] = true
			d.Needs = append(d.Needs, p)
		}
	}
	for _, p := range class {
		t := Target{Prospect: p, Need: need[p.Pos]}
		if odds != nil {
			t.Starter, t.Star, _ = odds(p.Pos, p.NFL)
		}
		d.Board = append(d.Board, t)
	}

	for _, p := range Picks(in, season, maxPF, traded, bracket) {
		if p.Season > season+1 {
			if p.Mine {
				d.Later = append(d.Later, p)
			}
			continue
		}
		if p.Round == 1 {
			d.First = append(d.First, p)
		}
		if p.Mine {
			p.Targets = targets(d.Board, p.Overall)
			d.Mine = append(d.Mine, p)
		}
	}
	return d
}

// Picks lists every pick in the next three drafts with its current owner.
func Picks(in Input, season int, maxPF bool, traded []sleeper.TradedPick, bracket []sleeper.BracketGame) []Pick {
	type key struct{ season, round, roster int }
	owner := map[key]int{}
	for _, t := range traded {
		owner[key{t.SeasonYear(), t.Round, t.RosterID}] = t.OwnerID
	}
	var out []Pick
	order, settled := DraftOrder(in.Rosters, bracket, maxPF)
	for year := season + 1; year <= season+3; year++ {
		for round := 1; round <= in.League.Settings.DraftRounds; round++ {
			for i, from := range order {
				to, ok := owner[key{year, round, from}]
				if !ok {
					to = from
				}
				p := Pick{Season: year, Round: round, From: in.TeamName(from), Owner: in.TeamName(to), OwnerID: to,
					Mine: to == in.Mine.RosterID, Own: to == from}
				if year == season+1 { // too early to say for the others
					p.Slot, p.Overall, p.Approx = i+1, (round-1)*len(order)+i+1, i >= settled
				}
				out = append(out, p)
			}
		}
	}
	return out
}

// targets are the prospects ranked around a pick: a couple who might slip,
// then the next few who should still be there.
func targets(board []Target, overall int) []Target {
	lo, hi := max(0, overall-3), min(len(board), overall+4)
	if lo >= hi {
		return nil
	}
	return board[lo:hi]
}
