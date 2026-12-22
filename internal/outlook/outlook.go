// Package outlook predicts whether a player will be a fantasy starter over the
// next three seasons. The model is a set of logistic regressions, one per
// position and horizon, trained by training/train.py on every NFL season since
// 2003 and embedded here as plain weights.
package outlook

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Public data, refreshed nightly or weekly by their maintainers.
const (
	StatsURL  = "https://github.com/nflverse/nflverse-data/releases/download/stats_player/stats_player_reg_%d.csv"
	IDsURL    = "https://raw.githubusercontent.com/dynastyprocess/data/master/files/db_playerids.csv"
	ValuesURL = "https://raw.githubusercontent.com/dynastyprocess/data/master/files/values-players.csv"
)

//go:embed model.json
var modelJSON []byte

//go:embed history.csv
var historyCSV []byte

//go:embed backtest.csv
var backtestCSV []byte

type logit struct {
	Intercept float64            `json:"intercept"`
	Weights   map[string]float64 `json:"weights"`
}

func (l logit) prob(x map[string]float64) float64 {
	z := l.Intercept
	for k, w := range l.Weights {
		z += w * x[k]
	}
	return 1 / (1 + math.Exp(-z))
}

// Model is what train.py exports.
type Model struct {
	Season    int                         `json:"season"`
	Teams     int                         `json:"teams"`
	Slots     []string                    `json:"slots"`
	Starters  map[string]int              `json:"starters"`
	Peak      map[string]float64          `json:"peak"`
	Scoring   map[string]float64          `json:"scoring"`
	RecBonus  map[string]float64          `json:"rec_bonus"` // extra points per catch, by position
	Sleeper   map[string]float64          `json:"sleeper_scoring"`
	Positions map[string]map[string]logit `json:"positions"`
	Rookies   map[string]map[string]logit `json:"rookies"`
	Blend     map[string]map[string]logit `json:"blend"` // how to mix in expert values

	history  []byte
	backtest []byte
}

// Load reads a model that train.py wrote to dir, or the built-in one if dir is
// empty.
func Load(dir string) (*Model, error) {
	m, raw := Model{history: historyCSV, backtest: backtestCSV}, modelJSON
	if dir != "" {
		var err error
		if raw, err = os.ReadFile(filepath.Join(dir, "model.json")); err != nil {
			return nil, err
		}
		if m.history, err = os.ReadFile(filepath.Join(dir, "history.csv")); err != nil {
			return nil, err
		}
		m.backtest, _ = os.ReadFile(filepath.Join(dir, "backtest.csv")) // older models don't have one
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("outlook model: %w", err)
	}
	return &m, nil
}

// Outlook is one player's forecast. A starter season is 8+ games at a
// points-per-game good enough to start in a league this size.
type Outlook struct {
	Next   float64 `json:"starter_next_year"`
	Years  float64 `json:"starter_seasons_next_3"` // expected number, 0-3
	Star   float64 `json:"star_within_3"`          // at least one top-tier season
	Pos    string  `json:"pos"`
	Rank   int     `json:"model_rank"`  // within position, by Years from stats alone
	Market int     `json:"market_rank"` // within position, by expert dynasty value; 0 = unranked

	p map[string]float64 // stats-only forecasts, by label
}

var labels = []string{"start1", "start2", "start3", "star123"}

func (o *Outlook) set(p map[string]float64) {
	o.Next, o.Years, o.Star = p["start1"], p["start1"]+p["start2"]+p["start3"], p["star123"]
}

// blend mixes a stats-only forecast with what the experts think a player is
// worth. It must match blend_features() in training/train.py.
func (m *Model) blend(pos, label string, p, value float64) float64 {
	l, ok := m.Blend[pos][label]
	if !ok {
		return p
	}
	p = math.Min(.999, math.Max(.001, p))
	return l.prob(map[string]float64{"model": math.Log(p / (1 - p)), "log_value": math.Log1p(value), "value": value / 1000})
}

// Gap is how much higher the model ranks a player than the market does. In
// 2020-24, players the model had 8+ spots higher started more often the next
// year than ones it had 8+ lower (41% v 36%) despite being cheaper, but by year
// three the market was right (20% v 30%). So it's a win-now signal only.
func (o Outlook) Gap() int {
	limit := map[string]int{"QB": 32, "RB": 50, "WR": 70, "TE": 24}[o.Pos]
	if o.Market == 0 || min(o.Market, o.Rank) > limit {
		return 0
	}
	return o.Market - o.Rank
}

type table struct {
	col  map[string]int
	rows [][]string
}

func read(b []byte) (table, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\ufeff"))))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return table{}, fmt.Errorf("bad CSV: %v", err)
	}
	t := table{map[string]int{}, rows[1:]}
	for i, h := range rows[0] {
		t.col[h] = i
	}
	return t, nil
}

func (t table) need(cols ...string) error {
	for _, c := range cols {
		if _, ok := t.col[c]; !ok {
			return fmt.Errorf("column %q is missing; the source may have changed", c)
		}
	}
	return nil
}

func (t table) str(row []string, c string) string {
	if i, ok := t.col[c]; ok && i < len(row) && row[i] != "NA" {
		return row[i]
	}
	return ""
}

func (t table) num(row []string, c string) float64 {
	v, _ := strconv.ParseFloat(t.str(row, c), 64)
	return v
}

type bio struct {
	rookie               int
	birth                string
	pick                 float64
	rPrev, oppPrev, best float64
}

// Predict forecasts everyone who has played this season, keyed by gsis ID.
// extra supplies bios for players who debuted after the model was trained.
func (m *Model) Predict(stats []byte, extra map[string]bio) (map[string]Outlook, error) {
	t, err := read(stats)
	if err != nil {
		return nil, fmt.Errorf("season stats: %w", err)
	}
	if err := t.need("player_id", "position", "games", "attempts", "carries", "targets", "target_share", "receptions", "rushing_yards"); err != nil {
		return nil, fmt.Errorf("season stats: %w", err)
	}
	for c := range m.Scoring {
		if err := t.need(c); err != nil {
			return nil, fmt.Errorf("season stats: %w", err)
		}
	}
	h, err := read(m.history)
	if err != nil {
		return nil, err
	}
	bios := map[string]bio{}
	for id, b := range extra {
		bios[id] = b
	}
	for _, r := range h.rows {
		bios[h.str(r, "gsis_id")] = bio{int(h.num(r, "rookie")), h.str(r, "birth"), h.num(r, "pick"),
			h.num(r, "r_prev"), h.num(r, "opp_prev"), h.num(r, "best")}
	}

	mostGames := 0.0
	for _, r := range t.rows {
		mostGames = math.Max(mostGames, t.num(r, "games"))
	}
	out := map[string]Outlook{}
	for _, r := range t.rows {
		id, pos, games := t.str(r, "player_id"), position(t.str(r, "position")), t.num(r, "games")
		b, known := bios[id]
		models := m.Positions[pos]
		if models == nil || !known || games == 0 {
			continue
		}
		x := m.features(t, r, pos, games/mostGames, b)
		o := Outlook{Pos: pos, p: map[string]float64{}}
		for _, l := range labels {
			o.p[l] = models[l].prob(x)
		}
		o.set(o.p)
		out[id] = o
	}
	return out, nil
}

func position(p string) string {
	if p == "FB" || p == "HB" {
		return "RB"
	}
	return p
}

func (m *Model) points(t table, r []string, pos string) float64 {
	fp := m.RecBonus[pos] * t.num(r, "receptions")
	for c, w := range m.Scoring {
		fp += w * t.num(r, c)
	}
	return fp
}

// features must match features() in training/train.py.
func (m *Model) features(t table, r []string, pos string, gfrac float64, b bio) map[string]float64 {
	games := t.num(r, "games")
	fp := m.points(t, r, pos)
	opp := t.num(r, "carries")
	last := t.num(r, "target_share")
	if pos == "QB" {
		opp += t.num(r, "attempts")
		last = t.num(r, "rushing_yards") / games
	} else {
		opp += t.num(r, "targets")
	}
	opp /= games
	rating := fp / (games + 1.5)
	exp := float64(max(0, m.Season-b.rookie))
	age := 26.0
	if d, err := time.Parse("2006-01-02", b.birth); err == nil {
		end := time.Date(m.Season, 12, 31, 0, 0, 0, 0, time.UTC)
		age = math.Floor(end.Sub(d).Hours()/24) / 365.25
	}
	capital := math.Log(261 / math.Min(260, math.Max(1, b.pick)))

	x := map[string]float64{"r": rating, "r_prev": b.rPrev, "best": math.Max(rating, b.best), "opp": opp, "gfrac": gfrac,
		"young": math.Max(0, m.Peak[pos]-age), "old": math.Max(0, age-m.Peak[pos]), "capital": capital, "last": last}
	switch exp {
	case 0:
		x["first_year"] = 1
	case 1:
		x["second_year"] = 1
	}
	if exp > 0 {
		x["opp_growth"] = opp - b.oppPrev
	}
	if exp <= 2 {
		x["capital_early"] = capital
	}
	return x
}

// BySleeperID predicts and ranks players, keyed the way Sleeper knows them,
// and blends in the expert consensus from values. Without values, forecasts
// come from stats alone.
func (m *Model) BySleeperID(stats, ids, values []byte, superflex bool) (map[string]Outlook, error) {
	t, err := read(ids)
	if err == nil {
		err = t.need("gsis_id", "sleeper_id", "fantasypros_id", "birthdate", "draft_year", "draft_ovr", "position")
	}
	if err != nil {
		return nil, fmt.Errorf("player IDs: %w", err)
	}
	toSleeper, fpToSleeper, posOf := map[string]string{}, map[string]string{}, map[string]string{}
	extra := map[string]bio{}
	for _, r := range t.rows {
		sid := t.str(r, "sleeper_id")
		if sid == "" {
			continue
		}
		posOf[sid] = t.str(r, "position")
		if fp := t.str(r, "fantasypros_id"); fp != "" {
			fpToSleeper[fp] = sid
		}
		if g := t.str(r, "gsis_id"); g != "" {
			toSleeper[g] = sid
			pick := t.num(r, "draft_ovr")
			if pick == 0 {
				pick = 260
			}
			extra[g] = bio{rookie: int(t.num(r, "draft_year")), birth: t.str(r, "birthdate"), pick: pick}
		}
	}
	byGSIS, err := m.Predict(stats, extra)
	if err != nil {
		return nil, err
	}
	out := map[string]Outlook{}
	for g, o := range byGSIS {
		if sid := toSleeper[g]; sid != "" {
			out[sid] = o
		}
	}
	rankBy(out, func(o Outlook) float64 { return o.Years }, func(o *Outlook, n int) { o.Rank = n })

	v, err := read(values)
	col := "value_1qb"
	if superflex {
		col = "value_2qb"
	}
	if err == nil {
		err = v.need("fp_id", "pos", col)
	}
	if err != nil {
		return out, fmt.Errorf("expert values: %w", err) // still useful without them
	}
	worth := map[string][]struct {
		id string
		v  float64
	}{}
	for _, r := range v.rows {
		if sid, pos := fpToSleeper[v.str(r, "fp_id")], v.str(r, "pos"); sid != "" {
			worth[pos] = append(worth[pos], struct {
				id string
				v  float64
			}{sid, v.num(r, col)})
		}
	}
	value := map[string]float64{}
	for _, ps := range worth {
		for _, p := range ps {
			value[p.id] = p.v
		}
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].v > ps[j].v })
		for i, p := range ps {
			if o, ok := out[p.id]; ok {
				o.Market = i + 1
				out[p.id] = o
			}
		}
	}
	for id, o := range out {
		p := map[string]float64{}
		for _, l := range labels {
			p[l] = m.blend(o.Pos, l, o.p[l], value[id])
		}
		o.set(p)
		out[id] = o
	}
	return out, nil
}

func rankBy(all map[string]Outlook, key func(Outlook) float64, set func(*Outlook, int)) {
	byPos := map[string][]string{}
	for id, o := range all {
		byPos[o.Pos] = append(byPos[o.Pos], id)
	}
	for _, ids := range byPos {
		sort.Slice(ids, func(i, j int) bool {
			if a, b := key(all[ids[i]]), key(all[ids[j]]); a != b {
				return a > b
			}
			return ids[i] < ids[j]
		})
		for i, id := range ids {
			o := all[id]
			set(&o, i+1)
			all[id] = o
		}
	}
}

// RookieOdds is the chance that a rookie at pos has a starter season, and a
// star one, in his first three years, going only by where the NFL drafts him.
// projection is a range such as "Top 10", "Round 2" or "Day 3".
func (m *Model) RookieOdds(pos, projection string) (starter, star float64, ok bool) {
	pick, known := map[string]float64{"top 10": 5, "round 1": 20, "round 2": 48, "round 3": 80, "day 3": 170}[strings.ToLower(projection)]
	models := m.Rookies[pos]
	if !known || models == nil {
		return 0, 0, false
	}
	x := map[string]float64{"capital": math.Log(261 / pick)}
	// Few players go this early, so don't claim near-certainty.
	return math.Min(.95, models["start"].prob(x)), math.Min(.95, models["star"].prob(x)), true
}

// Mismatch describes how a league differs from the one the model was trained
// for, in scoring or in how many players start.
func (m *Model) Mismatch(scoring map[string]float64, slots []string, teams int) []string {
	keys := map[string]bool{"pass_yd": true, "pass_td": true, "pass_int": true, "pass_fd": true, "pass_att": true, "pass_cmp": true, "pass_sack": true,
		"rush_yd": true, "rush_td": true, "rush_fd": true, "rush_att": true, "rec": true, "rec_yd": true, "rec_td": true, "rec_fd": true,
		"fum_lost": true, "bonus_rec_rb": true, "bonus_rec_wr": true, "bonus_rec_te": true}
	var out []string
	for k := range keys {
		if math.Abs(scoring[k]-m.Sleeper[k]) > 1e-6 {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	var offense []string
	for _, s := range slots {
		switch s {
		case "QB", "RB", "WR", "TE", "FLEX", "WRRB_FLEX", "REC_FLEX", "SUPER_FLEX":
			offense = append(offense, s)
		}
	}
	want := slices.Clone(m.Slots)
	sort.Strings(offense)
	sort.Strings(want)
	if !slices.Equal(offense, want) {
		out = append(out, "lineup slots")
	}
	if teams != m.Teams {
		out = append(out, "number of teams")
	}
	return out
}
