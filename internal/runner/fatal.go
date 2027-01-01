// SPDX-License-Identifier: MIT

package runner

import (
	"errors"
	"fmt"
	"io"

	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// RenderFatal renders a fatal error to stdout/stderr and returns the process exit code (no os.Exit).
func RenderFatal(inv *Invocation, err error, stdout, stderr io.Writer, debug bool) int {
	code := fatalExitCode(err)
	if inv != nil && inv.HasOutputFormat && inv.OutputFormat == format.FormatJSON {
		if werr := writeFatalJSON(stdout, stderr, err, debug, inv.Stream); werr != nil {
			if !errors.Is(err, werr) {
				_, _ = fmt.Fprintf(stderr, "error: failed to write the JSON error object: %s\n", format.PrintableLines(werr.Error()))
			}
			// What happened is still to be told: a change may have been carried out.
			writeFatalText(stderr, err, debug)
			if errors.Is(err, werr) {
				return code // the output that failed is the error, or an interrupt ended it
			}
			return errs.ExitInternal
		}
		return code
	}
	writeFatalText(stderr, err, debug)
	return code
}

func fatalExitCode(err error) int {
	if e, ok := errs.As(err); ok {
		return errs.ExitCodeForKind(e.Kind)
	}
	return errs.ExitInternal
}

func writeFatalText(w io.Writer, err error, debug bool) {
	info := types.FatalInfoOf(err)
	_, _ = fmt.Fprintf(w, "error: %s\n", format.PrintableLines(info.Message))
	if debug {
		writeCauseChain(w, err)
	}
}

// writeFatalJSON writes the error envelope: indented like every document,
// or on one compact line after the records of a stream (JSON Lines).
func writeFatalJSON(stdout, stderr io.Writer, err error, debug, compact bool) error {
	env := types.ErrorEnvelope{Error: types.FatalInfoOf(err)}
	if werr := format.WriteJSON(stdout, env, compact); werr != nil {
		return werr
	}
	if debug {
		writeCauseChain(stderr, err)
	}
	return nil
}

func writeCauseChain(w io.Writer, err error) {
	for c := errors.Unwrap(err); c != nil; c = errors.Unwrap(c) {
		_, _ = fmt.Fprintf(w, "cause: %s\n", format.PrintableLines(c.Error()))
	}
}
