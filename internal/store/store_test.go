package store

import (
	"context"
	"math"
	"os"
	"testing"
	"time"
)

// These need a throwaway Postgres; its public schema is wiped:
//
//	TEST_DATABASE_URL=postgres://localhost/test go test ./internal/store
func open(t *testing.T) *Store {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL isn't set")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	for range 2 { // opening twice must be harmless
		if s, err = Open(ctx, url); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func on(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func seed(t *testing.T, s *Store) League {
	ctx := context.Background()
	l := League{ID: "L", Name: "Dynasty", Season: 2026, Superflex: true, MyRoster: 1}
	must(t, s.SaveLeague(ctx, l, ""))
	must(t, s.SavePlayers(ctx, []Player{{"a", "Mine", "WR", "KC", 24}, {"b", "Free", "RB", "KC", 23}, {"c", "Theirs", "QB", "KC", 30}, {"d", "Flat", "TE", "KC", 25}}))
	must(t, s.SavePrices(ctx, "experts", on("2026-11-20"), []Price{{"a", 1000, 900}, {"c", 5000, 2000}, {"d", 50, 50}}))
	must(t, s.SavePrices(ctx, "experts", on("2026-12-18"), []Price{{"a", 1500, 800}, {"b", 700, 700}, {"c", 4000, 2000}, {"d", 50, 50}}))
	must(t, s.SaveRosters(ctx, "L", on("2026-11-23"), []Roster{{1, "Old name", []string{"a", "b"}}, {2, "Rival", []string{"c"}}}))
	must(t, s.SaveRosters(ctx, "L", on("2026-12-22"), []Roster{{1, "Me", []string{"a", "unknown"}}, {2, "Rival", []string{"c", "d"}}}))
	return l
}

func TestMovers(t *testing.T) {
	s := open(t)
	l := seed(t, s)
	m, err := s.Movers(context.Background(), l, 28, 10)
	must(t, err)
	if m.From != "2026-11-20" || m.To != "2026-12-18" || len(m.Risers) != 2 || len(m.Fallers) != 1 {
		t.Fatalf("%+v", m)
	}
	// b was unranked before, so all of his value is a rise.
	if x := m.Risers[0]; x.ID != "b" || x.Change != 700 || x.Status != "free agent" {
		t.Errorf("%+v", x)
	}
	if x := m.Risers[1]; x.ID != "a" || x.Change != 500 || x.Status != "mine" {
		t.Errorf("%+v", x)
	}
	if x := m.Fallers[0]; x.ID != "c" || x.Change != -1000 || x.Owner != "Rival" {
		t.Errorf("%+v", x)
	}
	l.Superflex = false
	if m, _ = s.Movers(context.Background(), l, 28, 10); m.Fallers[0].ID != "a" {
		t.Error("one-quarterback leagues should use the other price")
	}
	if m, err = s.Movers(context.Background(), l, 365, 10); err != nil || len(m.Risers) != 0 {
		t.Errorf("no old enough prices should mean no movers: %+v %v", m, err)
	}
}

func TestTeamValues(t *testing.T) {
	s := open(t)
	ts, err := s.TeamValues(context.Background(), seed(t, s))
	must(t, err)
	if len(ts) != 2 || !ts[0].Mine || ts[0].Team != "Me" || len(ts[0].Days) != 2 {
		t.Fatalf("%+v", ts)
	}
	// Each day uses the latest prices known by then; unknown players count 0.
	if d := ts[0].Days; d[0].Value != 1000 || d[1].Value != 1500 || d[1].Rank != 2 {
		t.Errorf("%+v", d)
	}
}

func TestReportCard(t *testing.T) {
	s := open(t)
	l, ctx := seed(t, s), context.Background()
	say := func(league, day string, season int, next ...float64) {
		var fs []Forecast
		for i, p := range next {
			fs = append(fs, Forecast{Player: string(rune('a' + i)), Name: string(rune('A' + i)), Pos: "WR", Next: p, Years: -1, Star: -1})
		}
		must(t, s.SaveForecasts(ctx, league, on(day), season, fs))
	}
	say("", "2025-02-01", 2025, .9, .1, .8, .1)
	must(t, s.SaveOutcomes(ctx, "", 2025, map[string]bool{"a": true, "b": false, "c": false, "d": true}, true))
	// A live season replaces the test one, uses the last forecast made before
	// kickoff, and counts players who never appeared as misses.
	say("", "2026-02-01", 2026, .5, .5)
	must(t, s.SaveOutcomes(ctx, "", 2026, map[string]bool{"a": true, "b": true}, true))
	say("L", "2026-01-05", 2026, .1, .9)
	say("L", "2026-08-20", 2026, 1, 0)
	say("L", "2026-12-01", 2026, 0, 1)
	must(t, s.SaveOutcomes(ctx, "L", 2026, map[string]bool{"a": true}, true))
	// Next season has no results yet, so it isn't scored.
	say("L", "2026-12-22", 2027, .5)

	r, err := s.ReportCard(ctx, l.ID, 1)
	must(t, err)
	if len(r.Seasons) != 2 || r.Seasons[0].Live || !r.Seasons[1].Live || r.Seasons[1].Skill != 1 {
		t.Fatalf("%+v", r.Seasons)
	}
	want := 1 - (.01+.01+.64+.81)/4/.25
	if math.Abs(r.Seasons[0].Skill-want) > 1e-6 {
		t.Errorf("skill %.4f want %.4f", r.Seasons[0].Skill, want)
	}
	if r.Misses[0].Name != "C" || r.Surprises[0].Name != "D" {
		t.Errorf("%+v %+v", r.Misses, r.Surprises)
	}
	n := 0
	for _, b := range r.Buckets {
		n += b.Count
	}
	if n != 6 {
		t.Errorf("buckets hold %d players, want 6: %+v", n, r.Buckets)
	}
}

func TestLeagueRollsOver(t *testing.T) {
	s := open(t)
	seed(t, s)
	ctx := context.Background()
	must(t, s.SaveLeague(ctx, League{ID: "L2", Name: "Dynasty", Season: 2027, Superflex: true, MyRoster: 1}, "L"))
	l, err := s.League(ctx, "")
	must(t, err)
	if ts, _ := s.TeamValues(ctx, l); l.ID != "L2" || len(ts) != 2 {
		t.Errorf("history should follow the league to its new ID: %+v %d", l, len(ts))
	}
	if _, err := s.League(ctx, "nope"); err != ErrNoLeague {
		t.Error(err)
	}
}
