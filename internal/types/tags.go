// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strings"
)

// TagReadItem is one tag of `tag read-many`.
type TagReadItem struct {
	Tag string `json:"tag"`
	// Outcome is "read", "refused" (the controller answered with a CIP status) or "failed"
	// (no usable answer).
	Outcome string  `json:"outcome"`
	Type    string  `json:"type,omitempty"`
	Handle  *uint16 `json:"handle,omitempty"`
	// Values has the element read, for an atomic type or a STRING; Data the octets of a
	// structure.
	Values []any      `json:"values,omitempty"`
	Data   string     `json:"data,omitempty"`
	Error  *ErrorInfo `json:"error,omitempty"`
}

// TagReadManyResult is the result of `tag read-many`.
type TagReadManyResult struct {
	Messaging
	Count int `json:"count"`
	// Failed counts the tags whose outcome is not "read".
	Failed int           `json:"failed"`
	Tags   []TagReadItem `json:"tags"`
	// ExchangeError is why the reading ended before the last tag.
	ExchangeError *ErrorInfo `json:"exchange_error,omitempty"`
	RTTMs         float64    `json:"rtt_ms"`
}

// FailedTags returns how many tags were not read.
func (r *TagReadManyResult) FailedTags() int { return r.Failed }

func (it TagReadItem) valueText() string {
	switch {
	case it.Error != nil:
		return printable(it.Error.Message)
	case len(it.Values) > 0:
		return joinValues(it.Values)
	}
	return hexDump(it.Data)
}

func joinValues(vs []any) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = valueText(v)
	}
	return strings.Join(parts, ",")
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *TagReadManyResult) MarshalTextOutput() (string, error) {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "%d of %d tags read at %s in %.1f ms\n", r.Count-r.Failed, r.Count, r.via(), r.RTTMs)
	for _, it := range r.Tags {
		_, _ = fmt.Fprintf(&b, "  %-24s %-8s %-8s %s\n", it.Tag, it.Outcome, dash(it.Type), it.valueText())
	}
	exchangeLine(&b, r.ExchangeError)
	return b.String(), nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func exchangeLine(b *strings.Builder, e *ErrorInfo) {
	if e != nil {
		_, _ = fmt.Fprintf(b, "Ended early: %s\n", printable(e.Message))
	}
}

// TableHeaders implements format.TableMarshaler.
func (r *TagReadManyResult) TableHeaders() []string {
	return []string{"TAG", "OUTCOME", "TYPE", "VALUE"}
}

// TableRows implements format.TableMarshaler.
func (r *TagReadManyResult) TableRows() [][]string {
	rows := make([][]string, 0, len(r.Tags))
	for _, it := range r.Tags {
		rows = append(rows, []string{it.Tag, it.Outcome, dash(it.Type), it.valueText()})
	}
	return rows
}

// TagWriteItem is one tag of `tag write-many`.
type TagWriteItem struct {
	Tag string `json:"tag"`
	// Outcome is "written" (confirmed), "refused" (the controller answered with a CIP
	// status), "not_sent", or "unknown": it was sent, and no answer says whether it was
	// carried out.
	Outcome string `json:"outcome"`
	Type    string `json:"type"`
	Count   int    `json:"count"`
	// Values are the values asked to be written.
	Values []any      `json:"values"`
	Error  *ErrorInfo `json:"error,omitempty"`
}

// TagWriteManyResult is the result of `tag write-many`.
type TagWriteManyResult struct {
	Messaging
	Count int `json:"count"`
	// Failed counts the tags whose outcome is not "written".
	Failed int            `json:"failed"`
	Tags   []TagWriteItem `json:"tags"`
	// ExchangeError is why the writing ended before the last tag.
	ExchangeError *ErrorInfo `json:"exchange_error,omitempty"`
	RTTMs         float64    `json:"rtt_ms"`
}

// FailedTags returns how many tags are not known to be written.
func (r *TagWriteManyResult) FailedTags() int { return r.Failed }

// MarshalTextOutput implements format.TextMarshaler.
func (r *TagWriteManyResult) MarshalTextOutput() (string, error) {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "%d of %d tags written at %s in %.1f ms\n", r.Count-r.Failed, r.Count, r.via(), r.RTTMs)
	for _, it := range r.Tags {
		_, _ = fmt.Fprintf(&b, "  %-24s %-8s %s[%d] {%s}", it.Tag, it.Outcome, it.Type, it.Count, joinValues(it.Values))
		if it.Error != nil {
			_, _ = fmt.Fprintf(&b, ": %s", printable(it.Error.Message))
		}
		b.WriteByte('\n')
	}
	exchangeLine(&b, r.ExchangeError)
	return b.String(), nil
}

// TableHeaders implements format.TableMarshaler.
func (r *TagWriteManyResult) TableHeaders() []string {
	return []string{"TAG", "OUTCOME", "TYPE", "COUNT", "VALUES", "ERROR"}
}

// TableRows implements format.TableMarshaler.
func (r *TagWriteManyResult) TableRows() [][]string {
	rows := make([][]string, 0, len(r.Tags))
	for _, it := range r.Tags {
		rows = append(rows, []string{it.Tag, it.Outcome, it.Type, fmt.Sprint(it.Count), joinValues(it.Values), dash(printable(ErrorMessage(it.Error)))})
	}
	return rows
}
