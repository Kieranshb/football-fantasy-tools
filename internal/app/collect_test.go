package app

import (
	"testing"

	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

func TestWeekEnd(t *testing.T) {
	for _, c := range []struct {
		season, week int
		want         string
	}{{2026, 1, "2026-09-14"}, {2025, 1, "2025-09-08"}, {2026, 15, "2026-12-21"}} {
		if got := weekEnd(c.season, c.week).Format("2006-01-02"); got != c.want {
			t.Errorf("%d week %d: got %s want %s", c.season, c.week, got, c.want)
		}
	}
}

func TestSeasonOver(t *testing.T) {
	now := sleeper.State{Season: "2026", SeasonType: "regular"}
	if seasonOver(now, "2026") || !seasonOver(now, "2025") {
		t.Error("only past seasons are over mid-season")
	}
	now.SeasonType = "post"
	if !seasonOver(now, "2026") {
		t.Error("the regular season is over by the playoffs")
	}
}
