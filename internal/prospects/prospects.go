// Package prospects holds the incoming rookie class: a consensus of public
// superflex rookie boards, kept as a CSV so it's easy to update by hand.
package prospects

import (
	"bytes"
	"embed"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

//go:embed *.csv
var builtin embed.FS

type Prospect struct {
	Name   string  `json:"name"`
	Pos    string  `json:"pos"`
	School string  `json:"school"`
	Class  string  `json:"class"`
	NFL    string  `json:"nfl_projection"`
	Avg    float64 `json:"avg_rank"`
	Best   int     `json:"best"`
	Worst  int     `json:"worst"`
	Boards int     `json:"boards"`
	Status string  `json:"status,omitempty"` // your notes; "returning" removes him
	Rank   int     `json:"rank"`             // 1 = top of the consensus
}

// Load reads path, or the built-in board for the draft year when path is empty.
func Load(path, year string) ([]Prospect, error) {
	var b []byte
	var err error
	if path != "" {
		b, err = os.ReadFile(path)
	} else if b, err = builtin.ReadFile(year + ".csv"); err != nil {
		return nil, fmt.Errorf("no built-in %s prospect board; pass -prospects file.csv", year)
	}
	if err != nil {
		return nil, err
	}
	return parse(bytes.NewReader(b))
}

func parse(r io.Reader) ([]Prospect, error) {
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("prospects: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("prospects: empty file")
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[strings.TrimSpace(h)] = i
	}
	for _, h := range []string{"name", "pos", "avg_rank"} {
		if _, ok := col[h]; !ok {
			return nil, fmt.Errorf("prospects: missing column %q", h)
		}
	}
	var out []Prospect
	for n, row := range rows[1:] {
		get := func(h string) string {
			if i, ok := col[h]; ok {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		num := func(h string) int { v, _ := strconv.Atoi(get(h)); return v }
		avg, err := strconv.ParseFloat(get("avg_rank"), 64)
		if err != nil {
			return nil, fmt.Errorf("prospects: line %d: bad avg_rank %q", n+2, get("avg_rank"))
		}
		if strings.EqualFold(get("status"), "returning") {
			continue
		}
		out = append(out, Prospect{Name: get("name"), Pos: get("pos"), School: get("school"), Class: get("class"),
			NFL: get("nfl_projection"), Avg: avg, Best: num("best"), Worst: num("worst"), Boards: num("boards"), Status: get("status")})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Avg < out[j].Avg })
	for i := range out {
		out[i].Rank = i + 1
	}
	return out, nil
}
