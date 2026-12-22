package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/espn"
	"github.com/Kieranshb/football-fantasy-tools/internal/fetch"
	"github.com/Kieranshb/football-fantasy-tools/internal/model"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
	"github.com/Kieranshb/football-fantasy-tools/internal/weather"
)

// Thursday night game (DAL@DET) has kicked off; Sunday games haven't.
var (
	thu = time.Date(2026, 12, 4, 1, 15, 0, 0, time.UTC)
	sun = time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	now = time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
)

func fakeServer(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	js := func(path string, v any) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(v) })
	}
	js("/v1/state/nfl", map[string]any{"week": 14, "season": "2026"})
	js("/v1/user/kb", map[string]any{"user_id": "u1", "username": "kb"})
	js("/v1/user/u1/leagues/nfl/2026", []map[string]any{
		{"league_id": "L1", "name": "Redraft", "settings": map[string]any{"type": 0}},
		{"league_id": "L2", "name": "Dynasty Bros", "settings": map[string]any{"type": 2, "draft_rounds": 1},
			"roster_positions": []string{"QB", "RB", "RB", "WR", "WR", "TE", "FLEX", "SUPER_FLEX", "K", "DEF", "BN", "BN", "BN", "BN", "BN"},
			"scoring_settings": map[string]float64{"pass_yd": 0.04, "pass_td": 4, "rush_yd": 0.1, "rush_td": 6, "rec": 1, "rec_yd": 0.1, "rec_td": 6, "bonus_rec_te": 0.5, "fgm": 3, "xpm": 1, "sack": 1, "int": 2, "pts_allow_14_20": 1, "pts_allow_21_27": 0}},
	})
	js("/v1/league/L2/rosters", []map[string]any{
		{"roster_id": 1, "owner_id": "someone"},
		{"roster_id": 2, "owner_id": "u1",
			"players":  []string{"qb1", "qb2", "rb1", "rb2", "rb3", "wr1", "wr2", "wr3", "wrBuf", "te1", "k1", "DET", "taxiStud", "rbOut", "rbLocked"},
			"starters": []string{"qb1", "rb1", "rbOut", "wr1", "wrBuf", "te1", "rb3", "rbLocked", "k1", "DET"},
			"taxi":     []string{"taxiStud"}},
	})
	pl := func(name, pos, team, inj string) map[string]any {
		return map[string]any{"full_name": name, "position": pos, "fantasy_positions": []string{pos}, "team": team, "injury_status": inj}
	}
	js("/v1/players/nfl", map[string]any{
		"qb1": pl("QB One", "QB", "KC", ""), "qb2": pl("QB Two", "QB", "PHI", ""),
		"rb1": pl("RB One", "RB", "KC", ""), "rb2": pl("RB Two", "RB", "PHI", ""),
		"rb3": pl("RB Three", "RB", "NYG", ""), "rbOut": pl("RB Hurt", "RB", "PHI", "Out"),
		"rbLocked": pl("RB Thursday", "RB", "DAL", ""),
		"wr1":      pl("WR One", "WR", "KC", ""), "wr2": pl("WR Two", "WR", "PHI", ""),
		"wr3": pl("WR Three", "WR", "NYG", "Questionable"), "wrBuf": pl("WR Windy", "WR", "BUF", ""),
		"te1": pl("TE One", "TE", "KC", ""), "k1": pl("K Windy", "K", "BUF", ""),
		"DET":      map[string]any{"position": "DEF", "fantasy_positions": []string{"DEF"}, "team": "DET", "first_name": "Detroit", "last_name": "Lions"},
		"faWR":     pl("Free Agent", "WR", "LV", ""),
		"taxiStud": pl("Taxi Stud", "WR", "KC", ""),
	})

	proj := func(id, team, opp string, stats map[string]float64) map[string]any {
		return map[string]any{"player_id": id, "team": team, "opponent": opp, "stats": stats}
	}
	ppr := func(p float64) map[string]float64 { return map[string]float64{"rec": p / 2, "rec_yd": p * 5} } // = p pts in PPR
	mux.HandleFunc("/projections/nfl/2026/14", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			proj("qb1", "KC", "LV", map[string]float64{"pass_yd": 275, "pass_td": 2}),   // 19
			proj("qb2", "PHI", "NYG", map[string]float64{"pass_yd": 250, "pass_td": 2}), // 18
			proj("rb1", "KC", "LV", ppr(16)), proj("rb2", "PHI", "NYG", ppr(13)),
			proj("rb3", "NYG", "PHI", ppr(6)), proj("rbOut", "PHI", "NYG", ppr(14)),
			proj("rbLocked", "DAL", "DET", ppr(9)),
			proj("wr1", "KC", "LV", ppr(17)), proj("wr2", "PHI", "NYG", ppr(12)),
			proj("wr3", "NYG", "PHI", ppr(11)), proj("wrBuf", "BUF", "NE", ppr(13)),
			proj("te1", "KC", "LV", ppr(10)), proj("faWR", "LV", "KC", ppr(25)), proj("taxiStud", "KC", "LV", ppr(30)),
			proj("k1", "BUF", "NE", map[string]float64{"fgm": 2, "xpm": 2}),
			proj("DET", "DET", "DAL", map[string]float64{"sack": 3, "int": 1, "pts_allow": 18}),
		})
	})
	mux.HandleFunc("/stats/nfl/2026/", func(w http.ResponseWriter, r *http.Request) {
		// NYG defense has been torched by RBs; everyone else average.
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"player_id": "x1", "team": "PHI", "opponent": "NYG", "stats": ppr(30), "player": map[string]any{"position": "RB"}},
			{"player_id": "x2", "team": "KC", "opponent": "LV", "stats": ppr(12), "player": map[string]any{"position": "RB"}},
			{"player_id": "x3", "team": "NE", "opponent": "BUF", "stats": ppr(12), "player": map[string]any{"position": "RB"}},
			{"player_id": "x4", "team": "DET", "opponent": "DAL", "stats": ppr(12), "player": map[string]any{"position": "RB"}},
		})
	})

	js("/projections/nfl/2026", []map[string]any{
		proj("taxiStud", "KC", "", map[string]float64{"adp_dynasty_2qb": 20}),
		proj("faWR", "LV", "", map[string]float64{"adp_dynasty_2qb": 150}),
	})
	js("/v1/players/nfl/trending/add", []map[string]any{{"player_id": "faWR", "count": 5000}, {"player_id": "rb1", "count": 9000}})
	js("/v1/league/L2/traded_picks", []map[string]any{{"season": "2027", "round": 1, "roster_id": 1, "owner_id": 2}})
	js("/v1/league/L2/winners_bracket", []map[string]any{{"t1": 1, "t2": nil, "w": nil}})
	js("/v1/league/L2/users", []map[string]any{{"user_id": "u1", "display_name": "kb", "metadata": map[string]any{"team_name": "KB FC"}}})

	ev := func(home, away string, kick time.Time, indoor bool, details string, ou float64) map[string]any {
		return map[string]any{"competitions": []map[string]any{{
			"date":  kick.Format("2006-01-02T15:04Z"),
			"venue": map[string]any{"fullName": "x", "indoor": indoor},
			"competitors": []map[string]any{
				{"homeAway": "home", "team": map[string]any{"abbreviation": home}},
				{"homeAway": "away", "team": map[string]any{"abbreviation": away}},
			},
			"odds": []map[string]any{{"details": details, "overUnder": ou}},
		}}}
	}
	js("/espn/scoreboard", map[string]any{"events": []any{
		ev("DET", "DAL", thu, true, "DET -3.5", 51.5),
		ev("KC", "LV", sun, false, "KC -10", 47),
		ev("NYG", "PHI", sun, false, "PHI -7", 42),
		ev("BUF", "NE", sun, false, "BUF -6.5", 40.5),
	}})
	mux.HandleFunc("/meteo", func(w http.ResponseWriter, r *http.Request) {
		wind := 6.0
		if strings.HasPrefix(r.URL.Query().Get("latitude"), "42.77") { // Buffalo
			wind = 24
		}
		var times []string
		var temp, prec, wnd []float64
		for h := 0; h < 24; h++ {
			times = append(times, time.Date(2026, 12, 6, h, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
			temp, prec, wnd = append(temp, 30), append(prec, 0), append(wnd, wind)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"hourly": map[string]any{
			"time": times, "temperature_2m": temp, "precipitation": prec, "wind_speed_10m": wnd, "wind_gusts_10m": wnd}})
	})
	return httptest.NewServer(mux)
}

func TestEndToEnd(t *testing.T) {
	srv := fakeServer(t)
	defer srv.Close()
	f := fetch.New("") // no disk cache
	d := Deps{
		Sleeper: &sleeper.Client{Base: srv.URL, F: f},
		ESPN:    &espn.Client{Base: srv.URL + "/espn", F: f},
		Weather: &weather.Client{Base: srv.URL + "/meteo", F: f},
	}
	rep, err := Run(context.Background(), Options{Username: "kb", Now: now, Weights: model.DefaultWeights()}, d)
	if err != nil {
		t.Fatal(err)
	}
	if rep.LeagueID != "L2" {
		t.Fatalf("should auto-pick the single dynasty league, got %s", rep.LeagueID)
	}

	starters := map[string]string{}
	for _, sp := range rep.Optimal {
		if sp.Player != nil {
			starters[sp.Player.ID] = sp.Slot
			t.Logf("%-10s %-12s base %5.1f score %5.1f  %s", sp.Slot, sp.Player.Name, sp.Player.Base, sp.Player.Score, sp.Player.Notes)
		}
	}
	for _, w := range rep.Warnings {
		t.Log("warn:", w)
	}

	if starters["rbLocked"] != "SUPER_FLEX" {
		t.Errorf("locked Thursday starter must stay in SUPER_FLEX, got %q", starters["rbLocked"])
	}
	if _, ok := starters["taxiStud"]; ok {
		t.Error("taxi squad player must not start")
	}
	if _, ok := starters["rbOut"]; ok {
		t.Error("OUT player must not start")
	}
	if starters["rb2"] == "" {
		t.Error("rb2 (soft NYG matchup) should replace the injured starter")
	}
	if rep.OptimalTotal <= rep.CurrentTotal {
		t.Errorf("optimal %.1f should beat current %.1f", rep.OptimalTotal, rep.CurrentTotal)
	}

	byID := map[string]*PlayerEval{}
	for _, sp := range rep.Optimal {
		if sp.Player != nil {
			byID[sp.Player.ID] = sp.Player
		}
	}
	for _, p := range rep.Bench {
		byID[p.ID] = p
	}
	for _, id := range []string{"k1", "wrBuf"} {
		if p := byID[id]; p == nil || p.Score >= p.Base || !strings.Contains(p.Notes, "wind") {
			t.Errorf("%s in 24mph wind should be penalised: %+v", id, p)
		}
	}
	if byID["wrBuf"].Score >= byID["wr2"].Score {
		t.Error("windy WR should now rank below the calm-weather WR with a lower base")
	}
	if q := byID["wr3"]; q == nil || !strings.Contains(q.Notes, "Q") {
		t.Errorf("questionable tag missing: %+v", q)
	}
	if te := byID["te1"]; te == nil || te.Base != 12.5 {
		t.Errorf("TE premium (+0.5/rec on 5 rec) should lift 10 PPR → 12.5, got %+v", te)
	}
}

func TestAnalyze(t *testing.T) {
	srv := fakeServer(t)
	defer srv.Close()
	d := Deps{Sleeper: &sleeper.Client{Base: srv.URL, F: fetch.New("")}}
	rep, err := Analyze(context.Background(), Options{Username: "kb"}, d, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Warnings) > 0 {
		t.Errorf("unexpected warnings: %v", rep.Warnings)
	}
	a := rep.Adds
	if len(a.StartNow) != 1 || a.StartNow[0].ID != "faWR" || a.StartNow[0].Gain <= 0 {
		t.Errorf("free agent projected for 25 should improve the lineup: %+v", a.StartNow)
	}
	if len(a.Stashes) != 1 || a.Stashes[0].ADP != 150 || a.Stashes[0].Adds != 5000 {
		t.Errorf("only the unrostered player should be a stash: %+v", a.Stashes)
	}
	if m := rep.Draft.Mine; len(m) != 2 || m[0].Overall != 1 || m[0].Approx || !m[1].Approx || len(m[0].Targets) == 0 {
		t.Errorf("should hold its own settled 1.01 and the playoff team's pick: %+v", m)
	}
}
