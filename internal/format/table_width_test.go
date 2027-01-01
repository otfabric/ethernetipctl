// SPDX-License-Identifier: MIT

package format

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

// A column is at most maxColumnWidth wide: one long cell does not pad every row to its length. It
// is written whole, and a table without one is as before.
func TestTableWidthIsBounded(t *testing.T) {
	long := strings.Repeat("n", 100_000)
	g := grid{{"NAME", "TYPE"}, {long, "DINT"}}
	for range 10_000 {
		g = append(g, []string{"a", "DINT"})
	}
	var b bytes.Buffer
	if err := Write(&b, FormatTable, g); err != nil {
		t.Fatal(err)
	}
	if b.Len() > 5_000_000 || !strings.Contains(b.String(), "\n"+long+"  DINT\n") {
		t.Errorf("%d octets, or the long cell is not whole", b.Len())
	}

	b.Reset()
	s := NewStreamWriter(&b, FormatTable)
	for _, r := range g[1:] {
		if err := s.Write(grid{g[0], r}); err != nil {
			t.Fatal(err)
		}
	}
	if b.Len() > 5_000_000 || !strings.Contains(b.String(), "\n"+long+"  DINT\n") {
		t.Errorf("stream: %d octets, or the long cell is not whole", b.Len())
	}

	// A cell of the width is still in line, in characters and not in octets.
	edge := strings.Repeat("é", maxColumnWidth)
	b.Reset()
	if err := Write(&b, FormatTable, grid{{"NAME", "TYPE"}, {edge, "DINT"}, {"a", "INT"}}); err != nil {
		t.Fatal(err)
	}
	if want := edge + "  DINT\na" + strings.Repeat(" ", maxColumnWidth+1) + "INT\n"; !strings.HasSuffix(b.String(), want) {
		t.Errorf("%q", b.String())
	}
}

// endsAt is a table in the middle of whose widths the command is interrupted.
type endsAt struct {
	rows, seen int
	cancel     func()
}

func (e *endsAt) TableHeaders() []string { return []string{"N"} }
func (e *endsAt) TableRows(row func(cells ...string)) {
	for range e.rows {
		if e.seen++; e.seen == 10 {
			e.cancel()
		}
		row("1")
	}
}

// An interrupt ends a table also while its widths are looked for, before its first octet.
func TestTableEndsInItsWidths(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var b bytes.Buffer
	w := NewOutput(&b)
	tm := &endsAt{rows: 1000, cancel: cancel}
	if err := Write(UntilDone(ctx, w), FormatTable, tm); !errors.Is(err, ErrInterrupted) || b.Len() > 0 || tm.seen > 1000 {
		t.Errorf("%v, %d octets, %d rows", err, b.Len(), tm.seen)
	}
	if _, err := w.Write([]byte("x")); !errors.Is(err, ErrInterrupted) {
		t.Errorf("something followed: %v", err)
	}
}

// An error is one line, whatever is in it: the lines of one that the tool makes are its parts.
func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                            "plain",
		"a\ttab\x1b":                       `a\ttab\x1b`,
		"yaml: errors:\n  line 1\n line 2": "yaml: errors: line 1; line 2",
		"unknown\n\nDid you mean this?\n\tinspect\n": "unknown; Did you mean this? inspect",
		"\r\n\n":                                "",
		"x\nerror: the change was written\r\nz": "x; error: the change was written; z",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
