// Package trade weighs trades two ways: what the market says each side is
// worth, and what each side's best lineup looks like over the next three years.
// Market values come from Dynasty Dealer (dynastydealer.com), which works them
// out from real Sleeper trades. They're free to use with a visible link back.
package trade

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Kieranshb/football-fantasy-tools/internal/analysis"
	"github.com/Kieranshb/football-fantasy-tools/internal/lineup"
)

const (
	ValuesURL = "https://www.dynastydealer.com/api/player-values?perSlot=true"
	Credit    = "Trade values by Dynasty Dealer: https://www.dynastydealer.com"
)

// Values is the market price of players (by Sleeper ID) and rookie picks.
type Values struct {
	Player map[string]float64
	pick   map[string]float64 // "2027 1.04" or "2027 1 mid"
}

var (
	slotName  = regexp.MustCompile(`^(\d{4}) Pick (\d+)\.(\d+)$`)
	rangeName = regexp.MustCompile(`^(\d{4}) Round (\d+) (Early|Mid|Late)$`)
)

func ParseValues(b []byte) (Values, error) {
	var raw struct {
		Players []struct {
			ID       string  `json:"sleeper_id"`
			Name     string  `json:"name"`
			Position string  `json:"position"`
			Value    float64 `json:"current_value"`
		} `json:"players"`
	}
	v := Values{map[string]float64{}, map[string]float64{}}
	if err := json.Unmarshal(b, &raw); err != nil {
		return v, fmt.Errorf("trade values: %w", err)
	}
	for _, p := range raw.Players {
		if p.Position != "PICK" {
			v.Player[p.ID] = p.Value
		} else if m := slotName.FindStringSubmatch(p.Name); m != nil {
			slot, _ := strconv.Atoi(m[3])
			v.pick[fmt.Sprintf("%s %s.%02d", m[1], m[2], slot)] = p.Value
		} else if m := rangeName.FindStringSubmatch(p.Name); m != nil {
			v.pick[fmt.Sprintf("%s %s %s", m[1], m[2], strings.ToLower(m[3]))] = p.Value
		}
	}
	if len(v.Player) == 0 || len(v.pick) == 0 {
		return v, fmt.Errorf("trade values: no players or picks found; the source may have changed")
	}
	return v, nil
}

// Picks lists pick prices by name, such as "2027 1.04" or "2027 1 mid".
func (v Values) Picks() map[string]float64 { return v.pick }

// Pick prices a pick by its slot if known, else by which third of the round
// it's in, else as a middle pick.
func (v Values) Pick(p analysis.Pick, teams int) float64 {
	if p.Slot == 0 {
		return v.pick[fmt.Sprintf("%d %d mid", p.Season, p.Round)]
	}
	if x, ok := v.pick[fmt.Sprintf("%d %d.%02d", p.Season, p.Round, p.Slot)]; ok && !p.Approx {
		return x
	}
	third := []string{"early", "mid", "late"}[min(2, 3*(p.Slot-1)/teams)]
	return v.pick[fmt.Sprintf("%d %d %s", p.Season, p.Round, third)]
}

// Asset is a player or a pick. Value is what he's worth above a free agent:
// the raw market numbers are flat enough that three bench players would
// otherwise add up to a superstar.
type Asset struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Alias    string   `json:"-"`              // "2027 1.04" for a pick whose slot is known
	Pos      string   `json:"pos"`            // "1st" and so on for picks
	Team     string   `json:"team,omitempty"` // in the NFL
	Market   float64  `json:"market"`
	Value    float64  `json:"value"`
	Years    float64  `json:"starter_seasons_next_3"`
	Eligible []string `json:"-"`
	Pick     bool     `json:"pick"`
	Age      float64  `json:"age,omitempty"`
	Season   int      `json:"season,omitempty"`      // of a pick
	NoRead   bool     `json:"no_forecast,omitempty"` // hasn't played this season
}

type Team struct {
	ID     int
	Name   string
	Assets []Asset
}

type League struct {
	Slots []string // starting slots only
	Teams []Team
}

// strength is how many starter seasons a team's best lineup should produce over
// three years. Depth beyond the lineup doesn't count. Picks count as the player
// they should become; see PricePicks.
func (l League) strength(assets []Asset) float64 {
	cands := make([]lineup.Candidate, 0, len(assets))
	for _, a := range assets {
		cands = append(cands, lineup.Candidate{ID: a.ID, Positions: a.Eligible, Score: a.Years})
	}
	total := 0.0
	for _, j := range lineup.Solve(l.Slots, cands) {
		if j >= 0 {
			total += cands[j].Score
		}
	}
	return total
}

// PricePicks gives each pick the forecast of an average player with the same
// market price, for the share of the next three seasons he'd be around: all of
// them for the coming draft, two for the one after, one for the last. Without
// this, selling every future pick would look free. season is the one just
// played.
func (l League) PricePicks(season int) {
	var known []Asset
	for _, t := range l.Teams {
		for _, a := range t.Assets {
			if !a.Pick && !a.NoRead && a.Value > 0 {
				known = append(known, a)
			}
		}
	}
	for _, t := range l.Teams {
		for i := range t.Assets {
			a := &t.Assets[i]
			if !a.Pick {
				continue
			}
			a.Eligible, a.Years = []string{"RB", "WR", "TE"}, 0
			if a.Value <= 0 || len(known) == 0 {
				continue
			}
			sort.Slice(known, func(i, j int) bool { return math.Abs(known[i].Value-a.Value) < math.Abs(known[j].Value-a.Value) })
			n := min(10, len(known))
			for _, k := range known[:n] {
				a.Years += k.Years / float64(n)
			}
			a.Years *= math.Max(0, float64(4-(a.Season-season))/3)
		}
	}
}

type Trade struct {
	With      string  `json:"with"`
	Give      []Asset `json:"give"`
	Get       []Asset `json:"get"`
	GiveValue float64 `json:"give_value"`
	GetValue  float64 `json:"get_value"`
	MyGain    float64 `json:"my_gain"`    // starter seasons over three years
	TheirGain float64 `json:"their_gain"` // the same for them
	Verdict   string  `json:"verdict"`
	Caution   string  `json:"caution,omitempty"` // who I'd get that is likely to lose value
}

// A side giving up the best piece in an uneven swap should come out ahead,
// because roster spots are scarce. How much is a rule of thumb.
const starPremium = 1.25

// needed is the least each side should accept for what it gives up.
func needed(out, in []Asset) float64 {
	if len(out) < len(in) && best(out) > best(in) {
		return sum(out) * starPremium
	}
	return sum(out)
}

func sum(as []Asset) (t float64) {
	for _, a := range as {
		t += a.Value
	}
	return t
}

func best(as []Asset) (m float64) {
	for _, a := range as {
		m = math.Max(m, a.Value)
	}
	return m
}

func swap(assets, out, in []Asset) []Asset {
	kept := make([]Asset, 0, len(assets)+len(in))
	for _, a := range assets {
		if !slices.ContainsFunc(out, func(o Asset) bool { return o.ID == a.ID }) {
			kept = append(kept, a)
		}
	}
	return append(kept, in...)
}

// fadingAge is when running backs, receivers and tight ends start losing value
// fast. On DynastyProcess prices from 2020 to 2026, those this old lost about 40%
// in total over the next year; the under-25s lost about 10%.
const fadingAge = 27

// caution names the players in a side whose price is likely to drop. Those worth
// no more than a free agent have nothing to lose.
func caution(get []Asset) string {
	var who []string
	for _, a := range get {
		if a.Value > 0 && a.Age >= fadingAge && slices.Contains([]string{"RB", "WR", "TE"}, a.Pos) {
			who = append(who, fmt.Sprintf("%s (age %.0f)", a.Name, math.Floor(a.Age)))
		}
	}
	if len(who) == 0 {
		return ""
	}
	return fmt.Sprintf("%s could be hard to resell: RBs, WRs and TEs aged %d+ have lost about 40%% of their value over the next year", strings.Join(who, " and "), fadingAge)
}

// tolerance is how far apart two sides can be and still be a fair offer.
const tolerance = 0.08

// Judge scores one trade between me and them.
func (l League) Judge(me, them Team, give, get []Asset) Trade {
	t := l.judge(me, them, give, get, l.strength(me.Assets), l.strength(them.Assets))
	t.Caution = caution(get)
	return t
}

func (l League) judge(me, them Team, give, get []Asset, mine, theirs float64) Trade {
	t := Trade{With: them.Name, Give: give, Get: get, GiveValue: sum(give), GetValue: sum(get),
		MyGain:    l.strength(swap(me.Assets, give, get)) - mine,
		TheirGain: l.strength(swap(them.Assets, get, give)) - theirs}
	short, over := needed(give, get)-t.GetValue, needed(get, give)-t.GiveValue
	margin := tolerance * math.Max(t.GiveValue, t.GetValue)
	switch {
	case short > margin:
		t.Verdict = "you give up too much value"
	case over > margin:
		t.Verdict = "they'd likely say no: you're offering too little"
	case t.MyGain >= 0.1:
		t.Verdict = "fair, and it helps your lineup"
	case t.MyGain <= -0.1:
		t.Verdict = "fair on value, but your lineup gets weaker"
	default:
		t.Verdict = "fair, with little effect on your lineup"
	}
	return t
}

// Find suggests fair trades that make both teams' next three years better, or
// at least leave the other team no worse off.
func (l League) Find(meID, limit int) []Trade {
	var me Team
	for _, t := range l.Teams {
		if t.ID == meID {
			me = t
		}
	}
	mine := l.strength(me.Assets)
	myPacks := packs(me.Assets)
	var found []Trade
	for _, them := range l.Teams {
		if them.ID == meID {
			continue
		}
		theirs := l.strength(them.Assets)
		for _, give := range myPacks {
			for _, get := range packs(them.Assets) {
				if len(give)+len(get) > 3 || allPicks(give) && allPicks(get) {
					continue
				}
				gv, tv := sum(give), sum(get)
				margin := tolerance * math.Max(gv, tv)
				if needed(give, get)-tv > margin || needed(get, give)-gv > margin {
					continue
				}
				t := l.judge(me, them, give, get, mine, theirs)
				if t.MyGain < 0.25 || t.TheirGain < -0.1 {
					continue
				}
				found = append(found, t)
			}
		}
	}
	// Best for me first, with some credit for trades they'd like too.
	score := func(t Trade) float64 {
		return t.MyGain + 0.5*math.Max(-1, math.Min(1, t.TheirGain)) - 0.1*float64(len(t.Give)+len(t.Get)-2)
	}
	sort.SliceStable(found, func(i, j int) bool { return score(found[i]) > score(found[j]) })

	// Variety: no player headlines more than two suggestions, no team more than three.
	var out []Trade
	seen, with := map[string]int{}, map[string]int{}
	for _, t := range found {
		lead := []string{headline(t.Give), headline(t.Get)}
		if with[t.With] >= 3 || seen["give"+lead[0]] >= 3 || seen["get"+lead[1]] >= 1 {
			continue
		}
		seen["give"+lead[0]]++
		seen["get"+lead[1]]++
		with[t.With]++
		t.Caution = caution(t.Get)
		if out = append(out, t); len(out) == limit {
			break
		}
	}
	return out
}

// packs are every one- and two-piece offer worth making.
func packs(assets []Asset) [][]Asset {
	var use []Asset
	for _, a := range assets {
		if a.Value > 0 && !a.NoRead {
			use = append(use, a)
		}
	}
	var out [][]Asset
	for i, a := range use {
		out = append(out, []Asset{a})
		for _, b := range use[i+1:] {
			out = append(out, []Asset{a, b})
		}
	}
	return out
}

func allPicks(as []Asset) bool {
	return !slices.ContainsFunc(as, func(a Asset) bool { return !a.Pick })
}

func headline(as []Asset) string {
	top := as[0]
	for _, a := range as {
		if a.Value > top.Value {
			top = a
		}
	}
	return top.ID
}

// Lookup finds assets by name: "bryce young", "2027 1.04" or "2028 2nd". It
// says which team holds them; meID's own come from that team only.
func (l League) Lookup(names string, meID int, mine bool) (Team, []Asset, error) {
	var owner *Team
	var out []Asset
	for _, name := range strings.Split(names, ",") {
		q := plain(name)
		if q == "" {
			continue
		}
		type hit struct {
			team  *Team
			asset Asset
		}
		var exact, partial []hit
		for i := range l.Teams {
			t := &l.Teams[i]
			if (t.ID == meID) != mine {
				continue
			}
			for _, a := range t.Assets {
				if slices.ContainsFunc(out, func(o Asset) bool { return o.ID == a.ID }) {
					continue
				}
				if n := plain(a.Name); n == q || a.Alias != "" && plain(a.Alias) == q {
					exact = append(exact, hit{t, a})
				} else if strings.Contains(n, q) {
					partial = append(partial, hit{t, a})
				}
			}
		}
		hits := exact
		if len(hits) == 0 {
			hits = partial
		}
		if owner != nil { // the rest of the deal is with the same team
			hits = slices.DeleteFunc(hits, func(h hit) bool { return h.team.ID != owner.ID })
		}
		where := "on another team"
		if mine {
			where = "on your team"
		} else if owner != nil {
			where = "with " + owner.Name
		}
		switch {
		case len(hits) == 0:
			return Team{}, nil, fmt.Errorf("couldn't find %q %s", strings.TrimSpace(name), where)
		case len(hits) > 1:
			var which []string
			for _, h := range hits[:min(5, len(hits))] {
				which = append(which, fmt.Sprintf("%s (%s)", h.asset.Name, h.team.Name))
			}
			return Team{}, nil, fmt.Errorf("%q could be: %s. Name players first and use the full name", strings.TrimSpace(name), strings.Join(which, ", "))
		}
		owner = hits[0].team
		out = append(out, hits[0].asset)
	}
	if owner == nil {
		return Team{}, nil, fmt.Errorf("name at least one player or pick on each side")
	}
	return *owner, out, nil
}

// plain drops case and punctuation, so "aj brown" finds "A.J. Brown".
func plain(s string) string {
	s = strings.NewReplacer(".", "", "'", "", "’", "", "~", "", "-", " ").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}

// Ordinal turns 2 into "2nd".
func Ordinal(n int) string {
	switch n {
	case 1:
		return "1st"
	case 2:
		return "2nd"
	case 3:
		return "3rd"
	}
	return fmt.Sprintf("%dth", n)
}
