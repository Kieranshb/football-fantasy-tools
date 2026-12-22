package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Kieranshb/nfl-fantasy-tools/internal/analysis"
	"github.com/Kieranshb/nfl-fantasy-tools/internal/app"
)

// RenderGaps prints how each position group compares with the league.
func RenderGaps(out io.Writer, r *app.TeamReport, verbose bool) {
	g := r.Gaps
	fmt.Fprintf(out, "%s — roster gaps, %s week %d\n", r.League, r.Season, r.Week)
	fmt.Fprintf(out, "Best healthy lineup ranks %d of %d\n", g.TeamRank, g.Teams)
	if g.Potential > 0 {
		fmt.Fprintf(out, "Scored %.0f (%d of %d); perfect lineups would have scored %.0f (%d of %d)\n",
			g.Points, g.PointsRank, g.Teams, g.Potential, g.PotentialRank, g.Teams)
	}
	fmt.Fprintln(out)

	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "POS\tSTARTERS\tMEDIAN\tNOW\tDEPTH\tDYNASTY\tAGE (LG)\tVERDICT")
	for _, p := range g.Positions {
		fmt.Fprintf(tw, "%s x%d\t%.1f\t%.1f\t%d/%d\t%d/%d\t%d/%d\t%.1f (%.1f)\t%s\n", p.Pos, p.Need, p.Starters, p.Median,
			p.NowRank, g.Teams, p.DepthRank, g.Teams, p.DynastyRank, g.Teams, p.Age, p.LeagueAge, p.Verdict)
	}
	tw.Flush()

	if len(g.Partners) > 0 {
		fmt.Fprintln(out, "\nTrade fits (strong where you're weak, weak where you're strong):")
		for _, t := range g.Partners {
			fmt.Fprintf(out, "  %s: has %s, needs %s\n", t.Team, t.Has, t.Needs)
		}
	}
	if verbose {
		for _, p := range g.Positions {
			fmt.Fprintf(out, "\n%s\n", p.Pos)
			tw = tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			for _, pl := range p.Players {
				fmt.Fprintf(tw, "  %s\t%s\tage %.0f\t%.1f ppg\t%.1f lately\t%s\t%s\n", pl.Name, pl.Team, pl.Age, pl.PPG, pl.Recent, adp(pl), pl.Injury)
			}
			tw.Flush()
		}
	}
	warnings(out, r.Warnings)
}

// RenderAdds prints free agents worth a claim and who could make room.
func RenderAdds(out io.Writer, r *app.TeamReport) {
	a := r.Adds
	fmt.Fprintf(out, "%s — free agents, %s week %d\n", r.League, r.Season, r.Week)
	fmt.Fprintf(out, "Open roster spots: %d   open IR slots: %d", a.OpenSpots, a.OpenIR)
	if a.FAABTotal > 0 {
		fmt.Fprintf(out, "   FAAB left: $%d of $%d", a.FAABLeft, a.FAABTotal)
	}
	fmt.Fprintln(out)
	if len(a.MoveToIR) > 0 {
		var names []string
		for _, p := range a.MoveToIR {
			names = append(names, fmt.Sprintf("%s (%s)", p.Name, p.Injury))
		}
		fmt.Fprintf(out, "Free up a spot: move to IR %s\n", strings.Join(names, ", "))
	}

	fmt.Fprintln(out, "\nWould improve this week's lineup:")
	if len(a.StartNow) == 0 {
		fmt.Fprintln(out, "  nobody; your own players project higher")
	}
	table(out, a.StartNow, "GAIN", func(x analysis.Add) string { return fmt.Sprintf("%+.1f", x.Gain) })
	fmt.Fprintln(out, "\nStashes (long-term appeal, 0-100):")
	if len(a.Stashes) == 0 {
		fmt.Fprintln(out, "  nobody")
	}
	table(out, a.Stashes, "SCORE", func(x analysis.Add) string { return fmt.Sprintf("%.0f", x.Stash) })

	if len(a.Drops) > 0 {
		fmt.Fprintln(out, "\nYour most replaceable players:")
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, p := range a.Drops {
			fmt.Fprintf(tw, "  %s\t%s\tage %.0f\t%.1f ppg\t%s\t%s\n", p.Name, p.Pos, p.Age, p.PPG, adp(p), p.Injury)
		}
		tw.Flush()
	}
	warnings(out, r.Warnings)
}

// RenderDraft prints your rookie picks, likely targets and the top of the board.
func RenderDraft(out io.Writer, r *app.TeamReport, limit int) {
	d := r.Draft
	fmt.Fprintf(out, "%s — %d rookie draft\n", r.League, d.Season)
	if len(d.Needs) == 0 {
		fmt.Fprintln(out, "No clear needs: take the best player")
	}
	for _, p := range d.Needs {
		fmt.Fprintf(out, "Need %s: %s\n", p.Pos, p.Verdict)
	}

	fmt.Fprintln(out, "\nYour picks (* = position of need):")
	for _, p := range d.Mine {
		fmt.Fprintf(out, "  %s", slot(p))
		if !p.Own {
			fmt.Fprintf(out, " from %s", p.From)
		}
		fmt.Fprintln(out)
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, t := range p.Targets {
			fmt.Fprintf(tw, "    %s\n", prospect(t))
		}
		tw.Flush()
	}
	if len(d.Later) > 0 {
		fmt.Fprintln(out, "\nYour later picks:")
		for i := 0; i < len(d.Later); {
			year, names := d.Later[i].Season, []string{}
			for ; i < len(d.Later) && d.Later[i].Season == year; i++ {
				s := ordinal(d.Later[i].Round)
				if !d.Later[i].Own {
					s += " (" + d.Later[i].From + ")"
				}
				names = append(names, s)
			}
			fmt.Fprintf(out, "  %d: %s\n", year, strings.Join(names, ", "))
		}
	}

	fmt.Fprintln(out, "\nRound 1:")
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, p := range d.First {
		who := p.Owner
		if !p.Own {
			who += "  via " + p.From
		}
		if p.Mine {
			who += "  ← you"
		}
		fmt.Fprintf(tw, "  %s\t%s\n", slot(p), who)
	}
	tw.Flush()

	if len(d.Board) > 0 {
		fmt.Fprintf(out, "\nTop %d prospects:\n", min(limit, len(d.Board)))
		tw = tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, t := range d.Board[:min(limit, len(d.Board))] {
			fmt.Fprintf(tw, "  %s\n", prospect(t))
		}
		tw.Flush()
	}
	fmt.Fprintln(out, "\n~ slot depends on the playoffs. Range is the best and worst rank across boards.")
	fmt.Fprintln(out, "Odds are for the first three years, based only on projected NFL draft round.")
	warnings(out, r.Warnings)
}

func slot(p analysis.Pick) string {
	s := fmt.Sprintf("%d.%02d", p.Round, p.Slot)
	if p.Approx {
		s = "~" + s
	}
	return s
}

func prospect(t analysis.Target) string {
	star := " "
	if t.Need {
		star = "*"
	}
	odds := ""
	if t.Starter > 0 {
		odds = fmt.Sprintf("starter %.0f%%, star %.0f%%", 100*t.Starter, 100*t.Star)
	}
	return fmt.Sprintf("%d%s\t%s\t%s\t%s\t%s\t%s\trange %d-%d\t%s", t.Rank, star, t.Name, t.Pos, t.School, t.NFL, odds, t.Best, t.Worst, t.Status)
}

func ordinal(n int) string {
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

func table(out io.Writer, adds []analysis.Add, label string, num func(analysis.Add) string) {
	if len(adds) == 0 {
		return
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "  %s\tPLAYER\tPOS\tTEAM\tAGE\tPROJ\tLATELY\tWHY\n", label)
	for _, x := range adds {
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%.0f\t%.1f\t%.1f\t%s\n", num(x), x.Name, x.Pos, x.Team, x.Age, x.Proj, x.Recent, strings.Join(x.Why, "; "))
	}
	tw.Flush()
}

func adp(p *analysis.Player) string {
	if p.ADP == 0 {
		return "unranked"
	}
	return fmt.Sprintf("dynasty ADP %.0f", p.ADP)
}

func warnings(out io.Writer, ws []string) {
	for _, w := range ws {
		fmt.Fprintln(out, "⚠", w)
	}
}
