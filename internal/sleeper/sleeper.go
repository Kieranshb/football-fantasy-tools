// Package sleeper wraps the public Sleeper API (no auth required).
//
// Documented endpoints live under /v1. Projections and weekly stats come from
// the undocumented /projections and /stats endpoints that the Sleeper app
// itself uses; both return one record per player with team, opponent and a
// map of stat keys that line up with league scoring_settings keys.
package sleeper

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/fetch"
)

const DefaultBaseURL = "https://api.sleeper.app"

type Client struct {
	Base string
	F    *fetch.Client
}

type State struct {
	Week        int    `json:"week"`
	DisplayWeek int    `json:"display_week"`
	Season      string `json:"season"`
	SeasonType  string `json:"season_type"`
}

type User struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

type LeagueSettings struct {
	Type      int `json:"type"` // 0 redraft, 1 keeper, 2 dynasty
	TaxiSlots int `json:"taxi_slots"`

	DraftRounds          int `json:"draft_rounds"`
	TradeDeadline        int `json:"trade_deadline"` // week; 99 = none
	ReserveSlots         int `json:"reserve_slots"`
	ReserveAllowOut      int `json:"reserve_allow_out"`
	ReserveAllowDoubtful int `json:"reserve_allow_doubtful"`
	ReserveAllowSus      int `json:"reserve_allow_sus"`
	WaiverBudget         int `json:"waiver_budget"`
}

type League struct {
	LeagueID        string             `json:"league_id"`
	Name            string             `json:"name"`
	Season          string             `json:"season"`
	Status          string             `json:"status"`
	TotalRosters    int                `json:"total_rosters"`
	RosterPositions []string           `json:"roster_positions"`
	ScoringSettings map[string]float64 `json:"scoring_settings"`
	Settings        LeagueSettings     `json:"settings"`
	Previous        string             `json:"previous_league_id"` // last season's ID
}

func (l League) SeasonYear() int { y, _ := strconv.Atoi(l.Season); return y }

func (l League) IsDynasty() bool { return l.Settings.Type == 2 }

type Roster struct {
	RosterID int      `json:"roster_id"`
	OwnerID  string   `json:"owner_id"`
	CoOwners []string `json:"co_owners"`
	Players  []string `json:"players"`
	Starters []string `json:"starters"`
	Reserve  []string `json:"reserve"`
	Taxi     []string `json:"taxi"`
	Settings struct {
		Wins             int     `json:"wins"`
		Ties             int     `json:"ties"`
		WaiverBudgetUsed int     `json:"waiver_budget_used"`
		Points           float64 `json:"fpts"`
		PotentialPoints  float64 `json:"ppts"` // had the best lineup started every week
	} `json:"settings"`
}

func (r Roster) OwnedBy(userID string) bool {
	if r.OwnerID == userID {
		return true
	}
	for _, c := range r.CoOwners {
		if c == userID {
			return true
		}
	}
	return false
}

type Player struct {
	PlayerID         string   `json:"player_id"`
	FirstName        string   `json:"first_name"`
	LastName         string   `json:"last_name"`
	FullName         string   `json:"full_name"`
	Position         string   `json:"position"`
	FantasyPositions []string `json:"fantasy_positions"`
	Team             string   `json:"team"`
	InjuryStatus     string   `json:"injury_status"`
	Status           string   `json:"status"`
	Age              float64  `json:"age"`
	DepthChartOrder  int      `json:"depth_chart_order"`
}

func (p Player) Name() string {
	if p.FullName != "" {
		return p.FullName
	}
	if p.FirstName != "" || p.LastName != "" {
		return strings.TrimSpace(p.FirstName + " " + p.LastName)
	}
	return p.PlayerID
}

// StatLine is one record from /projections or /stats.
type StatLine struct {
	PlayerID string             `json:"player_id"`
	Team     string             `json:"team"`
	Opponent string             `json:"opponent"`
	GameID   string             `json:"game_id"`
	Week     int                `json:"week"`
	Company  string             `json:"company"`
	Stats    map[string]float64 `json:"stats"`
	Player   *struct {
		Position         string   `json:"position"`
		FantasyPositions []string `json:"fantasy_positions"`
	} `json:"player"`
}

// Position returns the position embedded in the record, if any.
func (s StatLine) Position() string {
	if s.Player != nil {
		return s.Player.Position
	}
	return ""
}

// FantasyPositions are the positions we project and pull stats for.
var FantasyPositions = []string{"QB", "RB", "WR", "TE", "K", "DEF", "DL", "LB", "DB"}

func New(f *fetch.Client) *Client { return &Client{Base: DefaultBaseURL, F: f} }

func (c *Client) State(ctx context.Context) (State, error) {
	var s State
	err := c.F.GetJSON(ctx, c.Base+"/v1/state/nfl", 30*time.Minute, &s)
	return s, err
}

func (c *Client) User(ctx context.Context, username string) (User, error) {
	var u User
	err := c.F.GetJSON(ctx, c.Base+"/v1/user/"+url.PathEscape(username), 24*time.Hour, &u)
	if err == nil && u.UserID == "" {
		err = fmt.Errorf("sleeper user %q not found", username)
	}
	return u, err
}

func (c *Client) Leagues(ctx context.Context, userID, season string) ([]League, error) {
	var ls []League
	err := c.F.GetJSON(ctx, fmt.Sprintf("%s/v1/user/%s/leagues/nfl/%s", c.Base, userID, season), time.Hour, &ls)
	return ls, err
}

func (c *Client) League(ctx context.Context, leagueID string) (League, error) {
	var l League
	err := c.F.GetJSON(ctx, c.Base+"/v1/league/"+leagueID, time.Hour, &l)
	return l, err
}

// Week is one team's roster as it stood in a past week.
type Week struct {
	RosterID int      `json:"roster_id"`
	Players  []string `json:"players"`
}

func (c *Client) Matchups(ctx context.Context, leagueID string, week int) ([]Week, error) {
	var ws []Week
	err := c.F.GetJSON(ctx, fmt.Sprintf("%s/v1/league/%s/matchups/%d", c.Base, leagueID, week), 0, &ws)
	return ws, err
}

// Rosters are never cached: starters change right up to kickoff.
func (c *Client) Rosters(ctx context.Context, leagueID string) ([]Roster, error) {
	var rs []Roster
	err := c.F.GetJSON(ctx, c.Base+"/v1/league/"+leagueID+"/rosters", 0, &rs)
	return rs, err
}

// Players returns the full NFL player DB (~5MB). Sleeper asks callers to
// fetch it at most once a day; injury statuses come from here too.
func (c *Client) Players(ctx context.Context) (map[string]Player, error) {
	var ps map[string]Player
	err := c.F.GetJSON(ctx, c.Base+"/v1/players/nfl", 12*time.Hour, &ps)
	return ps, err
}

func (c *Client) Projections(ctx context.Context, season string, week int) ([]StatLine, error) {
	var out []StatLine
	err := c.F.GetJSON(ctx, c.weeklyURL("projections", season, week), time.Hour, &out)
	return out, err
}

// SeasonProjections carry each player's average draft position, including the
// dynasty rankings (adp_dynasty_*).
func (c *Client) SeasonProjections(ctx context.Context, season string) ([]StatLine, error) {
	var out []StatLine
	err := c.F.GetJSON(ctx, fmt.Sprintf("%s/projections/nfl/%s?%s", c.Base, season, statsQuery()), 12*time.Hour, &out)
	return out, err
}

// Trending returns how many leagues added each player over the last few days.
func (c *Client) Trending(ctx context.Context, hours, limit int) (map[string]int, error) {
	var rows []struct {
		PlayerID string `json:"player_id"`
		Count    int    `json:"count"`
	}
	err := c.F.GetJSON(ctx, fmt.Sprintf("%s/v1/players/nfl/trending/add?lookback_hours=%d&limit=%d", c.Base, hours, limit), time.Hour, &rows)
	out := map[string]int{}
	for _, r := range rows {
		out[r.PlayerID] = r.Count
	}
	return out, err
}

// TradedPick records who now owns RosterID's pick. Picks that never moved
// aren't listed.
type TradedPick struct {
	Season   string `json:"season"`
	Round    int    `json:"round"`
	RosterID int    `json:"roster_id"`
	OwnerID  int    `json:"owner_id"`
}

func (p TradedPick) SeasonYear() int { y, _ := strconv.Atoi(p.Season); return y }

func (c *Client) TradedPicks(ctx context.Context, leagueID string) ([]TradedPick, error) {
	var ps []TradedPick
	err := c.F.GetJSON(ctx, c.Base+"/v1/league/"+leagueID+"/traded_picks", time.Hour, &ps)
	return ps, err
}

// BracketGame is one playoff game; unknown teams and results are 0.
type BracketGame struct {
	T1     int `json:"t1"`
	T2     int `json:"t2"`
	Winner int `json:"w"`
	Loser  int `json:"l"`
	Place  int `json:"p"` // 1 = the final, 3 = third-place game
}

func (c *Client) WinnersBracket(ctx context.Context, leagueID string) ([]BracketGame, error) {
	var gs []BracketGame
	err := c.F.GetJSON(ctx, c.Base+"/v1/league/"+leagueID+"/winners_bracket", time.Hour, &gs)
	return gs, err
}

// LeagueUser is a manager; TeamName falls back to their display name.
type LeagueUser struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	Metadata    struct {
		TeamName string `json:"team_name"`
	} `json:"metadata"`
}

func (c *Client) LeagueUsers(ctx context.Context, leagueID string) ([]LeagueUser, error) {
	var us []LeagueUser
	err := c.F.GetJSON(ctx, c.Base+"/v1/league/"+leagueID+"/users", 12*time.Hour, &us)
	return us, err
}

// Stats for a completed week never change, so they cache forever.
func (c *Client) Stats(ctx context.Context, season string, week int, completed bool) ([]StatLine, error) {
	ttl := time.Hour
	if completed {
		ttl = fetch.Forever
	}
	var out []StatLine
	err := c.F.GetJSON(ctx, c.weeklyURL("stats", season, week), ttl, &out)
	return out, err
}

func (c *Client) weeklyURL(kind, season string, week int) string {
	return fmt.Sprintf("%s/%s/nfl/%s/%d?%s", c.Base, kind, season, week, statsQuery())
}

func statsQuery() string {
	var q strings.Builder
	q.WriteString("season_type=regular")
	for _, p := range FantasyPositions {
		q.WriteString("&position[]=" + p)
	}
	return q.String()
}
