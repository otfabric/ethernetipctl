// SPDX-License-Identifier: MIT

package format

import (
	"context"
	"errors"
	"io"
	"sync"
)

// NewOutput returns w as the stdout of one invocation. After a write that failed, or that w took
// in part, it writes nothing more and returns that error: what follows, an error object or the
// next record, would be read as a part of the document that is not complete.
func NewOutput(w io.Writer) io.Writer { return &once{w: w} }

// Failed is the error that ended w, a writer of [NewOutput]: for output whose writer does not look
// at its errors, such as a help text.
func Failed(w io.Writer) error {
	if o, ok := w.(*once); ok {
		return o.failed()
	}
	return nil
}

type once struct {
	w   io.Writer
	mu  sync.Mutex // not held while w writes, which may never return
	err error
}

// end has every later write fail with err, as after a write that failed.
func (o *once) end(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.err == nil {
		o.err = err
	}
}

// ErrInterrupted is the error of an output that [UntilDone] ended.
var ErrInterrupted = errors.New("interrupted: the output is not complete")

// UntilDone returns w for one document, which it writes in parts. Once ctx ended no part follows the
// first one: the document ends there, with [ErrInterrupted], and nothing follows it on a w of
// [NewOutput]. A document of one part is always written whole.
func UntilDone(ctx context.Context, w io.Writer) io.Writer { return &untilDone{ctx: ctx, w: w} }

type untilDone struct {
	ctx   context.Context //nolint:containedctx // it is that of one document
	w     io.Writer
	begun bool
}

// ended is ErrInterrupted once ctx ended; nothing follows then.
func (u *untilDone) ended() error {
	if u.ctx.Err() == nil {
		return nil
	}
	if o, ok := u.w.(*once); ok {
		o.end(ErrInterrupted)
	}
	return ErrInterrupted
}

func (u *untilDone) Write(p []byte) (int, error) {
	n := 0
	for {
		if u.begun {
			if err := u.ended(); err != nil {
				return n, err
			}
		}
		u.begun = true
		part := p[n:min(len(p), n+partSize)]
		m, err := u.w.Write(part)
		n += m
		if err == nil && m < len(part) {
			err = io.ErrShortWrite
		}
		if err != nil || n == len(p) {
			return n, err
		}
	}
}

func (o *once) failed() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.err
}

func (o *once) Write(p []byte) (int, error) {
	if err := o.failed(); err != nil {
		return 0, err
	}
	n, err := o.w.Write(p)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		o.end(err)
	}
	return n, err
}
