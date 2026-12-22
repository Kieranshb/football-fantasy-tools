// Package lineup finds the highest-scoring legal lineup for a set of Sleeper
// roster slots. With FLEX / SUPER_FLEX / REC_FLEX slots a greedy fill can be
// wrong (e.g. burning your WR2 in FLEX when a TE would fit there better), so
// this solves it exactly as an assignment problem (Hungarian algorithm).
package lineup

import "math"

// Eligible maps Sleeper roster_positions slot names to positions they accept.
var Eligible = map[string][]string{
	"QB":         {"QB"},
	"RB":         {"RB"},
	"WR":         {"WR"},
	"TE":         {"TE"},
	"K":          {"K"},
	"DEF":        {"DEF"},
	"DL":         {"DL"},
	"LB":         {"LB"},
	"DB":         {"DB"},
	"FLEX":       {"RB", "WR", "TE"},
	"WRRB_FLEX":  {"RB", "WR"},
	"REC_FLEX":   {"WR", "TE"},
	"SUPER_FLEX": {"QB", "RB", "WR", "TE"},
	"IDP_FLEX":   {"DL", "LB", "DB"},
}

// IsStartingSlot reports whether a roster_positions entry is a lineup slot.
func IsStartingSlot(slot string) bool {
	_, ok := Eligible[slot]
	return ok
}

type Candidate struct {
	ID        string
	Positions []string
	Score     float64
}

func (c Candidate) Fits(slot string) bool {
	for _, want := range Eligible[slot] {
		for _, have := range c.Positions {
			if want == have {
				return true
			}
		}
	}
	return false
}

// Solve returns, for each slot, the index into cands of the player to start
// there, or -1 if nobody eligible is available.
func Solve(slots []string, cands []Candidate) []int {
	n := len(slots)
	if n == 0 {
		return nil
	}
	m := len(cands)
	if m < n {
		m = n // pad with "empty" columns
	}
	const forbidden = 1e9
	cost := make([][]float64, n)
	for i, s := range slots {
		cost[i] = make([]float64, m)
		for j := 0; j < m; j++ {
			switch {
			case j >= len(cands):
				cost[i][j] = 0 // empty slot
			case cands[j].Fits(s):
				cost[i][j] = -cands[j].Score
			default:
				cost[i][j] = forbidden
			}
		}
	}
	assign := hungarian(cost)
	for i, j := range assign {
		if j >= len(cands) || cost[i][j] >= forbidden {
			assign[i] = -1
		}
	}
	return assign
}

// hungarian solves min-cost assignment for an n x m matrix (n <= m),
// returning the column assigned to each row. O(n^2 m).
func hungarian(a [][]float64) []int {
	n, m := len(a), len(a[0])
	inf := math.Inf(1)
	u := make([]float64, n+1)
	v := make([]float64, m+1)
	p := make([]int, m+1) // p[j] = row matched to column j (1-indexed)
	way := make([]int, m+1)

	for i := 1; i <= n; i++ {
		p[0] = i
		j0 := 0
		minv := make([]float64, m+1)
		used := make([]bool, m+1)
		for j := range minv {
			minv[j] = inf
		}
		for {
			used[j0] = true
			i0, delta, j1 := p[j0], inf, 0
			for j := 1; j <= m; j++ {
				if used[j] {
					continue
				}
				cur := a[i0-1][j-1] - u[i0] - v[j]
				if cur < minv[j] {
					minv[j], way[j] = cur, j0
				}
				if minv[j] < delta {
					delta, j1 = minv[j], j
				}
			}
			for j := 0; j <= m; j++ {
				if used[j] {
					u[p[j]] += delta
					v[j] -= delta
				} else {
					minv[j] -= delta
				}
			}
			j0 = j1
			if p[j0] == 0 {
				break
			}
		}
		for j0 != 0 {
			j1 := way[j0]
			p[j0] = p[j1]
			j0 = j1
		}
	}

	ans := make([]int, n)
	for j := 1; j <= m; j++ {
		if p[j] != 0 {
			ans[p[j]-1] = j - 1
		}
	}
	return ans
}
