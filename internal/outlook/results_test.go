package outlook

import "testing"

func TestExpertValues(t *testing.T) {
	ids := []byte("sleeper_id,fantasypros_id\n9488,23070\nNA,1\n")
	day, v, err := ExpertValues([]byte("player,value_1qb,value_2qb,scrape_date,fp_id\nJSN,10208,9336,2026-12-18,23070\nX,5,5,2026-12-18,1\n"), ids)
	if err != nil || day.Format("2006-01-02") != "2026-12-18" || len(v) != 1 || v["9488"] != [2]float64{9336, 10208} {
		t.Errorf("%v %v %v", day, v, err)
	}
	if _, _, err := ExpertValues([]byte("mergename,dynoECR\nx,1\n"), ids); err == nil {
		t.Error("files without player IDs should fail")
	}
}

func TestResults(t *testing.T) {
	m := &Model{Starters: map[string]int{"WR": 1}, Scoring: map[string]float64{"receiving_yards": .1}, RecBonus: map[string]float64{}}
	stats := []byte("player_id,position,games,receptions,receiving_yards\ng1,WR,10,0,1000\ng2,WR,12,0,900\ng3,WR,3,0,900\ng4,K,16,0,0\n")
	got, err := m.Results(stats, []byte("gsis_id,sleeper_id\ng1,1\ng2,2\ng3,3\ng4,4\n"))
	if err != nil {
		t.Fatal(err)
	}
	// g3 has the best average, but three games isn't a season.
	if len(got) != 3 || !got["1"] || got["2"] || got["3"] {
		t.Error(got)
	}
}

func TestBacktest(t *testing.T) {
	m, _ := Load("")
	past, err := m.Backtest()
	if err != nil || len(past) < 1000 || past[0].Name == "" {
		t.Errorf("%d rows, %v", len(past), err)
	}
}
