// SPDX-License-Identifier: MIT

package runner

import (
	"github.com/otfabric/ethernetipctl/internal/errs"
)

// Always is the argument of [WithChange] of a command that always changes the target.
func Always() bool { return true }

// WithChange is for a command that changes the target when changes, called after the flags
// are parsed, reports it. Every error of the command then has an outcome: an error without
// one came before the change was sent.
func WithChange(changes func() bool) FormatRunOption {
	return func(c *formatRunConfig) { c.changes = changes }
}

func configOf(opts []FormatRunOption) *formatRunConfig {
	cfg := &formatRunConfig{}
	for _, o := range opts {
		o(cfg)
	}
	return cfg
}

// outcome gives err, when it has none, the outcome of a change that was not sent; an error of
// a command that changes nothing has no outcome.
func (c *formatRunConfig) outcome(err error) error {
	if err == nil {
		return nil
	}
	e, ok := errs.As(err)
	if c.changes == nil || !c.changes() {
		if ok && e.Outcome != "" {
			return e.WithOutcome("")
		}
		return err
	}
	if !ok {
		e = errs.Internal(err)
	}
	if e.Outcome == "" {
		e = e.WithOutcome(errs.OutcomeNotSent)
	}
	return e
}

// notShown is the error of a result that was not written: what it tells of was done.
func (c *formatRunConfig) notShown(err error, v any) error {
	e := outputErr(err)
	if c.changes == nil || !c.changes() {
		return e
	}
	if c.successExit != nil && c.successExit(v) != errs.ExitOK {
		return e.WithOutcome(errs.OutcomeUnknown) // some of it was done
	}
	return e.WithOutcome(errs.OutcomeWritten)
}
