// SPDX-License-Identifier: MIT

package format

import (
	"io"
	"sync"
)

// NewOutput returns w as the stdout of one invocation. After a write that failed, or that w took
// in part, it writes nothing more and returns that error: what follows, an error object or the
// next record, would be read as a part of the document that is not complete.
func NewOutput(w io.Writer) io.Writer { return &once{w: w} }

type once struct {
	w   io.Writer
	mu  sync.Mutex // not held while w writes, which may never return
	err error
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
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.err == nil {
			o.err = err
		}
	}
	return n, err
}
