// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strings"

	"github.com/otfabric/ethernetipctl/internal/format"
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
	var b strings.Builder
	writeValues(&b, vs, ",")
	return b.String()
}

func writeValues(b format.TextWriter, vs []any, sep string) {
	writeList(b, len(vs), sep, func(i int) string { return valueText(vs[i]) })
}

// writeLine writes the line of a text output for the tag.
func (it *TagReadItem) writeLine(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "  %-24s %-8s %-8s ", it.Tag, it.Outcome, dash(it.Type))
	if it.Error == nil && len(it.Values) == 0 {
		writeHex(b, it.Data)
	} else {
		_, _ = b.WriteString(it.valueText())
	}
	_ = b.WriteByte('\n')
}

// WriteText implements format.TextMarshaler.
func (r *TagReadManyResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "%d of %d tags read at %s in %.1f ms\n", r.Count-r.Failed, r.Count, r.via(), r.RTTMs)
	for i := range r.Tags {
		r.Tags[i].writeLine(b)
	}
	exchangeLine(b, r.ExchangeError)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func exchangeLine(b format.TextWriter, e *ErrorInfo) {
	if e != nil {
		_, _ = fmt.Fprintf(b, "Ended early: %s\n", printable(e.Message))
	}
}

// TableHeaders implements format.TableMarshaler.
func (r *TagReadManyResult) TableHeaders() []string {
	return []string{"TAG", "OUTCOME", "TYPE", "VALUE"}
}

// TableRows implements format.TableMarshaler.
func (r *TagReadManyResult) TableRows(row func(cells ...string)) {
	for _, it := range r.Tags {
		row(it.Tag, it.Outcome, dash(it.Type), it.valueText())
	}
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

// WriteText implements format.TextMarshaler.
func (r *TagWriteManyResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "%d of %d tags written at %s in %.1f ms\n", r.Count-r.Failed, r.Count, r.via(), r.RTTMs)
	for _, it := range r.Tags {
		_, _ = fmt.Fprintf(b, "  %-24s %-8s %s[%d] {", it.Tag, it.Outcome, it.Type, it.Count)
		writeValues(b, it.Values, ",")
		_ = b.WriteByte('}')
		if it.Error != nil {
			_, _ = fmt.Fprintf(b, ": %s", printable(it.Error.Message))
		}
		_ = b.WriteByte('\n')
	}
	exchangeLine(b, r.ExchangeError)
}

// TableHeaders implements format.TableMarshaler.
func (r *TagWriteManyResult) TableHeaders() []string {
	return []string{"TAG", "OUTCOME", "TYPE", "COUNT", "VALUES", "ERROR"}
}

// TableRows implements format.TableMarshaler.
func (r *TagWriteManyResult) TableRows(row func(cells ...string)) {
	for _, it := range r.Tags {
		row(it.Tag, it.Outcome, it.Type, fmt.Sprint(it.Count), joinValues(it.Values), dash(printable(ErrorMessage(it.Error))))
	}
}
