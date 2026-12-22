// Package model turns a base projection into a lineup score by applying
// small multiplicative "tilts" for Vegas, matchup, weather and injury.
//
// The base projection (Sleeper's, sourced from Rotowire) already prices in
// some of this context, so tilts are deliberately damped and clamped: they
// break ties and catch things a projection published days ago missed (a wind
// forecast, a line move, a Friday injury tag), rather than overriding it.
package model

import (
	"fmt"
	"math"
	"strings"

	"github.com/Kieranshb/football-fantasy-tools/internal/espn"
	"github.com/Kieranshb/football-fantasy-tools/internal/weather"
)

type Weights struct {
	LeagueAvgImplied float64 // typical team implied total
	Vegas            float64 // elasticity of score to implied total
	VegasCap         float64 // max |tilt|
	Matchup          float64 // elasticity of score to DvP ratio
	MatchupCap       float64
	Questionable     float64 // multiplier for Q tags
	Doubtful         float64
}

func DefaultWeights() Weights {
	return Weights{
		LeagueAvgImplied: 22.5,
		Vegas:            0.5,
		VegasCap:         0.12,
		Matchup:          0.35,
		MatchupCap:       0.12,
		Questionable:     0.85,
		Doubtful:         0.25,
	}
}

type Input struct {
	Pos          string
	Team         string
	Base         float64
	InjuryStatus string
	Game         *espn.Game // nil = bye / no game found
	Weather      weather.Conditions
	DvPRatio     float64
}

type Factor struct {
	Name string  `json:"name"`
	Mult float64 `json:"mult"`
	Note string  `json:"note"`
}

type Result struct {
	Score   float64  `json:"score"`
	Factors []Factor `json:"factors"`
}

func (r Result) Notes() string {
	var parts []string
	for _, f := range r.Factors {
		if f.Note != "" {
			parts = append(parts, f.Note)
		}
	}
	return strings.Join(parts, "; ")
}

func Evaluate(in Input, w Weights) Result {
	res := Result{Score: in.Base}
	apply := func(name string, mult float64, note string) {
		res.Score *= mult
		res.Factors = append(res.Factors, Factor{name, mult, note})
	}

	if in.Game == nil {
		apply("bye", 0, "BYE / no game")
		return res
	}

	switch inj := strings.ToLower(in.InjuryStatus); inj {
	case "out", "ir", "pup", "sus", "na", "dnr", "cov":
		apply("injury", 0, strings.ToUpper(inj))
		return res
	case "doubtful":
		apply("injury", w.Doubtful, "Doubtful")
	case "questionable":
		apply("injury", w.Questionable, "Q")
	}

	// Vegas: offensive players move with their team's implied total; a DEF
	// moves inversely with the *opponent's* implied total.
	implied, ok := in.Game.ImpliedTotal(in.Team)
	switch {
	case isIDP(in.Pos):
		// IDP volume doesn't track either implied total cleanly; skip.
	case ok && in.Pos != "K":
		ref := implied
		label := "implied"
		sign := 1.0
		if isDefense(in.Pos) {
			ref, _ = in.Game.ImpliedTotal(in.Game.Opponent(in.Team))
			label = "opp implied"
			sign = -1
		}
		tilt := clamp(sign*w.Vegas*(ref/w.LeagueAvgImplied-1), w.VegasCap)
		apply("vegas", 1+tilt, fmt.Sprintf("%s %.1f", label, ref))
	case ok && in.Pos == "K":
		// Kickers like a good offence but not a TD-fest; use half weight.
		tilt := clamp(0.5*w.Vegas*(implied/w.LeagueAvgImplied-1), w.VegasCap)
		apply("vegas", 1+tilt, fmt.Sprintf("implied %.1f", implied))
	}

	if in.DvPRatio > 0 && in.DvPRatio != 1 {
		tilt := clamp(w.Matchup*(in.DvPRatio-1), w.MatchupCap)
		opp := in.Game.Opponent(in.Team)
		rank := "neutral"
		switch {
		case in.DvPRatio >= 1.08:
			rank = "soft"
		case in.DvPRatio <= 0.92:
			rank = "tough"
		}
		apply("matchup", 1+tilt, fmt.Sprintf("%s %s vs %s (x%.2f)", rank, opp, in.Pos, in.DvPRatio))
	}

	if m, note := weatherMult(in.Pos, in.Weather); m != 1 {
		apply("weather", m, note)
	}

	res.Score = math.Max(0, res.Score)
	return res
}

// weatherMult encodes the well-established effects: sustained wind above
// ~15 mph suppresses passing and especially kicking; heavy precipitation and
// extreme cold do the same to a lesser degree; defenses and the run game
// benefit modestly.
func weatherMult(pos string, c weather.Conditions) (float64, string) {
	if c.Indoor || !c.Available {
		return 1, ""
	}
	pass := pos == "QB" || pos == "WR" || pos == "TE"
	m := 1.0
	var why []string

	if wind := c.WindMPH; wind > 12 {
		switch {
		case pos == "K":
			m -= math.Min(0.30, (wind-12)*0.02)
		case pass && wind > 15:
			m -= math.Min(0.15, (wind-15)*0.012)
		case pos == "RB" && wind > 15:
			m += 0.03
		case isDefense(pos) && wind > 15:
			m += math.Min(0.10, (wind-15)*0.01)
		}
		why = append(why, fmt.Sprintf("wind %.0f mph", wind))
	}
	if c.PrecipIn >= 0.08 {
		switch {
		case pass, pos == "K":
			m -= 0.05
		case isDefense(pos):
			m += 0.05
		}
		why = append(why, "rain/snow")
	}
	if c.TempF < 20 {
		switch {
		case pass:
			m -= 0.03
		case pos == "K":
			m -= 0.05
		}
		why = append(why, fmt.Sprintf("%.0f°F", c.TempF))
	}
	if m == 1 {
		return 1, ""
	}
	return m, strings.Join(why, ", ")
}

func isDefense(pos string) bool { return pos == "DEF" }

func isIDP(pos string) bool { return pos == "DL" || pos == "LB" || pos == "DB" }

func clamp(x, cap float64) float64 {
	return math.Max(-cap, math.Min(cap, x))
}
