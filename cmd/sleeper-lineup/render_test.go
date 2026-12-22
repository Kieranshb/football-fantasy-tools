package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kieranshb/football-fantasy-tools/internal/app"
)

func TestRender(t *testing.T) {
	k := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	a := &app.PlayerEval{ID: "a", Name: "RB Two", Pos: "RB", Opp: "NYG", Kickoff: k, Base: 13, Score: 15.2, Notes: "soft NYG vs RB (x1.55)"}
	b := &app.PlayerEval{ID: "b", Name: "RB Hurt", Pos: "RB", Opp: "NYG", Kickoff: k, Base: 14, Score: 0, Notes: "OUT"}
	l := &app.PlayerEval{ID: "c", Name: "RB Thursday", Pos: "RB", Opp: "DET", Base: 9, Score: 9.3, Locked: true}
	r := &app.Report{League: "Dynasty Bros", Season: "2026", Week: 14,
		Optimal: []app.SlotPick{{Slot: "RB", Player: a}, {Slot: "SUPER_FLEX", Player: l}},
		Bench:   []*app.PlayerEval{b}, StartIn: []*app.PlayerEval{a}, SitOut: []*app.PlayerEval{b},
		OptimalTotal: 24.5, CurrentTotal: 9.3}
	var buf bytes.Buffer
	Render(&buf, r, false)
	out := buf.String()
	t.Log("\n" + out)
	for _, want := range []string{"START RB Two", "SIT   RB Hurt", "🔒", "+15.2"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestSaveReport(t *testing.T) {
	path, err := saveReport(filepath.Join(t.TempDir(), "reports"), "gaps.txt", func(w io.Writer) { io.WriteString(w, "hello") })
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "hello" {
		t.Errorf("got %q", b)
	}
}
