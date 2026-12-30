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

// ErrorEnvelope is the top-level JSON shape for fatal errors (--format json).
type ErrorEnvelope struct {
	Error ErrorInfo `json:"error"`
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
