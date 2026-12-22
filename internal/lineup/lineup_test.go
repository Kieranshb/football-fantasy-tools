package lineup

import (
	"math"
	"math/rand"
	"testing"
)

func total(cands []Candidate, assign []int) float64 {
	t := 0.0
	for _, j := range assign {
		if j >= 0 {
			t += cands[j].Score
		}
	}
	return t
}

// brute enumerates every legal assignment.
func brute(slots []string, cands []Candidate) float64 {
	used := make([]bool, len(cands))
	var rec func(i int) float64
	rec = func(i int) float64 {
		if i == len(slots) {
			return 0
		}
		best := rec(i + 1) // leave empty
		for j, c := range cands {
			if !used[j] && c.Fits(slots[i]) {
				used[j] = true
				best = math.Max(best, c.Score+rec(i+1))
				used[j] = false
			}
		}
		return best
	}
	return rec(0)
}

func TestFlexBeatsGreedy(t *testing.T) {
	// Greedy-by-slot-order puts WR3 in FLEX; optimal puts the TE2 there.
	slots := []string{"WR", "TE", "FLEX"}
	cands := []Candidate{
		{"wr1", []string{"WR"}, 15},
		{"wr2", []string{"WR"}, 8},
		{"te1", []string{"TE"}, 12},
		{"te2", []string{"TE"}, 10},
	}
	got := total(cands, Solve(slots, cands))
	if got != 37 {
		t.Fatalf("got %.1f want 37", got)
	}
}

func TestMatchesBruteForce(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	slots := []string{"QB", "RB", "RB", "WR", "WR", "TE", "FLEX", "SUPER_FLEX", "REC_FLEX"}
	positions := []string{"QB", "RB", "WR", "TE"}
	for trial := 0; trial < 200; trial++ {
		var cands []Candidate
		for i := 0; i < 5+r.Intn(8); i++ {
			cands = append(cands, Candidate{
				ID:        "p",
				Positions: []string{positions[r.Intn(len(positions))]},
				Score:     math.Round(r.Float64()*250) / 10,
			})
		}
		got := total(cands, Solve(slots, cands))
		want := brute(slots, cands)
		if math.Abs(got-want) > 1e-9 {
			t.Fatalf("trial %d: got %.2f want %.2f", trial, got, want)
		}
	}
}

func TestEmptySlotWhenNobodyEligible(t *testing.T) {
	a := Solve([]string{"K", "QB"}, []Candidate{{"qb", []string{"QB"}, 20}})
	if a[0] != -1 || a[1] != 0 {
		t.Fatalf("got %v", a)
	}
}
