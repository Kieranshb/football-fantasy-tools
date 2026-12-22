// Package espn reads the weekly NFL scoreboard from ESPN's public site API:
// kickoff times, venue (incl. indoor flag) and the betting line, from which
// we derive each team's Vegas implied point total.
package espn

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/fetch"
)

const DefaultBaseURL = "https://site.api.espn.com/apis/site/v2/sports/football/nfl"

type Client struct {
	Base string
	F    *fetch.Client
}

func New(f *fetch.Client) *Client { return &Client{Base: DefaultBaseURL, F: f} }

type Game struct {
	Home, Away string
	Kickoff    time.Time
	Venue      string
	Indoor     bool
	HasOdds    bool
	Total      float64 // over/under
	HomeSpread float64 // home team's line; negative = home favoured
}

// Opponent returns the other team in the game.
func (g Game) Opponent(team string) string {
	if team == g.Home {
		return g.Away
	}
	return g.Home
}

// ImpliedTotal is the team's Vegas implied points: (total - teamSpread) / 2.
func (g Game) ImpliedTotal(team string) (float64, bool) {
	if !g.HasOdds || g.Total == 0 {
		return 0, false
	}
	spread := g.HomeSpread
	if team != g.Home {
		spread = -spread
	}
	return (g.Total - spread) / 2, true
}

// Schedule maps a Sleeper-style team abbreviation to its game for the week.
type Schedule map[string]*Game

type scoreboard struct {
	Events []struct {
		Competitions []struct {
			Date  string `json:"date"`
			Venue struct {
				FullName string `json:"fullName"`
				Indoor   bool   `json:"indoor"`
			} `json:"venue"`
			Competitors []struct {
				HomeAway string `json:"homeAway"`
				Team     struct {
					Abbreviation string `json:"abbreviation"`
				} `json:"team"`
			} `json:"competitors"`
			Odds []struct {
				Details   string  `json:"details"`
				OverUnder float64 `json:"overUnder"`
				Spread    float64 `json:"spread"`
			} `json:"odds"`
		} `json:"competitions"`
	} `json:"events"`
}

func (c *Client) Week(ctx context.Context, season string, week int) (Schedule, error) {
	u := fmt.Sprintf("%s/scoreboard?seasontype=2&week=%d&dates=%s", c.Base, week, season)
	var sb scoreboard
	if err := c.F.GetJSON(ctx, u, 30*time.Minute, &sb); err != nil {
		return nil, err
	}
	sched := Schedule{}
	for _, ev := range sb.Events {
		if len(ev.Competitions) == 0 {
			continue
		}
		comp := ev.Competitions[0]
		g := &Game{Venue: comp.Venue.FullName, Indoor: comp.Venue.Indoor}
		g.Kickoff, _ = parseESPNTime(comp.Date)
		for _, t := range comp.Competitors {
			abbr := Normalize(t.Team.Abbreviation)
			if t.HomeAway == "home" {
				g.Home = abbr
			} else {
				g.Away = abbr
			}
		}
		if g.Home == "" || g.Away == "" {
			continue
		}
		if len(comp.Odds) > 0 {
			o := comp.Odds[0]
			if spread, ok := homeSpreadFromDetails(o.Details, g.Home, g.Away); ok {
				g.HomeSpread = spread
			} else {
				g.HomeSpread = o.Spread
			}
			g.Total = o.OverUnder
			g.HasOdds = o.OverUnder > 0
		}
		sched[g.Home] = g
		sched[g.Away] = g
	}
	return sched, nil
}

// homeSpreadFromDetails parses lines like "KC -3.5" or "EVEN" into the home
// team's spread. The details string names the favourite explicitly, which is
// less ambiguous than ESPN's bare numeric spread field.
func homeSpreadFromDetails(details, home, away string) (float64, bool) {
	d := strings.TrimSpace(details)
	if strings.EqualFold(d, "EVEN") || strings.EqualFold(d, "PK") {
		return 0, true
	}
	parts := strings.Fields(d)
	if len(parts) != 2 {
		return 0, false
	}
	n, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		return 0, false
	}
	switch Normalize(parts[0]) {
	case home:
		return n, true
	case away:
		return -n, true
	}
	return 0, false
}

func parseESPNTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04Z", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad time %q", s)
}

// Normalize maps ESPN abbreviations onto Sleeper's.
func Normalize(abbr string) string {
	switch abbr {
	case "WSH":
		return "WAS"
	case "JAC":
		return "JAX"
	case "LA":
		return "LAR"
	}
	return abbr
}
