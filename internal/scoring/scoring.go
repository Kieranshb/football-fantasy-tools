// Package scoring turns a Sleeper stat line into fantasy points under a
// specific league's scoring_settings, so TE premium, 6pt passing TDs,
// bonus thresholds etc. are all respected instead of using generic PPR.
package scoring

import "strings"

type Settings map[string]float64

var ptsAllowBrackets = []struct {
	key    string
	lo, hi float64
}{
	{"pts_allow_0", 0, 0.5},
	{"pts_allow_1_6", 0.5, 6.5},
	{"pts_allow_7_13", 6.5, 13.5},
	{"pts_allow_14_20", 13.5, 20.5},
	{"pts_allow_21_27", 20.5, 27.5},
	{"pts_allow_28_34", 27.5, 34.5},
	{"pts_allow_35p", 34.5, 1e9},
}

var ydsAllowBrackets = []struct {
	key    string
	lo, hi float64
}{
	{"yds_allow_0_100", 0, 100},
	{"yds_allow_100_199", 100, 200},
	{"yds_allow_200_299", 200, 300},
	{"yds_allow_300_349", 300, 350},
	{"yds_allow_350_399", 350, 400},
	{"yds_allow_400_449", 400, 450},
	{"yds_allow_450_499", 450, 500},
	{"yds_allow_500_549", 500, 550},
	{"yds_allow_550p", 550, 1e9},
}

// Points scores a stat line for a player at position pos.
func (s Settings) Points(stats map[string]float64, pos string) float64 {
	if len(stats) == 0 {
		return 0
	}
	total := 0.0
	for k, v := range stats {
		if strings.HasPrefix(k, "pts_") && !strings.HasPrefix(k, "pts_allow") {
			continue // pre-computed totals like pts_ppr
		}
		if w, ok := s[k]; ok {
			total += v * w
		}
	}

	// Position-specific reception bonuses (TE premium etc.) are usually not
	// present as their own stat key in projections.
	if rec := stats["rec"]; rec > 0 {
		key := "bonus_rec_" + strings.ToLower(pos)
		if _, already := stats[key]; !already {
			total += rec * s[key]
		}
	}

	if pos == "DEF" {
		total += bracket(stats, "pts_allow", ptsAllowBrackets, s)
		total += bracket(stats, "yds_allow", ydsAllowBrackets, s)
	}

	if total == 0 {
		return s.fallback(stats)
	}
	return total
}

// bracket applies tiered DEF scoring when the line has a raw total
// (e.g. pts_allow = 17.3) rather than the bracket flag keys.
func bracket(stats map[string]float64, raw string, brackets []struct {
	key    string
	lo, hi float64
}, s Settings) float64 {
	v, ok := stats[raw]
	if !ok {
		return 0
	}
	for _, b := range brackets {
		if _, flagged := stats[b.key]; flagged {
			return 0 // already scored via the flag key in the main loop
		}
	}
	for _, b := range brackets {
		if v >= b.lo && v < b.hi {
			return s[b.key]
		}
	}
	return 0
}

// fallback uses the provider's pre-computed totals when nothing matched
// (e.g. an exotic scoring setup or a sparse projection).
func (s Settings) fallback(stats map[string]float64) float64 {
	switch rec := s["rec"]; {
	case rec >= 1:
		return stats["pts_ppr"]
	case rec >= 0.5:
		return stats["pts_half_ppr"]
	default:
		return stats["pts_std"]
	}
}
