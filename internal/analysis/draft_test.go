package analysis

import (
	"reflect"
	"testing"

	"github.com/Kieranshb/football-fantasy-tools/internal/prospects"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// A finished 12-team season: six teams made the playoffs and team 12 won it all.
func finishedSeason() (rs []sleeper.Roster, bracket []sleeper.BracketGame) {
	for i, x := range []struct {
		w         int
		pts, best float64
	}{{9, 2200, 2500}, {10, 2150, 2600}, {3, 1850, 2300}, {6, 2000, 2650}, {8, 2175, 2625}, {4, 1875, 2250},
		{2, 1600, 2000}, {10, 2400, 2750}, {7, 1650, 1800}, {6, 2100, 2475}, {8, 2125, 2700}, {11, 2225, 2550}} {
		r := sleeper.Roster{RosterID: i + 1}
		r.Settings.Wins, r.Settings.Points, r.Settings.PotentialPoints = x.w, x.pts, x.best
		rs = append(rs, r)
	}
	return rs, []sleeper.BracketGame{{T1: 1, T2: 5, Winner: 5, Loser: 1}, {T1: 11, T2: 2, Winner: 2, Loser: 11},
		{T1: 12, T2: 5, Winner: 12, Loser: 5}, {T1: 8, T2: 2, Winner: 8, Loser: 2}, {T1: 1, T2: 11, Winner: 11, Loser: 1, Place: 5},
		{T1: 12, T2: 8, Winner: 12, Loser: 8, Place: 1}, {T1: 5, T2: 2, Winner: 5, Loser: 2, Place: 3}}
}

func TestDraftOrder(t *testing.T) {
	rs, bracket := finishedSeason()
	got, settled := DraftOrder(rs, bracket, false)
	if want := []int{7, 3, 6, 4, 10, 9, 11, 1, 2, 5, 8, 12}; !reflect.DeepEqual(got, want) || settled != 12 {
		t.Errorf("got %v (%d settled), want %v", got, settled, want)
	}
	got, _ = DraftOrder(rs, bracket, true)
	if want := []int{9, 7, 6, 3, 10, 4, 11, 1, 2, 5, 8, 12}; !reflect.DeepEqual(got, want) {
		t.Errorf("max points: got %v, want %v", got, want)
	}
	// Before the playoffs finish, only the non-playoff slots are settled.
	got, settled = DraftOrder(rs, []sleeper.BracketGame{{T1: 1, T2: 5}, {T1: 11, T2: 2}, {T1: 12}, {T1: 8}}, false)
	if want := []int{7, 3, 6, 4, 10, 9}; !reflect.DeepEqual(got[:6], want) || settled != 6 {
		t.Errorf("got %v (%d settled)", got, settled)
	}
}

func TestPlanDraft(t *testing.T) {
	in := league()
	in.League.Settings.DraftRounds = 2
	in.Rosters, _ = finishedSeason()
	in.Mine = in.Rosters[5] // third-worst record
	_, bracket := finishedSeason()
	class, err := prospects.Load("", "2027")
	if err != nil {
		t.Fatal(err)
	}
	d := PlanDraft(in, 2026, false, []sleeper.TradedPick{
		{Season: "2027", Round: 2, RosterID: 6, OwnerID: 1},
		{Season: "2027", Round: 1, RosterID: 12, OwnerID: 6},
		{Season: "2028", Round: 1, RosterID: 2, OwnerID: 6},
	}, bracket, class, Gaps{Positions: []Position{{Pos: "RB", Gap: true}}}, nil)
	if len(d.Mine) != 2 || d.Mine[0].Overall != 3 || d.Mine[1].Overall != 12 || d.Mine[1].Own {
		t.Errorf("should hold 1.03 and the champion's 1.12, not the traded second: %+v", d.Mine)
	}
	if len(d.Later) != 5 { // 2 rounds x 2 years, plus the one acquired
		t.Errorf("later picks: %+v", d.Later)
	}
	if d.First[0].From != "Team 7" {
		t.Errorf("worst record picks first: %+v", d.First[0])
	}
	for _, x := range d.Board {
		if x.Need != (x.Pos == "RB") {
			t.Errorf("need flag wrong for %s", x.Name)
		}
	}
}
