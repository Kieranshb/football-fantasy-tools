package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/Kieranshb/football-fantasy-tools/internal/app"
	"github.com/Kieranshb/football-fantasy-tools/internal/trade"
)

// RenderTrade prints one judged trade or a list of ideas.
func RenderTrade(out io.Writer, r *app.TradeReport) {
	fmt.Fprintf(out, "%s — trades after %s\n", r.League, r.Season)
	switch {
	case r.Judged != nil:
		oneTrade(out, *r.Judged)
		fmt.Fprintf(out, "  Verdict: %s\n", r.Judged.Verdict)
	case len(r.Ideas) == 0:
		fmt.Fprintln(out, "\nNo fair trade would clearly help your lineup right now.")
	default:
		for _, t := range r.Ideas {
			oneTrade(out, t)
		}
	}
	fmt.Fprintln(out, "\nVALUE is the market price above a free agent. LINEUP is the change in starter seasons")
	fmt.Fprintln(out, "your best lineup should produce over three years; picks count as the player they should become.")
	fmt.Fprintln(out, r.Credit)
	warnings(out, r.Warnings)
}

func oneTrade(out io.Writer, t trade.Trade) {
	fmt.Fprintf(out, "\nWith %s\n", t.With)
	fmt.Fprintf(out, "  Give: %s\n  Get:  %s\n", pieces(t.Give), pieces(t.Get))
	fmt.Fprintf(out, "  VALUE %.0f for %.0f   LINEUP you %+.1f, them %+.1f\n", t.GiveValue, t.GetValue, t.MyGain, t.TheirGain)
	if t.Caution != "" {
		fmt.Fprintf(out, "  Caution: %s\n", t.Caution)
	}
	for _, a := range append(append([]trade.Asset{}, t.Give...), t.Get...) {
		if a.NoRead && !a.Pick {
			fmt.Fprintf(out, "  Note: no forecast for %s, who hasn't played this season, so LINEUP counts him as 0\n", a.Name)
		}
	}
}

func pieces(as []trade.Asset) string {
	var out []string
	for _, a := range as {
		if a.Pick {
			out = append(out, a.Name)
		} else if a.Team == "" {
			out = append(out, fmt.Sprintf("%s (%s, no team)", a.Name, a.Pos))
		} else {
			out = append(out, fmt.Sprintf("%s (%s, %s)", a.Name, a.Pos, a.Team))
		}
	}
	return strings.Join(out, " + ")
}
