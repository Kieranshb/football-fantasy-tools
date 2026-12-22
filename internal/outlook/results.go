package outlook

import (
	"fmt"
	"sort"
	"time"
)

// Past is a forecast for a season the model hadn't seen, and what happened.
type Past struct {
	Season  int // the season being forecast
	Player  string
	Name    string
	Pos     string
	Next    float64
	Starter bool
}

// Backtest returns the forecasts train.py made while testing itself.
func (m *Model) Backtest() ([]Past, error) {
	if len(m.backtest) == 0 {
		return nil, nil
	}
	t, err := read(m.backtest)
	if err != nil {
		return nil, err
	}
	if err := t.need("season", "gsis_id", "name", "pos", "next_year", "starter"); err != nil {
		return nil, fmt.Errorf("backtest: %w", err)
	}
	var out []Past
	for _, r := range t.rows {
		out = append(out, Past{int(t.num(r, "season")), t.str(r, "gsis_id"), t.str(r, "name"), t.str(r, "pos"), t.num(r, "next_year"), t.num(r, "starter") == 1})
	}
	return out, nil
}

// Results says who had a starter season: 8+ games, with points per game inside
// the number this league starts at the position. Everyone who played is listed,
// by Sleeper ID. It must match load() in training/train.py.
func (m *Model) Results(stats, ids []byte) (map[string]bool, error) {
	t, err := read(stats)
	if err != nil {
		return nil, fmt.Errorf("season stats: %w", err)
	}
	for c := range m.Scoring {
		if err := t.need("player_id", "position", "games", "receptions", c); err != nil {
			return nil, fmt.Errorf("season stats: %w", err)
		}
	}
	sleeper, err := sleeperIDs(ids)
	if err != nil {
		return nil, err
	}
	type season struct {
		id  string
		ppg float64
	}
	byPos := map[string][]season{}
	out := map[string]bool{}
	for _, r := range t.rows {
		pos, games := position(t.str(r, "position")), t.num(r, "games")
		if m.Starters[pos] == 0 || games == 0 {
			continue
		}
		id := t.str(r, "player_id")
		if s := sleeper[id]; s != "" {
			out[s] = false
		}
		if games >= 8 {
			byPos[pos] = append(byPos[pos], season{id, m.points(t, r, pos) / games})
		}
	}
	for pos, ss := range byPos {
		sort.Slice(ss, func(i, j int) bool { return ss[i].ppg > ss[j].ppg })
		for _, s := range ss[:min(len(ss), m.Starters[pos])] {
			if id := sleeper[s.id]; id != "" {
				out[id] = true
			}
		}
	}
	return out, nil
}

// ExpertValues reads DynastyProcess prices by Sleeper ID. Snapshots from before
// May 2020 have no player IDs and return an error. day is when they were
// gathered, or zero if the file doesn't say. Each value is superflex, then 1QB.
func ExpertValues(values, ids []byte) (day time.Time, worth map[string][2]float64, err error) {
	v, err := read(values)
	if err == nil {
		err = v.need("fp_id", "value_1qb", "value_2qb")
	}
	if err != nil {
		return day, nil, fmt.Errorf("expert values: %w", err)
	}
	t, err := read(ids)
	if err == nil {
		err = t.need("sleeper_id", "fantasypros_id")
	}
	if err != nil {
		return day, nil, fmt.Errorf("player IDs: %w", err)
	}
	sleeper := map[string]string{}
	for _, r := range t.rows {
		if fp := t.str(r, "fantasypros_id"); fp != "" {
			sleeper[fp] = t.str(r, "sleeper_id")
		}
	}
	out := map[string][2]float64{}
	for _, r := range v.rows {
		if day.IsZero() {
			day, _ = time.Parse("2006-01-02", v.str(r, "scrape_date"))
		}
		if id := sleeper[v.str(r, "fp_id")]; id != "" {
			out[id] = [2]float64{v.num(r, "value_2qb"), v.num(r, "value_1qb")}
		}
	}
	return day, out, nil
}

func sleeperIDs(ids []byte) (map[string]string, error) {
	t, err := read(ids)
	if err == nil {
		err = t.need("gsis_id", "sleeper_id")
	}
	if err != nil {
		return nil, fmt.Errorf("player IDs: %w", err)
	}
	out := map[string]string{}
	for _, r := range t.rows {
		if g := t.str(r, "gsis_id"); g != "" {
			out[g] = t.str(r, "sleeper_id")
		}
	}
	return out, nil
}
