// SPDX-License-Identifier: MIT

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/spf13/cobra"
)

// FormatRunOption configures [RunFormattedWithOutputFormat].
type FormatRunOption func(*formatRunConfig)

type formatRunConfig struct {
	successExit func(any) int
	changes     func() bool
	done        bool
}

// WithSuccessExit sets process exit after a successful formatted write (ExitOK or ExitPartial).
func WithSuccessExit(fn func(any) int) FormatRunOption {
	return func(c *formatRunConfig) {
		c.successExit = fn
	}
}

// WithDone is for a command whose result tells of something that was done and stays: a file, a
// connection, a part of what was asked. The result is written also when an interrupt came before
// it. A command of [WithChange] that changes the target is one without this option.
func WithDone() FormatRunOption { return func(c *formatRunConfig) { c.done = true } }

// AttachOutputFormat parses the output format string and records it on Invocation for fatal rendering.
func AttachOutputFormat(cmd *cobra.Command, outputFormat string) (format.OutputFormat, error) {
	outFmt, ferr := format.Parse(outputFormat)
	if ferr != nil {
		return "", errs.FormatInvalid(ferr)
	}
	if inv := InvocationFrom(cmd.Context()); inv != nil {
		inv.Started = true
		inv.SetOutputFormat(outFmt)
	}
	return outFmt, nil
}

// RunFormattedChecked attaches output format, runs validate, then [RunFormattedWithOutputFormat].
// It is the validate → collect → stdout write flow every command with one final result shares.
func RunFormattedChecked(cmd *cobra.Command, outputFormat string, validate func() error, collect func(context.Context) (any, error), opts ...FormatRunOption) error {
	cfg := configOf(opts)
	outFmt, err := AttachOutputFormat(cmd, outputFormat)
	if err != nil {
		return cfg.outcome(err)
	}
	if err := validate(); err != nil {
		return cfg.outcome(errs.WrapValidation(err))
	}
	_, err = RunFormattedWithOutputFormat(cmd, outFmt, collect, opts...)
	return err
}

// RunFormattedWithOutputFormat runs collect and format.Write using an already-parsed output format.
func RunFormattedWithOutputFormat(cmd *cobra.Command, outFmt format.OutputFormat, collect func(context.Context) (any, error), opts ...FormatRunOption) (RunResult, error) {
	cfg := configOf(opts)
	ctx := cmd.Context()
	inv := InvocationFrom(ctx)
	if inv != nil {
		inv.SetOutputFormat(outFmt)
	}

	if err := errs.Interrupted(ctx); err != nil {
		return RunResult{}, cfg.outcome(err)
	}
	v, cerr := collect(ctx)
	if cerr != nil {
		return RunResult{}, cfg.outcome(cerr)
	}
	stdout := format.UntilDone(ctx, cmd.OutOrStdout())
	if err := errs.Interrupted(ctx); err != nil {
		if !cfg.done && (cfg.changes == nil || !cfg.changes()) {
			return RunResult{}, cfg.outcome(err)
		}
		stdout = cmd.OutOrStdout() // the whole of it: it tells how far the command came
	}

	if err := format.Write(stdout, outFmt, v); err != nil {
		return RunResult{}, cfg.notShown(err, v)
	}

	code := errs.ExitOK
	if cfg.successExit != nil {
		code = cfg.successExit(v)
	}
	if inv != nil {
		inv.SetSuccessExit(code)
	}
	return RunResult{ExitCode: code}, nil
}

// WriteContent writes generated content, which has no format, to stdout. write is called once, and
// not when the command was interrupted before.
func WriteContent(cmd *cobra.Command, write func(io.Writer) error) error {
	if err := errs.Interrupted(cmd.Context()); err != nil {
		return err
	}
	if err := write(format.UntilDone(cmd.Context(), cmd.OutOrStdout())); err != nil {
		return outputErr(err)
	}
	return nil
}

// Octets is content for [WriteContent] that is there.
func Octets(b []byte) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	}
}

// outputErr is the error of a result that was not written. Only a value that has no JSON,
// a defect of the command, has a code of its own, and so has an interrupt in the middle.
func outputErr(err error) *errs.Error {
	if errors.Is(err, format.ErrInterrupted) {
		return errs.New(errs.KindInterrupted, errs.CodeContextCanceled, err.Error(), err)
	}
	var (
		typ   *json.UnsupportedTypeError
		value *json.UnsupportedValueError
		own   *json.MarshalerError
	)
	if errors.As(err, &typ) || errors.As(err, &value) || errors.As(err, &own) {
		return errs.Output(errs.CodeJSONEncodeFailed, err)
	}
	return errs.Output(errs.CodeOutputWriteFailed, err)
}
