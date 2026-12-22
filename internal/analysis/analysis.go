// Package analysis looks past this week: where a roster is thin compared with
// the rest of the league, and which unrostered players are worth picking up.
// It is pure: callers fetch the data and pass it in.
package analysis

import (
	"math"
	"sort"

	"github.com/Kieranshb/football-fantasy-tools/internal/lineup"
	"github.com/Kieranshb/football-fantasy-tools/internal/scoring"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

const recentGames = 4 // "lately" means a player's last four games

// Input is everything the analysis needs. Weeks are completed weeks of actual
// stats, oldest first. Proj is this week's league-scored projection by player.
type Input struct {
	League   sleeper.League
	Rosters  []sleeper.Roster
	Mine     sleeper.Roster
	TeamName func(rosterID int) string
	Players  map[string]sleeper.Player
	Weeks    [][]sleeper.StatLine
	Season   []sleeper.StatLine // season projections, which carry dynasty ADP
	Proj     map[string]float64
	Adds     map[string]int // league-wide Sleeper adds in the last few days
}

// Player is one player's value, now and long term.
type Player struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Pos      string  `json:"pos"`
	Team     string  `json:"team"`
	Age      float64 `json:"age,omitempty"`
	Injury   string  `json:"injury,omitempty"`
	Games    int     `json:"games"`
	PPG      float64 `json:"ppg"`        // season, league scoring
	Recent   float64 `json:"recent_ppg"` // last four games
	Rating   float64 `json:"rating"`     // blend of the two, discounted for few games
	Proj     float64 `json:"proj"`       // this week
	Opps     float64 `json:"opps"`       // carries + targets per game lately
	OppsUp   float64 `json:"opps_change"`
	Snaps    float64 `json:"snap_share"` // lately, 0-1
	ADP      float64 `json:"dynasty_adp,omitempty"`
	Adds     int     `json:"adds"`
	depth    int
	eligible []string
}

// Value converts dynasty ADP into a trade-chart-like number: pick 1 is about
// 100, pick 100 about 14. Undrafted players are 0.
func (p *Player) Value() float64 {
	if p.ADP <= 0 {
		return 0
	}
	return 100 * math.Exp(-0.02*(p.ADP-1))
}

// Out reports whether the player is unavailable this week.
func (p *Player) Out() bool {
	switch p.Injury {
	case "Out", "IR", "PUP", "Sus", "NA", "DNR", "COV", "Doubtful":
		return true
	}
	return false
}

type board struct {
	in      Input
	slots   []string
	players map[string]*Player
}

func newBoard(in Input) *board {
	b := &board{in: in, players: map[string]*Player{}}
	startable := map[string]bool{}
	for _, s := range in.League.RosterPositions {
		if lineup.IsStartingSlot(s) {
			b.slots = append(b.slots, s)
			for _, p := range lineup.Eligible[s] {
				startable[p] = true
			}
		}
	}

	sc := scoring.Settings(in.League.ScoringSettings)
	type game struct{ pts, opps, snaps float64 }
	logs := map[string][]game{}
	for _, lines := range in.Weeks {
		for _, l := range lines {
			if l.Stats["gp"] == 0 && l.Stats["off_snp"] == 0 {
				continue // on the report but didn't play
			}
			g := game{pts: sc.Points(l.Stats, in.Players[l.PlayerID].Position), opps: l.Stats["rush_att"] + l.Stats["rec_tgt"]}
			if tm := l.Stats["tm_off_snp"]; tm > 0 {
				g.snaps = l.Stats["off_snp"] / tm
			}
			logs[l.PlayerID] = append(logs[l.PlayerID], g)
		}
	}
	adp := map[string]float64{}
	key := adpKey(in.League)
	for _, l := range in.Season {
		if v := l.Stats[key]; v > 0 && v < 999 { // 999 means unranked
			adp[l.PlayerID] = v
		}
	}

	for id, pl := range in.Players {
		if !startable[pl.Position] {
			continue
		}
		p := &Player{ID: id, Name: pl.Name(), Pos: pl.Position, Team: pl.Team, Age: pl.Age, Injury: pl.InjuryStatus,
			Proj: in.Proj[id], ADP: adp[id], Adds: in.Adds[id], depth: pl.DepthChartOrder, eligible: pl.FantasyPositions}
		if len(p.eligible) == 0 {
			p.eligible = []string{pl.Position}
		}
		if gs := logs[id]; len(gs) > 0 {
			p.Games = len(gs)
			mean := func(gs []game) (m game) {
				for _, g := range gs {
					m.pts, m.opps, m.snaps = m.pts+g.pts, m.opps+g.opps, m.snaps+g.snaps
				}
				n := float64(len(gs))
				return game{m.pts / n, m.opps / n, m.snaps / n}
			}
			cut := max(0, len(gs)-recentGames)
			all, late := mean(gs), mean(gs[cut:])
			p.PPG, p.Recent, p.Opps, p.Snaps = all.pts, late.pts, late.opps, late.snaps
			if cut > 0 {
				p.OppsUp = late.opps - mean(gs[:cut]).opps
			}
			n := float64(len(gs))
			p.Rating = (all.pts + late.pts) / 2 * n / (n + 1)
		}
		b.players[id] = p
	}
	return b
}

// adpKey picks the ranking that matches the league. In superflex, quarterbacks
// are worth far more, so the 2QB list matters most.
func adpKey(l sleeper.League) string {
	qbs := 0
	for _, s := range l.RosterPositions {
		if s == "QB" || s == "SUPER_FLEX" {
			qbs++
		}
	}
	prefix := "adp_"
	if l.IsDynasty() {
		prefix = "adp_dynasty_"
	}
	switch rec := l.ScoringSettings["rec"]; {
	case qbs > 1:
		return prefix + "2qb"
	case rec >= 1:
		return prefix + "ppr"
	case rec >= 0.5:
		return prefix + "half_ppr"
	default:
		return prefix + "std"
	}
}

func (b *board) pick(ids []string) []*Player {
	var out []*Player
	for _, id := range ids {
		if p := b.players[id]; p != nil {
			out = append(out, p)
		}
	}
	return out
}

// best fills the lineup to maximise score and returns the starters and total.
func (b *board) best(ps []*Player, score func(*Player) float64) (starters map[string]bool, total float64) {
	cands := make([]lineup.Candidate, len(ps))
	for i, p := range ps {
		cands[i] = lineup.Candidate{ID: p.ID, Positions: p.eligible, Score: score(p)}
	}
	starters = map[string]bool{}
	for _, j := range lineup.Solve(b.slots, cands) {
		if j >= 0 {
			starters[ps[j].ID] = true
			total += cands[j].Score
		}
	}
	return starters, total
}

func byRating(p *Player) float64 { return p.Rating }

func thisWeek(p *Player) float64 {
	if p.Out() {
		return 0
	}
	return p.Proj
}

// active is the roster minus taxi squad and injured reserve.
func active(r sleeper.Roster) []string {
	skip := map[string]bool{}
	for _, id := range append(append([]string{}, r.Taxi...), r.Reserve...) {
		skip[id] = true
	}
	var out []string
	for _, id := range r.Players {
		if !skip[id] {
			out = append(out, id)
		}
	}
	return out
}

func sortBy(ps []*Player, key func(*Player) float64) {
	sort.SliceStable(ps, func(i, j int) bool {
		if a, b := key(ps[i]), key(ps[j]); a != b {
			return a > b
		}
		return ps[i].ID < ps[j].ID
	})
}
