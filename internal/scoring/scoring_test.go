package scoring

import (
	"math"
	"testing"
)

func near(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("got %.4f want %.4f", got, want)
	}
}

func TestTEPremium(t *testing.T) {
	s := Settings{"rec": 1, "rec_yd": 0.1, "rec_td": 6, "bonus_rec_te": 0.5}
	stats := map[string]float64{"rec": 6, "rec_yd": 70, "rec_td": 0.5, "pts_ppr": 99}
	near(t, s.Points(stats, "TE"), 6+7+3+3)
	near(t, s.Points(stats, "WR"), 6+7+3)
}

func TestDefenseBrackets(t *testing.T) {
	s := Settings{"sack": 1, "int": 2, "pts_allow_14_20": 1, "pts_allow_21_27": 0, "yds_allow_300_349": 0, "yds_allow_200_299": 2}
	stats := map[string]float64{"sack": 2.5, "int": 1, "pts_allow": 17.2, "yds_allow": 280}
	near(t, s.Points(stats, "DEF"), 2.5+2+1+2)
}

func TestFallback(t *testing.T) {
	s := Settings{"rec": 0.5}
	near(t, s.Points(map[string]float64{"pts_half_ppr": 11.1}, "WR"), 11.1)
}
