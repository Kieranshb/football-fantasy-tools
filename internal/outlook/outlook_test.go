package outlook

import (
	"math"
	"os"
	"slices"
	"testing"
)

// The Go port must reproduce the probabilities scikit-learn gave in train.py.
func TestMatchesPython(t *testing.T) {
	m, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	stats, err := os.ReadFile("testdata/stats.csv")
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Predict(stats, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("testdata/want.csv")
	if err != nil {
		t.Fatal(err)
	}
	want, err := read(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(want.rows) < 20 {
		t.Fatalf("only %d cases", len(want.rows))
	}
	for _, r := range want.rows {
		id := want.str(r, "player_id")
		o, ok := got[id]
		if !ok {
			t.Errorf("%s: no prediction", id)
			continue
		}
		years := want.num(r, "p_start1") + want.num(r, "p_start2") + want.num(r, "p_start3")
		for name, d := range map[string]float64{"next": o.Next - want.num(r, "p_start1"), "years": o.Years - years, "star": o.Star - want.num(r, "p_star123")} {
			if math.Abs(d) > 1e-4 {
				t.Errorf("%s %s: off by %.5f", id, name, d)
			}
		}
		for _, l := range labels {
			if d := m.blend(o.Pos, l, o.p[l], want.num(r, "value")) - want.num(r, "b_"+l); math.Abs(d) > 1e-4 {
				t.Errorf("%s blended %s: off by %.5f", id, l, d)
			}
		}
	}
}

func TestRookieOdds(t *testing.T) {
	m, _ := Load("")
	prev := 1.0
	for _, r := range []string{"Top 10", "Round 1", "Round 2", "Round 3", "Day 3"} {
		p, star, ok := m.RookieOdds("WR", r)
		if !ok || p >= prev || star > p {
			t.Errorf("%s: starter %.2f star %.2f ok=%v", r, p, star, ok)
		}
		prev = p
	}
	if _, _, ok := m.RookieOdds("WR", ""); ok {
		t.Error("no projection should mean no odds")
	}
}

func TestMismatch(t *testing.T) {
	m, _ := Load("")
	l := map[string]float64{}
	for k, v := range m.Sleeper {
		l[k] = v
	}
	slots := append([]string{"BN", "K"}, m.Slots...)
	if d := m.Mismatch(l, slots, 12); len(d) != 0 {
		t.Error(d)
	}
	l["rec"] = 1
	if d := m.Mismatch(l, slots[:len(slots)-1], 10); !slices.Equal(d, []string{"rec", "lineup slots", "number of teams"}) {
		t.Error(d)
	}
}

func TestLoadFromFolder(t *testing.T) {
	if _, err := Load("."); err != nil { // same layout train.py writes
		t.Error(err)
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("an empty folder should fail")
	}
}
