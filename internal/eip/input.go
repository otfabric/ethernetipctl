// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"io"
)

// UntilDone returns r until ctx ends, whose error it has from then on: a file is not read to its end
// for a command that is to end.
func UntilDone(ctx context.Context, r io.Reader) io.Reader { return untilDone{ctx, r} }

type untilDone struct {
	ctx context.Context //nolint:containedctx // it is that of reading one file
	r   io.Reader
}

func (u untilDone) Read(p []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.r.Read(p)
}
