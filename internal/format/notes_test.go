// SPDX-License-Identifier: MIT

package format

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// gate is a stderr that takes one write for each value of open, and all once it is closed.
type gate struct {
	open chan struct{}
	got  bytes.Buffer
}

func (g *gate) Write(p []byte) (int, error) {
	<-g.open
	return g.got.Write(p)
}

// Notes are written in order, whoever reads them, and a note does not wait for the one before.
func TestNotes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gate{open: make(chan struct{})}
		n := NewNotes(g)
		if n.Unwrap() != g {
			t.Error("another writer")
		}
		want := ""
		start := time.Now()
		for i := range 100 {
			line := fmt.Sprintf("note %d\n", i)
			want += line
			b := []byte(line)
			if k, err := n.Write(b); k != len(b) || err != nil {
				t.Fatal(k, err)
			}
			clear(b) // it is the caller's again
		}
		if d := time.Since(start); d != 0 {
			t.Errorf("the notes waited %v", d)
		}
		close(g.open)
		n.End(t.Context())
		if g.got.String() != want {
			t.Errorf("got %q", g.got.String())
		}
		_, _ = n.Write([]byte("after the end"))
		synctest.Wait()
		if g.got.String() != want {
			t.Error("a note after the end")
		}
	})
}

// When too much waits, a stderr that takes nothing holds its writer once, and for NotesGrace. What
// is left out is counted where it would have been, and everything is taken again afterwards.
func TestNotesThatNobodyReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gate{open: make(chan struct{})}
		n := NewNotes(g)
		big := strings.Repeat("x", maxNotes/4-1) + "\n"
		write := func(s string) time.Duration {
			start := time.Now()
			_, _ = n.Write([]byte(s))
			return time.Since(start)
		}
		for range 4 {
			if d := write(big); d != 0 {
				t.Errorf("a note that fits waited %v", d)
			}
		}
		if d := write("lost\n"); d != NotesGrace {
			t.Errorf("the first that does not fit waited %v", d)
		}
		for range 9 {
			if d := write("lost\n"); d != 0 {
				t.Errorf("one after it waited %v", d)
			}
		}
		if n.size > maxNotes {
			t.Errorf("%d octets wait", n.size)
		}
		g.open <- struct{}{}
		synctest.Wait()
		if d := write("taken\n"); d != 0 {
			t.Errorf("with room again a note waited %v", d)
		}
		close(g.open)
		n.End(t.Context())
		want := strings.Repeat(big, 4) + "10 message(s) not written: stderr did not keep up\ntaken\n"
		if got := g.got.String(); got != want {
			t.Errorf("%d octets, want %d; the end is %q", len(got), len(want), got[max(0, len(got)-100):])
		}
	})
}

// A slow reader loses nothing: a note that finds no room waits for the next write to end.
func TestNotesWaitForASlowReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gate{open: make(chan struct{})}
		go func() {
			for range 12 {
				time.Sleep(NotesGrace * 9 / 10)
				g.open <- struct{}{}
			}
		}()
		n := NewNotes(g)
		part := strings.Repeat("y", maxNotes/4)
		for range 12 {
			_, _ = n.Write([]byte(part))
		}
		n.End(t.Context())
		if g.got.Len() != 12*len(part) {
			t.Errorf("%d octets", g.got.Len())
		}
	})
}

// The count of what was left out is written also when no note follows.
func TestNotesCountAtTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gate{open: make(chan struct{})}
		n := NewNotes(g)
		for range 2 {
			_, _ = n.Write(make([]byte, maxNotes))
		}
		close(g.open)
		n.End(t.Context())
		if got := g.got.String()[maxNotes:]; got != "1 message(s) not written: stderr did not keep up\n" {
			t.Errorf("%q", got)
		}
	})
}

// The end waits for a stderr as long as it takes, and for NotesGrace once the command is to end.
func TestNotesEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gate{open: make(chan struct{})}
		defer close(g.open)
		n := NewNotes(g)
		_, _ = n.Write([]byte("a note"))
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		start := time.Now()
		n.End(ctx)
		if d := time.Since(start); d != time.Hour+NotesGrace {
			t.Errorf("waited %v", d)
		}
	})
}

// Written returns once the notes so far are written, when the context ends, or after a while, and then
// does not wait for that stderr again.
func TestWritten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		Written(t.Context(), &bytes.Buffer{}) // nothing to wait for
		g := &gate{open: make(chan struct{})}
		n := NewNotes(g)
		Written(t.Context(), n)
		_, _ = n.Write([]byte("one"))
		_, _ = n.Write([]byte("two"))
		time.AfterFunc(NotesGrace/2, func() { g.open <- struct{}{}; g.open <- struct{}{} })
		if Written(t.Context(), n); g.got.String() != "onetwo" {
			t.Errorf("written: %q", g.got.String())
		}
		_, _ = n.Write([]byte("three"))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		start := time.Now()
		if Written(ctx, n); time.Since(start) != 0 {
			t.Errorf("after the end of the context it waited %v", time.Since(start))
		}
		for _, want := range []time.Duration{NotesGrace, 0} {
			start = time.Now()
			if Written(t.Context(), n); time.Since(start) != want {
				t.Errorf("for a stderr that takes nothing it waited %v, want %v", time.Since(start), want)
			}
		}
		close(g.open)
		n.End(t.Context())
	})
}
