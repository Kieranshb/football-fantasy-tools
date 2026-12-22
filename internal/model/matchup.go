package model

import (
	"github.com/Kieranshb/football-fantasy-tools/internal/scoring"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
)

// DvP is "defense vs position": how many league-scored fantasy points each
// NFL defense has allowed per game to each position, relative to the league
// average. A ratio of 1.15 means the defense gives up 15% more than average.
type DvP struct {
	ratio map[string]map[string]float64 // opp -> pos -> ratio
	games map[string]int
}

// shrinkGames pulls small samples toward league average so one blowup game
// in week 2 doesn't define a defense.
const shrinkGames = 3.0

// BuildDvP aggregates past weeks of actual stats. posOf resolves a player's
// position when the stat record doesn't embed it.
func BuildDvP(weeks [][]sleeper.StatLine, sc scoring.Settings, posOf func(id string) string) *DvP {
	allowed := map[string]map[string]float64{} // opp -> pos -> pts
	gamesSeen := map[string]map[int]bool{}

	for wi, lines := range weeks {
		for _, l := range lines {
			if l.Opponent == "" {
				continue
			}
			pos := l.Position()
			if pos == "" {
				pos = posOf(l.PlayerID)
			}
			if pos == "" {
				continue
			}
			pts := sc.Points(l.Stats, pos)
			if allowed[l.Opponent] == nil {
				allowed[l.Opponent] = map[string]float64{}
				gamesSeen[l.Opponent] = map[int]bool{}
			}
			allowed[l.Opponent][pos] += pts
			gamesSeen[l.Opponent][wi] = true
		}
	}

	// League average per game, by position.
	avg := map[string]float64{}
	teamsWithPos := map[string]int{}
	for opp, byPos := range allowed {
		g := float64(len(gamesSeen[opp]))
		for pos, pts := range byPos {
			avg[pos] += pts / g
			teamsWithPos[pos]++
		}
	}
	for pos := range avg {
		avg[pos] /= float64(teamsWithPos[pos])
	}

	d := &DvP{ratio: map[string]map[string]float64{}, games: map[string]int{}}
	for opp, byPos := range allowed {
		g := float64(len(gamesSeen[opp]))
		d.games[opp] = len(gamesSeen[opp])
		d.ratio[opp] = map[string]float64{}
		for pos, pts := range byPos {
			if avg[pos] <= 0 {
				continue
			}
			shrunk := (pts + avg[pos]*shrinkGames) / (g + shrinkGames)
			d.ratio[opp][pos] = shrunk / avg[pos]
		}
	}
	return d
}

// Ratio returns the opponent's allowed-points ratio for pos (1.0 if unknown).
func (d *DvP) Ratio(opp, pos string) float64 {
	if d == nil {
		return 1
	}
	if r, ok := d.ratio[opp][pos]; ok {
		return r
	}
	return 1
}
