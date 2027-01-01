// SPDX-License-Identifier: MIT

package format

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"text/tabwriter"
)

type listItem struct {
	Name string   `json:"name"`
	Dims []uint32 `json:"dims"`
	In   struct {
		Odd string `json:"odd"`
	} `json:"in"`
}

type listResult struct {
	Target string     `json:"target"`
	Count  int        `json:"count"`
	Items  []listItem `json:"items"`
}

func (r *listResult) WriteText(w TextWriter) {
	_, _ = w.WriteString("items of " + r.Target)
	_ = w.WriteByte('\n')
	for i := range r.Items {
		_, _ = fmt.Fprintf(w, "  %s\n", r.Items[i].Name)
	}
}
func (r *listResult) TableHeaders() []string { return []string{"NAME", "DIMS"} }
func (r *listResult) TableRows(row func(cells ...string)) {
	for i := range r.Items {
		row(r.Items[i].Name, fmt.Sprint(r.Items[i].Dims))
	}
}

func makeList(n int) *listResult {
	r := &listResult{Target: "]\n}\n", Count: n, Items: []listItem{}}
	for i := range n {
		it := listItem{Name: fmt.Sprintf("Tag_%d<\u009b>\"", i), Dims: []uint32{}}
		if i%3 == 0 {
			it.Dims = []uint32{uint32(i), 2}
		}
		it.In.Odd = "é\u202e"
		r.Items = append(r.Items, it)
	}
	return r
}

// A list written in parts is the document that encoding/json makes at once.
func TestListIsTheSameDocument(t *testing.T) {
	for _, n := range []int{0, 1, 2, 5000} {
		r := makeList(n)
		var want, got bytes.Buffer
		enc := json.NewEncoder(&want)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		want = *bytes.NewBuffer(escapeJSON(want.Bytes()))
		if err := Write(&got, FormatJSON, r); err != nil || !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Fatalf("%d items: %v\n%.300s\nwant\n%.300s", n, err, got.String(), want.String())
		}
		got.Reset()
		if err := Write(&got, FormatText, r); err != nil || strings.Count(got.String(), "\n") != n+3 { // the target has two
			t.Errorf("%d items: text of %d lines, %v", n, strings.Count(got.String(), "\n"), err)
		}
		got.Reset()
		if err := Write(&got, FormatTable, r); err != nil || strings.Count(got.String(), "\n") != n+2 {
			t.Errorf("%d items: table of %d lines, %v", n, strings.Count(got.String(), "\n"), err)
		}
	}
}

type full struct{}

var errFull = errors.New("full")

func (full) Write([]byte) (int, error) { return 0, errFull }

func TestListWriteError(t *testing.T) {
	for _, f := range []OutputFormat{FormatJSON, FormatText, FormatTable} {
		for _, n := range []int{0, 1, 5000} {
			if err := Write(full{}, f, makeList(n)); !errors.Is(err, errFull) {
				t.Errorf("%s of %d items: %v", f, n, err)
			}
		}
	}
}

// What a list takes beside the list itself does not grow with it: no whole document, and no
// whole table, is made. A document made at once is beyond the bound of 1 MiB many times.
func TestListIsNotMadeInMemory(t *testing.T) {
	r := makeList(100_000)
	for _, f := range []OutputFormat{FormatJSON, FormatText, FormatTable} {
		w := &liveWriter{}
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		if err := Write(w, f, r); err != nil {
			t.Fatal(err)
		}
		if w.octets < 4<<20 && f == FormatJSON {
			t.Fatalf("%s: only %d octets", f, w.octets)
		}
		if grown := int64(w.most) - int64(before.HeapAlloc); grown > 1<<20 {
			t.Errorf("%s: %d octets more in use for %d octets of output", f, grown, w.octets)
		}
	}
	runtime.KeepAlive(r)
}

// liveWriter measures the heap in use, garbage left out, at some of the writes.
type liveWriter struct {
	octets, writes int
	most           uint64
}

func (w *liveWriter) Write(p []byte) (int, error) {
	w.octets += len(p)
	if w.writes++; w.writes%16 == 1 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		w.most = max(w.most, m.HeapAlloc)
	}
	return len(p), nil
}

type grid [][]string

func (g grid) TableHeaders() []string { return g[0] }
func (g grid) TableRows(row func(cells ...string)) {
	for _, cells := range g[1:] {
		row(cells...)
	}
}

// A table is aligned as text/tabwriter aligns it with a padding of two spaces.
func TestTableIsThatOfTabwriter(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	cells := []string{"", "-", "a", "long cell", "é漢字", "1.50", `\x1b[2J`}
	for range 200 {
		g := make(grid, 1+rnd.IntN(6))
		cols := 1 + rnd.IntN(5)
		for i := range g {
			for range cols {
				g[i] = append(g[i], cells[rnd.IntN(len(cells))])
			}
		}
		var want strings.Builder
		tw := tabwriter.NewWriter(&want, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, strings.Join(g[0], "\t"))
		rule := make([]string, cols)
		for i, h := range g[0] {
			rule[i] = strings.Repeat("-", max(len([]rune(h)), 1))
		}
		_, _ = fmt.Fprintln(tw, strings.Join(rule, "\t"))
		for _, row := range g[1:] {
			_, _ = fmt.Fprintln(tw, strings.Join(row, "\t"))
		}
		_ = tw.Flush()
		var got strings.Builder
		if err := Write(&got, FormatTable, g); err != nil || got.String() != want.String() {
			t.Fatalf("%q, %v\n%s\nwant\n%s", g, err, got.String(), want.String())
		}
	}
}
