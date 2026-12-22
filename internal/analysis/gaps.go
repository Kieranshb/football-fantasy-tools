package analysis

import (
	"math"
	"sort"

	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// Position compares one position group with the rest of the league. Ranks run
// from 1 (best) to the number of teams.
type Position struct {
	Pos         string    `json:"pos"`
	Need        int       `json:"need"`     // how many a typical team starts
	Starters    float64   `json:"starters"` // your best Need players, points per week
	Median      float64   `json:"league_median"`
	NowRank     int       `json:"now_rank"`
	DepthRank   int       `json:"depth_rank"`   // the two players behind them
	DynastyRank int       `json:"dynasty_rank"` // everyone you hold there, by dynasty ADP
	Age         float64   `json:"age"`
	LeagueAge   float64   `json:"league_age"`
	Verdict     string    `json:"verdict"`
	Gap         bool      `json:"gap"`
	Surplus     bool      `json:"surplus"`
	Players     []*Player `json:"players"`
}

// Partner is a team that is strong where you're weak and the reverse.
type Partner struct {
	Team  string `json:"team"`
	Has   string `json:"has"`
	Needs string `json:"needs"`
}

type Gaps struct {
	Teams     int        `json:"teams"`
	TeamRank  int        `json:"team_rank"` // best lineup, by rating
	Positions []Position `json:"positions"`
	Partners  []Partner  `json:"partners"`

	// Season totals: what you scored, what your best lineups would have scored,
	// and how each ranks. A big spread means lineups, not talent, cost points.
	Points        float64 `json:"points"`
	Potential     float64 `json:"potential"`
	PointsRank    int     `json:"points_rank"`
	PotentialRank int     `json:"potential_rank"`
}

type group struct{ now, depth, dynasty, age float64 }

func FindGaps(in Input) Gaps { return newBoard(in).gaps() }

func (b *board) gaps() Gaps {
	n := len(b.in.Rosters)
	// How many of each position does a typical best lineup use? This settles
	// how FLEX and SUPER_FLEX really get filled in this league.
	started := map[string]int{}
	totals, points, potential := make([]float64, n), make([]float64, n), make([]float64, n)
	mine := 0
	for i, r := range b.in.Rosters {
		if r.RosterID == b.in.Mine.RosterID {
			mine = i
		}
		starters, total := b.best(b.pick(r.Players), byRating)
		totals[i], points[i], potential[i] = total, r.Settings.Points, r.Settings.PotentialPoints
		for id := range starters {
			started[b.players[id].Pos]++
		}
	}
	g := Gaps{Teams: n, TeamRank: rank(totals, mine),
		Points: points[mine], PointsRank: rank(points, mine), Potential: potential[mine], PotentialRank: rank(potential, mine)}

	var positions []string
	for pos := range started {
		positions = append(positions, pos)
	}
	sort.Slice(positions, func(i, j int) bool { return posOrder(positions[i]) < posOrder(positions[j]) })

	weak, strong := map[string][]bool{}, map[string][]bool{}
	for _, pos := range positions {
		need := max(1, int(math.Round(float64(started[pos])/float64(n))))
		groups := make([]group, n)
		for i, r := range b.in.Rosters {
			groups[i] = b.group(r, pos, need)
		}
		col := func(f func(group) float64) []float64 {
			out := make([]float64, n)
			for i, gr := range groups {
				out[i] = f(gr)
			}
			return out
		}
		now := col(func(x group) float64 { return x.now })
		depth := col(func(x group) float64 { return x.depth })
		dyn := col(func(x group) float64 { return x.dynasty })

		weak[pos], strong[pos] = make([]bool, n), make([]bool, n)
		for i := range groups {
			weak[pos][i] = rank(now, i) > n-n/3
			strong[pos][i] = rank(now, i) <= n/3 && rank(depth, i) <= n/2
		}
		p := Position{Pos: pos, Need: need, Starters: groups[mine].now, Median: median(now),
			NowRank: rank(now, mine), DepthRank: rank(depth, mine), DynastyRank: rank(dyn, mine),
			Age: groups[mine].age, LeagueAge: mean(col(func(x group) float64 { return x.age }))}
		p.Players = b.at(b.in.Mine, pos)
		p.Surplus = strong[pos][mine]
		p.Verdict, p.Gap = verdict(p, n)
		g.Positions = append(g.Positions, p)
	}

	for _, need := range g.Positions {
		if !need.Gap {
			continue
		}
		for _, have := range g.Positions {
			if !have.Surplus {
				continue
			}
			for i, r := range b.in.Rosters {
				if i != mine && strong[need.Pos][i] && weak[have.Pos][i] {
					g.Partners = append(g.Partners, Partner{b.in.TeamName(r.RosterID), need.Pos, have.Pos})
				}
			}
		}
	}
	return g
}

func (b *board) at(r sleeper.Roster, pos string) []*Player {
	var ps []*Player
	for _, p := range b.pick(r.Players) {
		if p.Pos == pos {
			ps = append(ps, p)
		}
	}
	sortBy(ps, byRating)
	return ps
}

func (b *board) group(r sleeper.Roster, pos string, need int) group {
	var g group
	aged := 0
	for i, p := range b.at(r, pos) {
		g.dynasty += p.Value()
		switch {
		case i < need:
			g.now += p.Rating
			if p.Age > 0 {
				g.age += p.Age
				aged++
			}
		case i < need+2:
			g.depth += p.Rating
		}
	}
	if aged > 0 {
		g.age /= float64(aged)
	}
	return g
}

func verdict(p Position, n int) (string, bool) {
	third := n / 3
	lowNow, lowDyn := p.NowRank > n-third, p.DynastyRank > n-third
	topNow, topDyn := p.NowRank <= third, p.DynastyRank <= third
	switch {
	case lowNow && lowDyn:
		return "BIGGEST NEED: weak now and long term", true
	case lowNow && topDyn:
		return "weak now, but the young talent is there: wait", false
	case lowNow:
		return "GAP: weak starters", true
	case lowDyn && topNow:
		return "good now, little long-term value: get younger", true
	case lowDyn:
		return "GAP: little long-term value", true
	case p.Surplus && topDyn:
		return "strength: trade from here", false
	case p.DepthRank > n-third:
		return "starters fine, thin behind them", false
	case topNow || topDyn:
		return "strong", false
	}
	return "average", false
}

// rank is 1 for the highest value; ties share the better rank.
func rank(xs []float64, i int) int {
	r := 1
	for _, x := range xs {
		if x > xs[i] {
			r++
		}
	}
	return r
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64{}, xs...)
	sort.Float64s(s)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

// mean ignores zeros, which mean "unknown" for ages.
func mean(xs []float64) float64 {
	t, n := 0.0, 0.0
	for _, x := range xs {
		if x > 0 {
			t, n = t+x, n+1
		}
	}
	if n == 0 {
		return 0
	}
	return t / n
}

func posOrder(p string) int {
	for i, q := range sleeper.FantasyPositions {
		if p == q {
			return i
		}
	}
	return 99
}
