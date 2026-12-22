// Command sleeper-lineup helps run a Sleeper fantasy football team.
//
//	sleeper-lineup -user yourname         best lineup this week
//	sleeper-lineup gaps -user yourname    where the roster is thin
//	sleeper-lineup adds -user yourname    free agents worth picking up
//	sleeper-lineup draft -user yourname   your rookie picks and who fits them
//	sleeper-lineup outlook -user yourname who will still be good in three years
//	sleeper-lineup trade -user yourname   fair trades that would help you
//	sleeper-lineup -user yourname -league 1180000000000000000 -week 14 -v
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/app"
	"github.com/Kieranshb/football-fantasy-tools/internal/espn"
	"github.com/Kieranshb/football-fantasy-tools/internal/fetch"
	"github.com/Kieranshb/football-fantasy-tools/internal/model"
	"github.com/Kieranshb/football-fantasy-tools/internal/sleeper"
	"github.com/Kieranshb/football-fantasy-tools/internal/weather"
)

const usage = "usage: sleeper-lineup [lineup|gaps|adds|draft|outlook|trade] -user <sleeper username> [-league id] [-week n]"

func main() {
	cmd, args := "lineup", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "lineup", "gaps", "adds", "draft", "outlook", "trade":
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	w := model.DefaultWeights()
	var (
		user     = flag.String("user", os.Getenv("SLEEPER_USER"), "Sleeper username (or $SLEEPER_USER)")
		league   = flag.String("league", os.Getenv("SLEEPER_LEAGUE"), "league ID (optional if you're in one dynasty league)")
		season   = flag.String("season", "", "season, e.g. 2026 (default: current)")
		week     = flag.Int("week", 0, "NFL week (default: current)")
		limit    = flag.Int("n", 10, "adds, draft, outlook, trade: how many players to list")
		rookies  = flag.String("prospects", "", "draft: CSV of prospects (default: built-in board)")
		modelDir = flag.String("model", "", "outlook: folder from training/train.py (default: models/<league id>, else built in)")
		order    = flag.String("draft-order", "record", "draft: how non-playoff teams are ordered, record or maxpf")
		give     = flag.String("give", "", "trade: what you'd give, e.g. \"Baker Mayfield, 2027 2nd\"")
		get      = flag.String("get", "", "trade: what you'd get")
		save     = flag.Bool("save", false, "also save the report in ./reports")
		dvpWeeks = flag.Int("dvp-weeks", 6, "trailing weeks used for defense-vs-position")
		asJSON   = flag.Bool("json", false, "print the full report as JSON")
		verbose  = flag.Bool("v", false, "show every factor per player and the full bench")
		noCache  = flag.Bool("refresh", false, "ignore cached responses")
		cacheDir = flag.String("cache", defaultCacheDir(), "cache directory (empty to disable)")
	)
	flag.Float64Var(&w.Vegas, "w-vegas", w.Vegas, "Vegas implied-total elasticity")
	flag.Float64Var(&w.Matchup, "w-matchup", w.Matchup, "defense-vs-position elasticity")
	flag.Float64Var(&w.Questionable, "w-q", w.Questionable, "multiplier for Questionable players")
	_ = flag.CommandLine.Parse(args) // exits on error

	if *user == "" {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}

	if *order != "record" && *order != "maxpf" {
		fmt.Fprintln(os.Stderr, "-draft-order must be record or maxpf")
		os.Exit(2)
	}

	f := fetch.New(*cacheDir)
	f.NoCache = *noCache
	deps := app.Deps{Sleeper: sleeper.New(f), ESPN: espn.New(f), Weather: weather.New(f)}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	opt := app.Options{
		Username: *user, LeagueID: *league, Season: *season, Week: *week,
		DvPWeeks: *dvpWeeks, Weights: w, Prospects: *rookies, Model: *modelDir, DraftOrder: *order,
	}
	var (
		rep  any
		show func(io.Writer)
		err  error
	)
	switch cmd {
	case "lineup":
		var r *app.Report
		r, err = app.Run(ctx, opt, deps)
		rep, show = r, func(out io.Writer) { Render(out, r, *verbose) }
	case "outlook":
		var r *app.OutlookReport
		r, err = app.Outlook(ctx, opt, deps, *limit)
		rep, show = r, func(out io.Writer) { RenderOutlook(out, r) }
	case "trade":
		var r *app.TradeReport
		r, err = app.Trade(ctx, opt, deps, *give, *get, *limit)
		rep, show = r, func(out io.Writer) { RenderTrade(out, r) }
	default:
		var r *app.TeamReport
		r, err = app.Analyze(ctx, opt, deps, *limit)
		rep, show = r, func(out io.Writer) { RenderGaps(out, r, *verbose) }
		switch cmd {
		case "adds":
			show = func(out io.Writer) { RenderAdds(out, r) }
		case "draft":
			show = func(out io.Writer) { RenderDraft(out, r, *limit) }
		}
	}
	var pick app.ErrPickLeague
	if errors.As(err, &pick) {
		fmt.Fprint(os.Stderr, pick.Error())
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	ext := ".txt"
	if *asJSON {
		ext = ".json"
		show = func(out io.Writer) {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
		}
	}
	show(os.Stdout)
	if *save {
		path, err := saveReport("reports", cmd+"-"+time.Now().Format("2006-01-02")+ext, show)
		if err != nil {
			fmt.Fprintln(os.Stderr, "couldn't save the report:", err)
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "Saved", path)
	}
}

// saveReport writes a report to dir, replacing an earlier one from the same day.
func saveReport(dir, name string, show func(io.Writer)) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	show(&buf)
	path := filepath.Join(dir, name)
	return path, os.WriteFile(path, buf.Bytes(), 0o644)
}

func defaultCacheDir() string {
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "sleeper-lineup")
	}
	return ""
}

// Render prints the human-readable report.
func Render(out io.Writer, r *app.Report, verbose bool) {
	fmt.Fprintf(out, "%s — %s week %d\n\n", r.League, r.Season, r.Week)

	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SLOT\tPLAYER\tPOS\tGAME\tPROJ\tSCORE\tWHY")
	for _, sp := range r.Optimal {
		p := sp.Player
		if p == nil {
			fmt.Fprintf(tw, "%s\t(empty)\t\t\t\t\t\n", sp.Slot)
			continue
		}
		name := p.Name
		if p.Locked {
			name += " 🔒"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%.1f\t%.1f\t%s\n", sp.Slot, name, p.Pos, game(p), p.Base, p.Score, why(p))
	}
	tw.Flush()
	fmt.Fprintf(out, "\nOptimal %.1f  vs  current %.1f  (%+.1f)\n", r.OptimalTotal, r.CurrentTotal, r.OptimalTotal-r.CurrentTotal)

	if len(r.StartIn) == 0 {
		fmt.Fprintln(out, "Your current lineup is already optimal (slot order may differ).")
	} else {
		fmt.Fprintln(out, "\nChanges:")
		for _, p := range r.StartIn {
			fmt.Fprintf(out, "  ▲ START %-24s %5.1f\n", p.Name, p.Score)
		}
		for _, p := range r.SitOut {
			fmt.Fprintf(out, "  ▼ SIT   %-24s %5.1f  %s\n", p.Name, p.Score, why(p))
		}
	}

	bench := r.Bench
	if !verbose && len(bench) > 6 {
		bench = bench[:6]
	}
	if len(bench) > 0 {
		fmt.Fprintln(out, "\nBench (best first):")
		tw = tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, p := range bench {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%.1f\t%s\n", p.Name, p.Pos, game(p), p.Score, why(p))
		}
		tw.Flush()
	}

	if verbose {
		fmt.Fprintln(out, "\nFactor detail (starters):")
		for _, sp := range r.Optimal {
			if p := sp.Player; p != nil {
				var fs []string
				for _, f := range p.Factors {
					fs = append(fs, fmt.Sprintf("%s x%.2f", f.Name, f.Mult))
				}
				fmt.Fprintf(out, "  %-24s base %.1f → %.1f  [%s]  wx: %s\n", p.Name, p.Base, p.Score, strings.Join(fs, ", "), p.Weather)
			}
		}
	}

	for _, w := range r.Warnings {
		fmt.Fprintln(out, "⚠", w)
	}
}

func game(p *app.PlayerEval) string {
	if p.Opp == "" {
		return "BYE"
	}
	s := "vs " + p.Opp
	if !p.Kickoff.IsZero() {
		s += " " + p.Kickoff.Local().Format("Mon 3:04pm")
	}
	return s
}

func why(p *app.PlayerEval) string { return p.Notes }
