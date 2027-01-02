// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/otfabric/ethernetipctl/internal/format"
)

// TagField is a decoded member of a structure value.
type TagField struct {
	Name   string     `json:"name"`
	Type   string     `json:"type"`
	Value  any        `json:"value,omitempty"`
	Data   string     `json:"data,omitempty"`
	Fields []TagField `json:"fields,omitempty"`
}

// maxFieldPath is how many octets a row of a table has of the names of the members around a
// field: structures in structures, each with a long name, would repeat all of them in every row.
// Names of 40 characters have room for structures 12 deep.
const maxFieldPath = 512

func fieldLines(b format.TextWriter, fs []TagField, indent string) {
	for _, f := range fs {
		if len(f.Fields) > 0 {
			_, _ = fmt.Fprintf(b, "%s%s (%s):\n", indent, printable(f.Name), f.Type)
			fieldLines(b, f.Fields, indent+"  ")
			continue
		}
		_, _ = fmt.Fprintf(b, "%s%-20s %-8s ", indent, printable(f.Name), f.Type)
		if f.Value == nil {
			writeHex(b, f.Data)
		} else {
			_, _ = b.WriteString(valueText(f.Value))
		}
		_ = b.WriteByte('\n')
	}
}

// TagReadResult is the result of `tag read` and `tag decode`.
type TagReadResult struct {
	Messaging
	Tag string `json:"tag"`
	// Type is the atomic type ("DINT"), "STRING" for a Logix string, or "struct" with
	// Handle the structure handle.
	Type   string  `json:"type"`
	Handle *uint16 `json:"handle,omitempty"`
	// Struct is the structure's name (its template), with --decode.
	Struct string `json:"struct,omitempty"`
	Count  int    `json:"count"`
	Data   string `json:"data"`
	// Values are the elements, for atomic types and strings.
	Values []any `json:"values,omitempty"`
	// Fields is the decoded structure, with --decode.
	Fields []TagField `json:"fields,omitempty"`
	RTTMs  float64    `json:"rtt_ms"`
}

// WriteText implements format.TextMarshaler.
func (r *TagReadResult) WriteText(b format.TextWriter) {
	t := fmt.Sprintf("%s[%d]", r.Type, r.Count)
	switch {
	case r.Struct != "" && r.Handle != nil:
		t = fmt.Sprintf("%s[%d] (handle 0x%04X)", printable(r.Struct), r.Count, *r.Handle)
	case r.Handle != nil:
		t = fmt.Sprintf("%s handle 0x%04X[%d]", r.Type, *r.Handle, r.Count)
	}
	_, _ = fmt.Fprintf(b, "%s = %s at %s in %.1f ms\n", r.Tag, t, r.via(), r.RTTMs)
	for i, v := range r.Values {
		_, _ = fmt.Fprintf(b, "  [%d] %v\n", i, valueText(v))
	}
	if len(r.Fields) > 0 {
		fieldLines(b, r.Fields, "  ")
	}
	if len(r.Values) == 0 && len(r.Fields) == 0 {
		_, _ = b.WriteString("  ")
		writeHex(b, r.Data)
		_ = b.WriteByte('\n')
	}
}

// Int64Text is an integer of a 64-bit type (LINT, ULINT, LWORD) as decimal text: a string
// in JSON, where many parsers round a number above 2^53, and bare digits in text and
// tables. The type decides, never the value.
type Int64Text string

func valueText(v any) string {
	if s, ok := v.(string); ok {
		return strconv.Quote(s)
	}
	return fmt.Sprint(v)
}

// TableHeaders implements format.TableMarshaler.
func (r *TagReadResult) TableHeaders() []string { return []string{"TAG", "INDEX", "TYPE", "VALUE"} }

// TableRows implements format.TableMarshaler.
func (r *TagReadResult) TableRows(row func(cells ...string)) {
	for i, v := range r.Values {
		row(r.Tag, strconv.Itoa(i), r.Type, valueText(v))
	}
	// path is the names of the members around fs, and prefix what of it stands in each row.
	var walk func(path string, fs []TagField)
	walk = func(path string, fs []TagField) {
		prefix := ""
		if path != "" {
			prefix = printable(format.Shorten(path, maxFieldPath)) + "."
		}
		for _, f := range fs {
			if len(f.Fields) > 0 {
				inner := f.Name
				if path != "" {
					inner = path + "." + f.Name
				}
				walk(inner, f.Fields)
				continue
			}
			v := printable(fmt.Sprint(f.Value))
			if f.Value == nil {
				v = hexDump(f.Data)
			}
			row(r.Tag+"."+prefix+printable(f.Name), "-", f.Type, v)
		}
	}
	walk("", r.Fields)
	if len(r.Values) == 0 && len(r.Fields) == 0 {
		row(r.Tag, "-", r.Type, hexDump(r.Data))
	}
}

// TagWriteResult is the result of `tag write`.
type TagWriteResult struct {
	Messaging
	Tag    string `json:"tag"`
	Type   string `json:"type"`
	Count  int    `json:"count"`
	Values []any  `json:"values"`
	// Bit is the bit written with Read-Modify-Write, for a name that ends in a bit number.
	Bit   *int    `json:"bit,omitempty"`
	RTTMs float64 `json:"rtt_ms"`
}

// WriteText implements format.TextMarshaler.
func (r *TagWriteResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "Wrote %s = %s[%d] {", r.Tag, r.Type, r.Count)
	writeValues(b, r.Values, ", ")
	_, _ = fmt.Fprintf(b, "} at %s in %.1f ms", r.via(), r.RTTMs)
}

// TableHeaders implements format.TableMarshaler.
func (r *TagWriteResult) TableHeaders() []string { return []string{"TAG", "TYPE", "COUNT", "VALUES"} }

// TableRows implements format.TableMarshaler.
func (r *TagWriteResult) TableRows(row func(cells ...string)) {
	row(r.Tag, r.Type, strconv.Itoa(r.Count), joinValues(r.Values))
}

// TagEntry is an entry of the tag list.
type TagEntry struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Dims     []uint32 `json:"dims"`
	Instance uint32   `json:"instance"`
	// Template is the template ID of a structure tag.
	Template *uint16 `json:"template,omitempty"`
	System   bool    `json:"system"`
}

func (t *TagEntry) dimsText() string {
	if len(t.Dims) == 0 {
		return ""
	}
	parts := make([]string, len(t.Dims))
	for i, d := range t.Dims {
		parts[i] = strconv.FormatUint(uint64(d), 10)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// TagListResult is the result of `tag list`.
type TagListResult struct {
	Messaging
	// Program is the program whose tags were listed; "" for controller scope.
	Program string `json:"program"`
	// ProgramName is the controller's project name, where the controller reports it.
	ProgramName string     `json:"program_name,omitempty"`
	Count       int        `json:"count"`
	Tags        []TagEntry `json:"tags"`
}

// WriteText implements format.TextMarshaler.
func (r *TagListResult) WriteText(b format.TextWriter) {
	scope := "controller scope"
	if r.Program != "" {
		scope = printable(r.Program)
	}
	_, _ = fmt.Fprintf(b, "Tags of %s at %s: %d", scope, r.via(), r.Count)
	if r.ProgramName != "" {
		_, _ = fmt.Fprintf(b, " (project %q)", r.ProgramName)
	}
	_ = b.WriteByte('\n')
	for i := range r.Tags {
		t := &r.Tags[i]
		_, _ = fmt.Fprintf(b, "  %-32s %-16s instance %d\n", printable(t.Name)+t.dimsText(), printable(t.Type), t.Instance)
	}
}

// TableHeaders implements format.TableMarshaler.
func (r *TagListResult) TableHeaders() []string { return []string{"NAME", "TYPE", "DIMS", "INSTANCE"} }

// TableRows implements format.TableMarshaler.
func (r *TagListResult) TableRows(row func(cells ...string)) {
	for i := range r.Tags {
		t := &r.Tags[i]
		row(printable(t.Name), printable(t.Type), orDash(t.dimsText()), strconv.FormatUint(uint64(t.Instance), 10))
	}
}

// TemplateMember is a member of a structure template.
type TemplateMember struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Offset uint32 `json:"offset"`
	// Info is the array length of an array member, or the bit number of a BOOL.
	Info   uint16 `json:"info"`
	Hidden bool   `json:"hidden"`
}

// TemplateResult is the result of `tag types`.
type TemplateResult struct {
	Messaging
	ID      uint16           `json:"id"`
	Name    string           `json:"name"`
	Handle  uint16           `json:"handle"`
	Size    uint32           `json:"size"`
	Members []TemplateMember `json:"members"`
}

// WriteText implements format.TextMarshaler.
func (r *TemplateResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "Template 0x%04X %s at %s: handle 0x%04X, %d octets, %d members\n", r.ID, printable(r.Name), r.via(), r.Handle, r.Size, len(r.Members))
	for _, m := range r.Members {
		hidden := ""
		if m.Hidden {
			hidden = " (hidden)"
		}
		_, _ = fmt.Fprintf(b, "  %-24s %-16s offset %-4d info %d%s\n", printable(m.Name), m.Type, m.Offset, m.Info, hidden)
	}
}

// TableHeaders implements format.TableMarshaler.
func (r *TemplateResult) TableHeaders() []string {
	return []string{"MEMBER", "TYPE", "OFFSET", "INFO", "HIDDEN"}
}

// TableRows implements format.TableMarshaler.
func (r *TemplateResult) TableRows(row func(cells ...string)) {
	for _, m := range r.Members {
		row(printable(m.Name), m.Type, strconv.FormatUint(uint64(m.Offset), 10), strconv.Itoa(int(m.Info)), strconv.FormatBool(m.Hidden))
	}
}

// AdapterEvent is one record of the `adapter` stream.
type AdapterEvent struct {
	// Timestamp is when the event happened (RFC 3339, UTC, milliseconds).
	Timestamp string `json:"timestamp"`
	// Event is "listening", "connected", "disconnected", "request",
	// "connection-opened", "connection-closed", "assembly-write", "tag-write",
	// "tag-refused" (a read or write the tag's access refuses: Service and Status), "reset",
	// "project", "client-refused", "scenario-ended" and "fault" (with --project),
	// "stopping", "dropped" (events left out while stdout did not keep up; Detail
	// gives their number), "abandoned" (after "stopping": goroutines of the server still
	// in the tool's code when it closed; Detail gives their number), or "log-dropped"
	// (after "stopping": entries of the --debug trace that go-ethernetip left out;
	// Detail gives their number).
	Event    string      `json:"event"`
	Remote   string      `json:"remote,omitempty"`
	Address  string      `json:"address,omitempty"`
	Service  string      `json:"service,omitempty"`
	Status   string      `json:"status,omitempty"`
	Instance uint32      `json:"instance,omitempty"`
	Size     int         `json:"size,omitempty"`
	Data     string      `json:"data,omitempty"`
	Run      *bool       `json:"run,omitempty"`
	Tag      string      `json:"tag,omitempty"`
	Conn     *Connection `json:"connection,omitempty"`
	Detail   string      `json:"detail,omitempty"`
}

// WriteText implements format.TextMarshaler.
func (e *AdapterEvent) WriteText(b format.TextWriter) {
	line := fmt.Sprintf("%s  %-18s", e.Timestamp, e.Event)
	if parts := e.parts(); len(parts) > 0 {
		line += "  " + strings.Join(parts, "  ")
	}
	_, _ = b.WriteString(strings.TrimRight(line, " "))
}

func (e *AdapterEvent) parts() []string {
	var p []string
	add := func(k, v string) {
		if v != "" {
			p = append(p, k+"="+printable(v))
		}
	}
	add("address", e.Address)
	add("remote", e.Remote)
	add("service", e.Service)
	add("status", e.Status)
	if e.Instance != 0 {
		add("instance", strconv.FormatUint(uint64(e.Instance), 10))
	}
	if e.Data != "" || e.Size != 0 {
		add("size", strconv.Itoa(e.Size))
		add("data", e.Data)
	}
	if e.Run != nil {
		add("run", strconv.FormatBool(*e.Run))
	}
	add("tag", e.Tag)
	if e.Conn != nil {
		add("connection", fmt.Sprintf("class%d ot=0x%08X to=0x%08X serial=%d path=%s", e.Conn.Class, e.Conn.OTConnID, e.Conn.TOConnID, e.Conn.ConnectionSerial, e.Conn.Path))
	}
	add("detail", e.Detail)
	return p
}

// TableHeaders implements format.TableMarshaler.
func (e *AdapterEvent) TableHeaders() []string { return []string{"TIMESTAMP", "EVENT", "DETAIL"} }

// TableRows implements format.TableMarshaler.
func (e *AdapterEvent) TableRows(row func(cells ...string)) {
	row(e.Timestamp, e.Event, orDash(strings.Join(e.parts(), " ")))
}
