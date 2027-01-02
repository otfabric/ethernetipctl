// SPDX-License-Identifier: MIT

package errs

import (
	"context"
	"errors"
	"fmt"
)

// Error is a typed CLI/EtherNet/IP failure with stable Kind and Code.
type Error struct {
	Kind    Kind
	Code    string
	Message string
	Cause   error
	// CIP is the CIP status of a refused request, when the target sent one.
	CIP *CIPStatus
	// Where and Line are the place in an input file: the name it is about and its line,
	// "" and 0 when there is none.
	Where string
	Line  int
	// Outcome is what became of the change that the command was to make: one of the
	// Outcome constants, "" for a command that changes nothing.
	Outcome string
}

// The outcomes of a change, the words of the outcomes of `tag write-many`.
const (
	OutcomeNotSent = "not_sent" // the target did not get it
	OutcomeRefused = "refused"  // the target answered that it did not do it
	OutcomeUnknown = "unknown"  // it was sent, and the target may have done it
	OutcomeWritten = "written"  // the target confirmed it, and something after it failed
)

// WithOutcome returns a copy of e with the outcome.
func (e *Error) WithOutcome(outcome string) *Error {
	c := *e
	c.Outcome = outcome
	return &c
}

// CIPStatus is the general status and the additional status words of a CIP response.
type CIPStatus struct {
	General  uint8
	Extended []uint16
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Kind)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// New constructs a typed error with a user-facing message.
func New(kind Kind, code, message string, cause error) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Cause: cause}
}

// InvalidInput wraps validation or bad user input.
func InvalidInput(code, message string, cause error) *Error {
	return New(KindInvalidInput, code, message, cause)
}

// Output wraps encode/render/write failures.
func Output(code string, cause error) *Error {
	msg := "output error"
	if cause != nil {
		msg = cause.Error()
	}
	return New(KindOutput, code, msg, cause)
}

// Internal wraps unexpected failures.
func Internal(cause error) *Error {
	return New(KindInternal, CodeInternalUnexpected, "internal error", cause)
}

// As returns (*Error, true) if err unwraps to *Error.
func As(err error) (*Error, bool) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e, true
	}
	return nil, false
}

// FormatInvalid wraps format.Parse failures.
func FormatInvalid(cause error) *Error {
	return InvalidInput(CodeInvalidFormat, fmt.Sprintf("invalid output format: %v", cause), cause)
}

// WrapValidation wraps validate.* / config check failures as invalid input with a stable message prefix.
// If cause is already a typed *Error (e.g. one from parsing an object or range), it is returned as-is.
func WrapValidation(cause error) *Error {
	if cause == nil {
		return nil
	}
	if e, ok := As(cause); ok {
		return e
	}
	return InvalidInput(CodeInvalidInput, fmt.Sprintf("invalid input: %v", cause), cause)
}

// Interrupted is the error of a command that ctx ended before it had its result, and nil as long as
// ctx goes on.
func Interrupted(ctx context.Context) error {
	err := ctx.Err()
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded):
		return New(KindTimeout, CodeRequestTimeout, "timeout", err)
	default:
		return New(KindInterrupted, CodeContextCanceled, "interrupted", err)
	}
}
