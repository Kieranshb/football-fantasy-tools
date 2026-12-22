package model

import (
	"math"

	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// Sleeper's projected first downs are a placeholder: exactly yards / 10. That
// can exceed the projected catches (4.6 rec, 7.36 rec_fd) and roughly doubles
// or triples reality, which matters in leagues that score first downs.
// FirstDowns swaps the placeholder for yards x the rate each position actually
// gained first downs at in recent weeks.
type FirstDowns struct {
	rate map[string]map[string]float64 // pos -> first-down key -> per yard
}

const (
	defaultFDPerYard = 0.05 // used when there isn't enough history (week 1)
	minFDYards       = 500  // yards of history needed to trust a position's rate
)

// fdPlays is what each first-down stat is gained on: yards drive the estimate and
// the number of touches caps it.
var fdPlays = []struct{ fd, yards, touches string }{
	{"pass_fd", "pass_yd", "pass_cmp"},
	{"rush_fd", "rush_yd", "rush_att"},
	{"rec_fd", "rec_yd", "rec"},
}

// LearnFirstDowns measures first downs per yard by position from actual stats.
func LearnFirstDowns(weeks [][]sleeper.StatLine, posOf func(id string) string) *FirstDowns {
	type sum struct{ fd, yards float64 }
	sums := map[string]map[string]sum{}
	for _, lines := range weeks {
		for _, l := range lines {
			pos := l.Position()
			if pos == "" {
				pos = posOf(l.PlayerID)
			}
			if sums[pos] == nil {
				sums[pos] = map[string]sum{}
			}
			for _, p := range fdPlays {
				s := sums[pos][p.fd]
				s.fd += l.Stats[p.fd]
				s.yards += l.Stats[p.yards]
				sums[pos][p.fd] = s
			}
		}
	}
	f := &FirstDowns{rate: map[string]map[string]float64{}}
	for pos, byKey := range sums {
		f.rate[pos] = map[string]float64{}
		for key, s := range byKey {
			if s.yards >= minFDYards && s.fd > 0 {
				f.rate[pos][key] = s.fd / s.yards
			}
		}
	}
	return f
}

// Fix returns stats with placeholder first downs replaced. Values that aren't
// yards / 10 are left alone, so this turns itself off if Sleeper starts
// publishing real projections. The input map is not modified.
func (f *FirstDowns) Fix(stats map[string]float64, pos string) map[string]float64 {
	out := make(map[string]float64, len(stats))
	for k, v := range stats {
		out[k] = v
	}
	for _, p := range fdPlays {
		fd, ok := stats[p.fd]
		yards := stats[p.yards]
		if !ok || math.Abs(fd-yards/10) > 0.011 { // both are rounded to 2 places
			continue
		}
		rate := defaultFDPerYard
		if r, ok := f.rate[pos][p.fd]; ok {
			rate = r
		}
		est := math.Max(0, yards*rate)
		if n, ok := stats[p.touches]; ok {
			est = math.Min(est, n)
		}
		out[p.fd] = est
	}
	return out
}
