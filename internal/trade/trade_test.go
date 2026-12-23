package trade

import (
	"math"
	"strings"
	"testing"

	"github.com/Kieranshb/football-fantasy-tools/internal/analysis"
)

const sample = `{"source":"x","players":[
 {"sleeper_id":"1","name":"Star","position":"WR","current_value":9000},
 {"sleeper_id":"pick_2027_1_slot_04","name":"2027 Pick 1.04","position":"PICK","current_value":7232},
 {"sleeper_id":"pick_2027_1_early","name":"2027 Round 1 Early","position":"PICK","current_value":7648},
 {"sleeper_id":"pick_2027_1_late","name":"2027 Round 1 Late","position":"PICK","current_value":4747},
 {"sleeper_id":"pick_2028_1_mid","name":"2028 Round 1 Mid","position":"PICK","current_value":5338}]}`

func TestValues(t *testing.T) {
	v, err := ParseValues([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		pick analysis.Pick
		want float64
	}{
		{"known slot", analysis.Pick{Season: 2027, Round: 1, Slot: 4}, 7232},
		{"slot not priced", analysis.Pick{Season: 2027, Round: 1, Slot: 2}, 7648},
		{"unsettled slot uses its third", analysis.Pick{Season: 2027, Round: 1, Slot: 11, Approx: true}, 4747},
		{"far-off pick", analysis.Pick{Season: 2028, Round: 1}, 5338},
	} {
		if got := v.Pick(c.pick, 12); got != c.want {
			t.Errorf("%s: got %.0f want %.0f", c.name, got, c.want)
		}
	}
	if v.Player["1"] != 9000 {
		t.Error("player value")
	}
	if _, err := ParseValues([]byte(`{"players":[]}`)); err == nil {
		t.Error("an empty response should fail")
	}
}

func p(id, pos string, value, years float64) Asset {
	return Asset{ID: id, Name: id, Pos: pos, Value: value, Years: years, Eligible: []string{pos}}
}

// Me: three good QBs for one QB spot, no WR. Them: the reverse.
func league() League {
	return League{Slots: []string{"QB", "WR", "WR"}, Teams: []Team{
		{1, "Me", []Asset{p("QB A", "QB", 5000, 2.5), p("QB B", "QB", 3000, 2.0), p("WR Bad", "WR", 500, 0.2),
			{ID: "pk", Name: "2027 1st (1.04)", Alias: "2027 1.04", Pos: "1st", Value: 4000, Pick: true}}},
		{2, "Them", []Asset{p("WR A", "WR", 5100, 2.6), p("WR B", "WR", 3100, 2.1), p("WR C", "WR", 3000, 2.0), p("QB Bad", "QB", 400, 0.1)}},
	}}
}

func TestFind(t *testing.T) {
	ideas := league().Find(1, 5)
	if len(ideas) == 0 {
		t.Fatal("a spare QB for a WR helps both teams")
	}
	top := ideas[0]
	if top.Give[0].Pos != "QB" || !strings.HasPrefix(top.Get[0].ID, "WR") || top.TheirGain <= 0 {
		t.Errorf("unexpected first idea: %+v", top)
	}
	for _, x := range ideas {
		if x.MyGain < 0.25 || math.Abs(x.GiveValue-x.GetValue) > 0.25*math.Max(x.GiveValue, x.GetValue) {
			t.Errorf("not a fair, helpful trade: %+v", x)
		}
	}
}

func TestJudge(t *testing.T) {
	l := league()
	me, them := l.Teams[0], l.Teams[1]
	for _, c := range []struct{ give, get, want string }{
		{"QB A", "QB Bad", "too much"},
		{"WR Bad", "WR A", "too little"},
		{"QB B", "WR B", "helps your lineup"},
		{"2027 1.04", "WR B, QB Bad", "too much"},
	} {
		_, give, err := l.Lookup(c.give, 1, true)
		if err != nil {
			t.Fatal(err)
		}
		_, get, err := l.Lookup(c.get, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Judge(me, them, give, get).Verdict; !strings.Contains(got, c.want) {
			t.Errorf("%s for %s: %q", c.give, c.get, got)
		}
	}
}

func TestCaution(t *testing.T) {
	aged := func(id, pos string, value, age float64) Asset {
		a := p(id, pos, value, 1)
		a.Age = age
		return a
	}
	for _, c := range []struct {
		name string
		a    Asset
		want bool
	}{
		{"27", aged("x", "WR", 3000, 27), true},
		{"26", aged("x", "RB", 3000, 26), false},
		{"quarterbacks last longer", aged("x", "QB", 3000, 33), false},
		{"nothing to lose", aged("x", "TE", 0, 31), false},
		{"age unknown", aged("x", "WR", 3000, 0), false},
	} {
		if got := caution([]Asset{c.a}); (got != "") != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}

	// It's about who I'd get, not who I'd give, in both checks and ideas.
	l := league()
	for i := range l.Teams[1].Assets {
		l.Teams[1].Assets[i].Age = 28
	}
	me, them := l.Teams[0], l.Teams[1]
	if got := l.Judge(me, them, me.Assets[1:2], them.Assets[1:2]).Caution; !strings.Contains(got, "WR B (age 28)") {
		t.Errorf("getting an older receiver: %q", got)
	}
	if got := l.Judge(them, me, them.Assets[1:2], me.Assets[1:2]).Caution; got != "" {
		t.Errorf("giving one away: %q", got)
	}
	ideas := l.Find(1, 5)
	if len(ideas) == 0 || ideas[0].Caution == "" {
		t.Errorf("ideas should carry it too: %+v", ideas)
	}
}

// Two role players shouldn't buy a star just because the numbers add up.
func TestStarPremium(t *testing.T) {
	star, a, b := []Asset{{Value: 8000}}, Asset{Value: 4000}, Asset{Value: 4000}
	if n := needed(star, []Asset{a, b}); n != 10000 {
		t.Errorf("a star for two should need a premium, got %.0f", n)
	}
	if n := needed([]Asset{a, b}, star); n != 8000 {
		t.Errorf("no premium the other way, got %.0f", n)
	}
}

// A pick is worth the players it costs the same as, less if it's further off.
func TestPricePicks(t *testing.T) {
	l := League{Slots: []string{"WR"}, Teams: []Team{{1, "Me", []Asset{p("x", "WR", 4000, 1.5),
		{ID: "next", Value: 4000, Pick: true, Season: 2027}, {ID: "later", Value: 4000, Pick: true, Season: 2029}, {ID: "junk", Pick: true, Season: 2027}}}}}
	l.PricePicks(2026)
	as := l.Teams[0].Assets
	if as[1].Years != 1.5 || math.Abs(as[2].Years-0.5) > 1e-9 || as[3].Years != 0 {
		t.Errorf("got %.2f, %.2f, %.2f", as[1].Years, as[2].Years, as[3].Years)
	}
}

func TestLookup(t *testing.T) {
	l := league()
	if _, as, err := l.Lookup("2027 1st", 1, true); err != nil || as[0].ID != "pk" {
		t.Errorf("%v %v", as, err)
	}
	if _, _, err := l.Lookup("wr", 1, false); err == nil || !strings.Contains(err.Error(), "could be") {
		t.Errorf("ambiguous names should list the options, got %v", err)
	}
	if _, _, err := l.Lookup("WR A", 1, true); err == nil {
		t.Error("can't give away someone else's player")
	}
	if plain("A.J. Brown-Smith") != "aj brown smith" {
		t.Error(plain("A.J. Brown-Smith"))
	}
}
