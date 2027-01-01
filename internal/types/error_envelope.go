// SPDX-License-Identifier: MIT

package types

import "github.com/otfabric/ethernetipctl/internal/errs"

// ErrorInfo is the structured error object for JSON output and embedded per-row failures.
type ErrorInfo struct {
	Kind    string `json:"kind"`
	Code    string `json:"code"`
	Message string `json:"message"`
	// CIPStatus and ExtendedStatus are the CIP general status and additional status words
	// the target answered with, for a refused request (kind "refused"); omitted otherwise.
	CIPStatus      *uint8   `json:"cip_status,omitempty"`
	ExtendedStatus []uint16 `json:"extended_status,omitempty"`
	// Where and Line are the place in an L5X file: the full name of the declaration and
	// its line; omitted otherwise.
	Where string `json:"where,omitempty"`
	Line  int    `json:"line,omitempty"`
}

// outcomeText ends the message of an error with an outcome. The message of a refusal says it
// already, and so does that of a missing --yes.
var outcomeText = map[string]string{
	errs.OutcomeNotSent: " (the change was not sent)",
	errs.OutcomeUnknown: " (the change may have been carried out)",
	errs.OutcomeWritten: " (the change was carried out)",
}

// ErrorEnvelope is the top-level JSON shape for fatal errors (--format json).
type ErrorEnvelope struct {
	Error FatalInfo `json:"error"`
}

// FatalInfo is the error object of a fatal error.
type FatalInfo struct {
	ErrorInfo
	// Outcome is what became of the change, for a command that changes the target:
	// "not_sent", "refused", "unknown" or "written"; omitted otherwise.
	Outcome string `json:"outcome,omitempty"`
}

// FatalInfoOf returns the error object of err, whose message ends with the outcome.
func FatalInfoOf(err error) FatalInfo {
	f := FatalInfo{ErrorInfo: *InfoOf(err)}
	if e, ok := errs.As(err); ok {
		f.Outcome = e.Outcome
	}
	if f.Code != errs.CodeConfirmationRequired {
		f.Message += outcomeText[f.Outcome]
	}
	return f
}

// ErrorMessage returns the display/API message for an embedded error pointer.
func ErrorMessage(e *ErrorInfo) string {
	if e == nil {
		return ""
	}
	return e.Message
}

// InfoOf returns the error object of err: that of the [errs.Error] in it, or an internal
// error with its text.
func InfoOf(err error) *ErrorInfo {
	e, ok := errs.As(err)
	if !ok {
		return &ErrorInfo{Kind: string(errs.KindInternal), Code: errs.CodeInternalUnexpected, Message: err.Error()}
	}
	msg := e.Message
	if msg == "" && e.Cause != nil {
		msg = e.Cause.Error()
	}
	if msg == "" {
		msg = err.Error()
	}
	info := &ErrorInfo{Kind: string(e.Kind), Code: e.Code, Message: msg, Where: e.Where, Line: e.Line}
	if e.CIP != nil {
		st := e.CIP.General
		info.CIPStatus = &st
		info.ExtendedStatus = e.CIP.Extended
	}
	return info
}
