package model

import (
	"math"
	"testing"

	"github.com/Kieranshb/football-fantasy-tools/internal/scoring"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

func TestFirstDowns(t *testing.T) {
	near := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("%s: got %.4f want %.4f", name, got, want)
		}
	}
	posOf := func(string) string { return "WR" }
	f := LearnFirstDowns([][]sleeper.StatLine{{
		{PlayerID: "a", Stats: map[string]float64{"rec_yd": 600, "rec_fd": 33}},
		{PlayerID: "b", Stats: map[string]float64{"rec_yd": 400, "rec_fd": 27}},
		{PlayerID: "b", Stats: map[string]float64{"rush_yd": 20, "rush_fd": 5}}, // too little history
	}}, posOf)

	// A real week 16 projection, with the placeholder first downs.
	in := map[string]float64{"rec": 4.6, "rec_yd": 73.58, "rec_fd": 7.36, "rush_att": 0.05, "rush_yd": 0.18, "rush_fd": 0.02}
	out := f.Fix(in, "WR")
	near("learned rate", out["rec_fd"], 73.58*0.06)
	near("default rate", out["rush_fd"], 0.18*defaultFDPerYard)
	near("input untouched", in["rec_fd"], 7.36)
	near("points", scoring.Settings{"rec_fd": 0.75}.Points(out, "WR"), 0.75*73.58*0.06)

	near("capped at catches", f.Fix(map[string]float64{"rec": 2, "rec_yd": 60, "rec_fd": 6}, "WR")["rec_fd"], 2)
	near("real projection kept", f.Fix(map[string]float64{"rec": 5, "rec_yd": 60, "rec_fd": 3.1}, "WR")["rec_fd"], 3.1)
	if _, ok := f.Fix(map[string]float64{"rec_yd": 60}, "WR")["rec_fd"]; ok {
		t.Error("must not invent first downs the projection doesn't list")
	}
	near("no history", LearnFirstDowns(nil, posOf).Fix(map[string]float64{"pass_yd": 230, "pass_fd": 23}, "QB")["pass_fd"], 11.5)
}
