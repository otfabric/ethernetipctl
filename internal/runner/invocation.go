// SPDX-License-Identifier: MIT

package runner

import (
	"context"

	"github.com/otfabric/ethernetipctl/internal/format"
)

type invocationKey struct{}

// Invocation holds per-invocation output format and success exit code (mutated through command run).
type Invocation struct {
	OutputFormat    format.OutputFormat
	HasOutputFormat bool
	SuccessExitCode int
	SuccessExitSet  bool
	// Stream is set for a command that writes JSON Lines: its fatal error
	// is one compact line too.
	Stream bool
	// Started is set once the command runs: its arguments and --format are in order.
	Started bool
}

// SetOutputFormat records the resolved stdout format after format.Parse.
func (inv *Invocation) SetOutputFormat(f format.OutputFormat) {
	inv.OutputFormat = f
	inv.HasOutputFormat = true
}

// SetSuccessExit records the process exit code for a successful command (Err() == nil).
func (inv *Invocation) SetSuccessExit(code int) {
	inv.SuccessExitCode = code
	inv.SuccessExitSet = true
}

// WithInvocation attaches inv to ctx (typically root ExecuteContext).
func WithInvocation(ctx context.Context, inv *Invocation) context.Context {
	return context.WithValue(ctx, invocationKey{}, inv)
}

// InvocationFrom returns the invocation state from ctx, or nil.
func InvocationFrom(ctx context.Context) *Invocation {
	v, _ := ctx.Value(invocationKey{}).(*Invocation)
	return v
}
