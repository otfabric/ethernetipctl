// SPDX-License-Identifier: MIT

package format

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
	"time"
)

// NotesGrace is how long a command waits for a stderr that takes nothing: once while it runs,
// when more than maxNotes wait, and at its end.
const NotesGrace = time.Second

// maxNotes is how many octets wait for stderr at most. One note is always taken.
const maxNotes = 1 << 20

// Notes is the stderr of one invocation: messages, errors and the trace of --debug. They are
// written in order by a goroutine of its own, so that a stderr nobody reads (a paused
// terminal, a full pipe) does not hold what the command has open at a device. What does not
// fit is left out and counted in a line of its own.
type Notes struct {
	w io.Writer

	mu      sync.Mutex
	queue   [][]byte
	size    int  // octets in queue
	lost    int  // notes left out since the last one that was taken
	held    bool // w took nothing for NotesGrace: nothing waits for it until it goes on
	writing bool
	closed  bool
	moved   chan struct{} // closed, and replaced, after each write
}

// NewNotes returns w as the stderr of one invocation. Call [Notes.End] at its end.
func NewNotes(w io.Writer) *Notes { return &Notes{w: w, moved: make(chan struct{})} }

// Unwrap returns the writer itself, for a log that has a goroutine and a count of its own.
func (n *Notes) Unwrap() io.Writer { return n.w }

// Write takes p as one note. It never fails: nobody could be told.
func (n *Notes) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for !n.closed && n.size > 0 && n.size+len(p) > maxNotes {
		if n.held {
			n.lost++
			return len(p), nil
		}
		n.held = !wait(n, time.After(NotesGrace))
	}
	if !n.closed {
		n.add(bytes.Clone(p))
	}
	return len(p), nil
}

// wait waits for the end of a write, and returns false when late comes first. n.mu is held, but
// not while it waits.
func wait[T any](n *Notes, late <-chan T) bool {
	moved := n.moved
	n.mu.Unlock()
	defer n.mu.Lock()
	select {
	case <-moved:
		return true
	case <-late:
		return false
	}
}

// add queues a note, after the line that counts those left out before it.
func (n *Notes) add(p []byte) {
	if n.lost > 0 {
		p = append(fmt.Appendf(nil, "%d message(s) not written: stderr did not keep up\n", n.lost), p...)
		n.lost = 0
	}
	n.queue = append(n.queue, p)
	n.size += len(p)
	if !n.writing {
		n.writing = true
		go n.write()
	}
}

// write writes what is queued, and ends when that is done.
func (n *Notes) write() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for len(n.queue) > 0 {
		p := n.queue[0]
		n.mu.Unlock()
		_, _ = n.w.Write(p)
		n.mu.Lock()
		n.queue[0] = nil
		n.queue, n.size, n.held = n.queue[1:], n.size-len(p), false
		if len(n.queue) == 0 && n.lost > 0 {
			n.add(nil)
		}
		close(n.moved)
		n.moved = make(chan struct{})
	}
	n.writing = false
}

// Written waits until the notes to w so far are written, when w is one, for NotesGrace or until ctx
// is done at most: what is said before something is done is not to be lost with the process.
func Written(ctx context.Context, w io.Writer) {
	n, ok := w.(*Notes)
	if !ok {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	late, cancel := context.WithTimeout(ctx, NotesGrace)
	defer cancel()
	for n.size > 0 && !n.held {
		if !wait(n, late.Done()) {
			n.held = ctx.Err() == nil
			return
		}
	}
}

// End waits until every note is written. Once ctx is done that is for NotesGrace at most: what is
// left then may still be written, or never. Later notes are dropped.
func (n *Notes) End(ctx context.Context) {
	n.mu.Lock()
	n.closed = true
	n.mu.Unlock()
	var late <-chan time.Time
	for done := ctx.Done(); ; {
		n.mu.Lock()
		left, moved := n.size, n.moved
		n.mu.Unlock()
		if left == 0 {
			return
		}
		select {
		case <-moved:
		case <-done:
			done, late = nil, time.After(NotesGrace)
		case <-late:
			return
		}
	}
}
