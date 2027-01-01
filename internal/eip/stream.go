// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/otfabric/ethernetipctl/internal/errs"
)

// errNotTaken ends a stream whose output does not take a record.
var errNotTaken = errors.New("the output did not take a record")

// writeGrace is how long a stream that is to end waits for its output to take what is
// left, as the adapter does for its events. A variable for the tests.
var writeGrace = time.Second

// output writes the records of a stream. An output that nobody reads holds the stream, but
// not its end: the zero value is ready for use.
type output struct {
	late <-chan time.Time // once a record was held at the end: writeGrace after that
}

// write runs f, which writes one record, on a goroutine that it waits for. When end is
// done, or was already, f has writeGrace left, and so have all the records after it
// together. After errNotTaken f may still run.
func (o *output) write(end context.Context, f func() error) error {
	done := make(chan error, 1)
	go func() { done <- f() }()
	ended := end.Done()
	if o.late != nil {
		ended = nil
	}
	for {
		select {
		case err := <-done:
			if err != nil {
				return errs.Output(errs.CodeOutputWriteFailed, err)
			}
			return nil
		case <-ended:
			ended, o.late = nil, time.After(writeGrace)
		case <-o.late:
			return errNotTaken
		}
	}
}

// notTaken says on stderr that the output of a stream is not complete, and returns the exit
// code. There is no error object: it would go to the same output. Nor does it wait for a
// stderr that nobody reads: that can be the same pipe.
func notTaken(stderr io.Writer, note string) int {
	var o output
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	_ = o.write(ended, func() error {
		_, err := fmt.Fprintf(stderr, "%serror: %v within %v: what was written is not complete\n", note, errNotTaken, writeGrace)
		return err
	})
	return errs.ExitInternal
}
