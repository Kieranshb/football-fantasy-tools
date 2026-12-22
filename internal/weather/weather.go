// Package weather gets game-time conditions from Open-Meteo (free, no key)
// using a built-in table of stadium coordinates and roof types.
package weather

import (
	"context"
	"fmt"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/fetch"
)

const DefaultBaseURL = "https://api.open-meteo.com/v1/forecast"

type Roof int

const (
	Open Roof = iota
	Retractable
	Dome
)

type Stadium struct {
	Name     string
	Lat, Lon float64
	Roof     Roof
}

// Stadiums is keyed by home team (Sleeper abbreviations).
var Stadiums = map[string]Stadium{
	"ARI": {"State Farm Stadium", 33.5276, -112.2626, Retractable},
	"ATL": {"Mercedes-Benz Stadium", 33.7554, -84.4008, Retractable},
	"BAL": {"M&T Bank Stadium", 39.2780, -76.6227, Open},
	"BUF": {"Highmark Stadium", 42.7738, -78.7870, Open},
	"CAR": {"Bank of America Stadium", 35.2258, -80.8528, Open},
	"CHI": {"Soldier Field", 41.8623, -87.6167, Open},
	"CIN": {"Paycor Stadium", 39.0955, -84.5161, Open},
	"CLE": {"Huntington Bank Field", 41.5061, -81.6995, Open},
	"DAL": {"AT&T Stadium", 32.7473, -97.0945, Retractable},
	"DEN": {"Empower Field at Mile High", 39.7439, -105.0201, Open},
	"DET": {"Ford Field", 42.3400, -83.0456, Dome},
	"GB":  {"Lambeau Field", 44.5013, -88.0622, Open},
	"HOU": {"NRG Stadium", 29.6847, -95.4107, Retractable},
	"IND": {"Lucas Oil Stadium", 39.7601, -86.1639, Retractable},
	"JAX": {"EverBank Stadium", 30.3239, -81.6373, Open},
	"KC":  {"GEHA Field at Arrowhead", 39.0489, -94.4839, Open},
	"LV":  {"Allegiant Stadium", 36.0909, -115.1833, Dome},
	"LAC": {"SoFi Stadium", 33.9535, -118.3392, Dome},
	"LAR": {"SoFi Stadium", 33.9535, -118.3392, Dome},
	"MIA": {"Hard Rock Stadium", 25.9580, -80.2389, Open},
	"MIN": {"U.S. Bank Stadium", 44.9737, -93.2577, Dome},
	"NE":  {"Gillette Stadium", 42.0909, -71.2643, Open},
	"NO":  {"Caesars Superdome", 29.9511, -90.0812, Dome},
	"NYG": {"MetLife Stadium", 40.8135, -74.0745, Open},
	"NYJ": {"MetLife Stadium", 40.8135, -74.0745, Open},
	"PHI": {"Lincoln Financial Field", 39.9008, -75.1675, Open},
	"PIT": {"Acrisure Stadium", 40.4468, -80.0158, Open},
	"SF":  {"Levi's Stadium", 37.4030, -121.9700, Open},
	"SEA": {"Lumen Field", 47.5952, -122.3316, Open},
	"TB":  {"Raymond James Stadium", 27.9759, -82.5033, Open},
	"TEN": {"Nissan Stadium", 36.1665, -86.7713, Open},
	"WAS": {"Northwest Stadium", 38.9077, -76.8645, Open},
}

// Conditions are averaged over the ~3 hour game window.
type Conditions struct {
	Indoor    bool
	TempF     float64
	WindMPH   float64
	GustMPH   float64
	PrecipIn  float64 // inches per hour
	Available bool    // false when the forecast couldn't be fetched (too far out, etc.)
}

func (c Conditions) String() string {
	switch {
	case c.Indoor:
		return "indoor"
	case !c.Available:
		return "no forecast"
	}
	s := fmt.Sprintf("%.0f°F wind %.0f", c.TempF, c.WindMPH)
	if c.PrecipIn >= 0.02 {
		s += fmt.Sprintf(" precip %.2f\"/h", c.PrecipIn)
	}
	return s
}

type Client struct {
	Base string
	F    *fetch.Client
}

func New(f *fetch.Client) *Client { return &Client{Base: DefaultBaseURL, F: f} }

type forecast struct {
	Hourly struct {
		Time   []string  `json:"time"`
		Temp   []float64 `json:"temperature_2m"`
		Precip []float64 `json:"precipitation"`
		Wind   []float64 `json:"wind_speed_10m"`
		Gust   []float64 `json:"wind_gusts_10m"`
	} `json:"hourly"`
}

// ForGame returns game-window conditions for a game hosted by homeTeam.
// espnIndoor is ESPN's venue flag; either source saying "indoor" wins.
func (c *Client) ForGame(ctx context.Context, homeTeam string, kickoff time.Time, espnIndoor bool) (Conditions, error) {
	st, ok := Stadiums[homeTeam]
	if espnIndoor || (ok && st.Roof != Open) {
		return Conditions{Indoor: true, Available: true}, nil
	}
	if !ok {
		return Conditions{}, fmt.Errorf("no stadium on file for %s", homeTeam)
	}
	if kickoff.IsZero() {
		return Conditions{}, fmt.Errorf("unknown kickoff for %s", homeTeam)
	}
	k := kickoff.UTC()
	day := k.Format("2006-01-02")
	end := k.Add(4 * time.Hour).Format("2006-01-02")
	u := fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f&hourly=temperature_2m,precipitation,wind_speed_10m,wind_gusts_10m"+
		"&temperature_unit=fahrenheit&wind_speed_unit=mph&precipitation_unit=inch&timezone=UTC&start_date=%s&end_date=%s",
		c.Base, st.Lat, st.Lon, day, end)

	var fc forecast
	if err := c.F.GetJSON(ctx, u, time.Hour, &fc); err != nil {
		return Conditions{}, err
	}
	return summarize(fc, k), nil
}

func summarize(fc forecast, kickoff time.Time) Conditions {
	start := kickoff.Truncate(time.Hour)
	stop := start.Add(3 * time.Hour)
	var out Conditions
	n := 0
	h := fc.Hourly
	for i, ts := range h.Time {
		t, err := time.Parse("2006-01-02T15:04", ts)
		if err != nil || t.Before(start) || t.After(stop) {
			continue
		}
		out.TempF += at(h.Temp, i)
		out.WindMPH += at(h.Wind, i)
		out.PrecipIn += at(h.Precip, i)
		if g := at(h.Gust, i); g > out.GustMPH {
			out.GustMPH = g
		}
		n++
	}
	if n == 0 {
		return Conditions{}
	}
	out.TempF /= float64(n)
	out.WindMPH /= float64(n)
	out.PrecipIn /= float64(n)
	out.Available = true
	return out
}

func at(xs []float64, i int) float64 {
	if i < len(xs) {
		return xs[i]
	}
	return 0
}
