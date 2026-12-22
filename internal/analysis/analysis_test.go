package analysis

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// league builds 12 superflex teams with evenly matched rosters, then makes
// team 1 (mine) bad at RB and loaded at WR, and team 2 the mirror image.
func league() Input {
	in := Input{Players: map[string]sleeper.Player{}, Proj: map[string]float64{}, Adds: map[string]int{},
		TeamName: func(id int) string { return fmt.Sprintf("Team %d", id) }, Weeks: make([][]sleeper.StatLine, 8)}
	in.League = sleeper.League{ScoringSettings: map[string]float64{"rec_yd": 0.1, "rec": 0.5},
		RosterPositions: strings.Fields("QB RB RB WR WR WR TE FLEX FLEX SUPER_FLEX BN BN BN BN BN BN BN BN BN BN")}
	in.League.Settings = sleeper.LeagueSettings{Type: 2, ReserveSlots: 2, ReserveAllowOut: 1, WaiverBudget: 200}
	for team := 1; team <= 12; team++ {
		r := sleeper.Roster{RosterID: team, OwnerID: fmt.Sprint(team)}
		for _, g := range []struct {
			pos string
			n   int
			top float64
		}{{"QB", 3, 20}, {"RB", 5, 16}, {"WR", 7, 16}, {"TE", 2, 11}} {
			for i := 0; i < g.n; i++ {
				pts := g.top - 2*float64(i) + 0.1*float64(team)
				if (team == 1 && g.pos == "RB") || (team == 2 && g.pos == "WR") {
					pts *= 0.4
				}
				if (team == 1 && g.pos == "WR") || (team == 2 && g.pos == "RB") {
					pts *= 1.4
				}
				id := fmt.Sprintf("%s%d-%d", g.pos, team, i)
				in.add(id, g.pos, 25, pts, 0)
				in.Season = append(in.Season, sleeper.StatLine{PlayerID: id, Stats: map[string]float64{"adp_dynasty_2qb": math.Max(1, 300-14*pts)}})
				r.Players = append(r.Players, id)
			}
		}
		in.Rosters = append(in.Rosters, r)
	}
	in.Mine = in.Rosters[0]
	return in
}

func (in *Input) add(id, pos string, age, pts, growth float64) {
	in.Players[id] = sleeper.Player{PlayerID: id, FullName: id, Position: pos, FantasyPositions: []string{pos}, Team: "KC", Age: age}
	in.Proj[id] = pts
	for w := range in.Weeks {
		opps := 5.0
		if w >= len(in.Weeks)-recentGames {
			opps += growth
		}
		in.Weeks[w] = append(in.Weeks[w], sleeper.StatLine{PlayerID: id,
			Stats: map[string]float64{"gp": 1, "rec_yd": pts * 10, "rec_tgt": opps, "off_snp": 40, "tm_off_snp": 60}})
	}
}

func TestGaps(t *testing.T) {
	g := FindGaps(league())
	byPos := map[string]Position{}
	for _, p := range g.Positions {
		byPos[p.Pos] = p
	}
	if rb := byPos["RB"]; !rb.Gap || rb.NowRank != 12 || rb.DynastyRank != 12 {
		t.Errorf("RB should be the biggest need: %+v", rb)
	}
	if wr := byPos["WR"]; wr.Gap || wr.NowRank != 1 || !wr.Surplus {
		t.Errorf("WR should be a strength: %+v", wr)
	}
	if byPos["QB"].Need != 2 {
		t.Errorf("superflex teams start 2 QBs, got %d", byPos["QB"].Need)
	}
	if len(g.Partners) != 1 || g.Partners[0] != (Partner{"Team 2", "RB", "WR"}) {
		t.Errorf("Team 2 is the natural trade partner: %+v", g.Partners)
	}
}

func TestAdds(t *testing.T) {
	in := league()
	in.add("starter", "RB", 28, 15, 0) // beats my RBs today
	in.add("riser", "RB", 22, 5, 7)    // young, role growing
	in.add("fader", "RB", 31, 5, 7)    // same role, too old
	in.add("hurt", "RB", 24, 20, 0)    // would start, but out
	p := in.Players["hurt"]
	p.InjuryStatus = "Out"
	in.Players["hurt"] = p
	in.add("cut", "WR", 24, 9, 0)
	p = in.Players["cut"]
	p.Team = "" // not on an NFL roster
	in.Players["cut"] = p
	p = in.Players["WR1-6"]
	p.InjuryStatus = "Out"
	in.Players["WR1-6"] = p
	in.Mine.Settings.WaiverBudgetUsed = 60

	a := FindAdds(in, 10)
	if len(a.StartNow) == 0 || a.StartNow[0].ID != "starter" {
		t.Fatalf("starter should top the list: %+v", a.StartNow)
	}
	pos := map[string]int{}
	for i, x := range a.Stashes {
		pos[x.ID] = i + 1
	}
	for _, x := range append(append([]Add{}, a.StartNow...), a.Stashes...) {
		if strings.Contains(x.ID, "-") || x.ID == "cut" {
			t.Errorf("%s isn't an available free agent", x.ID)
		}
	}
	for _, x := range a.StartNow {
		if x.ID == "hurt" {
			t.Error("an injured player can't help this week")
		}
	}
	if pos["riser"] == 0 || pos["riser"] > pos["fader"] {
		t.Errorf("young riser should outrank the older back: %v", pos)
	}
	if a.FAABLeft != 140 || a.OpenIR != 2 || a.OpenSpots != 3 {
		t.Errorf("FAAB %d, IR %d, spots %d", a.FAABLeft, a.OpenIR, a.OpenSpots)
	}
	if len(a.MoveToIR) != 1 || a.MoveToIR[0].ID != "WR1-6" {
		t.Errorf("Out player should be IR-eligible: %+v", a.MoveToIR)
	}
	if len(a.Drops) == 0 {
		t.Error("expected drop candidates")
	}
}

func TestADPKey(t *testing.T) {
	l := league().League
	if k := adpKey(l); k != "adp_dynasty_2qb" {
		t.Error(k)
	}
	l.RosterPositions = []string{"QB", "RB"}
	if k := adpKey(l); k != "adp_dynasty_half_ppr" {
		t.Error(k)
	}
}
