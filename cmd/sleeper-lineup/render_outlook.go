package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Kieranshb/football-fantasy-tools/internal/app"
)

// RenderOutlook prints the three-year forecasts.
func RenderOutlook(out io.Writer, r *app.OutlookReport) {
	fmt.Fprintf(out, "%s — player outlook after %s\n", r.League, r.Season)
	section := func(title string, rows []app.OutlookRow, owner bool) {
		if len(rows) == 0 {
			return
		}
		fmt.Fprintf(out, "\n%s\n", title)
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprint(tw, "  PLAYER\tPOS\tAGE\tNEXT YR\tYEARS/3\tSTAR\tMODEL\tMARKET")
		if owner {
			fmt.Fprint(tw, "\tOWNER")
		}
		fmt.Fprintln(tw)
		for _, p := range rows {
			market := "-"
			if p.Market > 0 {
				market = fmt.Sprintf("%s%d", p.Pos, p.Market)
			}
			fmt.Fprintf(tw, "  %s\t%s\t%.0f\t%.0f%%\t%.1f\t%.0f%%\t%s%d\t%s", p.Name, p.Pos, p.Age, 100*p.Next, p.Years, 100*p.Star, p.Pos, p.Rank, market)
			if owner {
				fmt.Fprintf(tw, "\t%s", p.Owner)
			}
			fmt.Fprintln(tw)
		}
		tw.Flush()
	}
	section("Your players:", r.Mine, false)
	section("Best free agents:", r.FreeAgents, false)
	section("Win-now trade targets (model ranks them 8+ spots above the market):", r.Buy, true)
	section("Yours the market likes more than the model (sell if you want points next year):", r.Sell, false)
	if len(r.NoRead) > 0 {
		fmt.Fprintf(out, "\nNo read (haven't played this season): %s\n", strings.Join(r.NoRead, ", "))
	}
	fmt.Fprintln(out, "\nNEXT YR: chance of a starter season next year. YEARS/3: expected starter seasons in the next three.")
	fmt.Fprintln(out, "STAR: chance of at least one top-tier season in three years.")
	fmt.Fprintln(out, "Forecasts blend stats with expert values. MODEL ranks by stats alone, so you can see where they disagree.")
	warnings(out, r.Warnings)
}
