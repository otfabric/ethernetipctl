// SPDX-License-Identifier: MIT

package runner

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"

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

// changesTarget is the annotation of [Changes]: the flags, or "" for always.
const changesTarget = "changes-target"

// Changes marks cmd as a command that changes the target: always, or when one of flags is
// given. It is WithChange for the errors that come before the command runs.
func Changes(cmd *cobra.Command, flags ...string) {
	annotate(cmd, changesTarget, strings.Join(flags, ","))
}

// NotRun gives err, for which cmd did not run with args (an unknown flag, a missing argument, a
// malformed environment variable), the outcome of a change that was not sent, when cmd is a
// command of [Changes].
func NotRun(cmd *cobra.Command, args []string, err error) error {
	flags, ok := cmd.Annotations[changesTarget]
	if !ok || flags != "" && !slices.ContainsFunc(strings.Split(flags, ","), func(f string) bool { return given(args, f) }) {
		return err
	}
	e, ok := errs.As(err)
	if !ok {
		e = errs.Internal(err)
	}
	return e.WithOutcome(errs.OutcomeNotSent)
}

// given tells whether the flag is among args, which may not parse, with a value other than none.
func given(args []string, flag string) bool {
	for i, a := range args {
		if a == "--" {
			return false
		}
		value, ok := strings.CutPrefix(a, "--"+flag)
		switch {
		case !ok:
			continue
		case value == "" && i+1 < len(args):
			value = args[i+1]
		case value == "" || value[0] != '=':
			continue
		default:
			value = value[1:]
		}
		return value != "" && value != "0"
	}
	return false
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
