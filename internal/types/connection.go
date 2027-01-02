// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/otfabric/ethernetipctl/internal/format"
)

// Connection describes a CIP connection: its IDs, triad and actual intervals.
type Connection struct {
	// Class is the transport class: 0, 1 (I/O) or 3 (explicit messaging).
	Class    uint8  `json:"class"`
	OTConnID uint32 `json:"ot_connection_id"`
	TOConnID uint32 `json:"to_connection_id"`
	// ConnectionSerial, OriginatorVendor and OriginatorSerial are the connection triad,
	// which forward-close needs.
	ConnectionSerial uint16 `json:"connection_serial"`
	OriginatorVendor uint16 `json:"originator_vendor"`
	OriginatorSerial uint32 `json:"originator_serial"`
	// OTRPIMs and TORPIMs are the actual packet intervals.
	OTRPIMs float64 `json:"ot_rpi_ms"`
	TORPIMs float64 `json:"to_rpi_ms"`
	Path    string  `json:"path"`
}

// Triad is the connection triad as text.
func (c Connection) Triad() string {
	return fmt.Sprintf("serial %d vendor %d originator %d", c.ConnectionSerial, c.OriginatorVendor, c.OriginatorSerial)
}

// ClosesIt says how to close the connection from another run.
func (c Connection) ClosesIt() string {
	return fmt.Sprintf("forward-close --yes --connection-serial %d --originator-vendor %d --originator-serial %d, with the same --route and path flags, closes it", c.ConnectionSerial, c.OriginatorVendor, c.OriginatorSerial)
}

func (c Connection) lines(b format.TextWriter, indent string) {
	kv(b, indent, "class", strconv.Itoa(int(c.Class)))
	kv(b, indent, "O->T conn ID", fmt.Sprintf("0x%08X", c.OTConnID))
	kv(b, indent, "T->O conn ID", fmt.Sprintf("0x%08X", c.TOConnID))
	kv(b, indent, "triad", c.Triad())
	kv(b, indent, "API", fmt.Sprintf("O->T %g ms, T->O %g ms", c.OTRPIMs, c.TORPIMs))
	kv(b, indent, "path", c.Path)
}

func (c Connection) rows(row func(cells ...string), prefix string) {
	row(prefix+"class", strconv.Itoa(int(c.Class)))
	row(prefix+"ot_connection_id", fmt.Sprintf("0x%08X", c.OTConnID))
	row(prefix+"to_connection_id", fmt.Sprintf("0x%08X", c.TOConnID))
	row(prefix+"connection_serial", strconv.Itoa(int(c.ConnectionSerial)))
	row(prefix+"originator_vendor", strconv.Itoa(int(c.OriginatorVendor)))
	row(prefix+"originator_serial", strconv.FormatUint(uint64(c.OriginatorSerial), 10))
	row(prefix+"ot_rpi_ms", fmt.Sprintf("%g", c.OTRPIMs))
	row(prefix+"to_rpi_ms", fmt.Sprintf("%g", c.TORPIMs))
	row(prefix+"path", c.Path)
}

// SessionResult is the result of `session`.
type SessionResult struct {
	Target string `json:"target"`
	Route  string `json:"route,omitempty"`
	Local  string `json:"local"`
	// Session is the session handle the target assigned.
	Session uint32 `json:"session"`
	// Connection is the Class 3 connection opened with --connected.
	Connection *Connection `json:"connection,omitempty"`
	HeldMs     float64     `json:"held_ms"`
	DurationMs float64     `json:"duration_ms"`
}

// WriteText implements format.TextMarshaler.
func (r *SessionResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "Session 0x%08X with %s from %s (registered in %.1f ms)\n", r.Session, r.Target, r.Local, r.DurationMs)
	if r.Route != "" {
		kv(b, "  ", "route", r.Route)
	}
	if r.Connection != nil {
		_, _ = b.WriteString("Class 3 connection:\n")
		r.Connection.lines(b, "  ")
	}
	if r.HeldMs > 0 {
		_, _ = fmt.Fprintf(b, "held for %.0f ms, then closed\n", r.HeldMs)
	}
}

// TableHeaders implements format.TableMarshaler.
func (r *SessionResult) TableHeaders() []string { return []string{"ATTRIBUTE", "VALUE"} }

// TableRows implements format.TableMarshaler.
func (r *SessionResult) TableRows(row func(cells ...string)) {
	row("target", Messaging{Target: r.Target, Route: r.Route}.via())
	row("local", r.Local)
	row("session", fmt.Sprintf("0x%08X", r.Session))
	if r.Connection != nil {
		r.Connection.rows(row, "connection.")
	}
}

// ForwardOpenResult is the result of `forward-open`.
type ForwardOpenResult struct {
	Target string `json:"target"`
	Route  string `json:"route,omitempty"`
	// Service is "Forward_Open" or "Large_Forward_Open".
	Service    string     `json:"service"`
	Transport  string     `json:"transport"`
	OTSize     uint16     `json:"ot_size"`
	TOSize     uint16     `json:"to_size"`
	Connection Connection `json:"connection"`
	// Closed is true when the connection was closed again with Forward_Close; with --keep
	// it is false and the target keeps it until it times out, or, with some targets, until
	// forward-close closes it.
	Closed bool    `json:"closed"`
	RTTMs  float64 `json:"rtt_ms"`
}

// WriteText implements format.TextMarshaler.
func (r *ForwardOpenResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "%s to %s accepted in %.1f ms (%s, O->T %d octets, T->O %d octets)\n", r.Service, r.via(), r.RTTMs, r.Transport, r.OTSize, r.TOSize)
	r.Connection.lines(b, "  ")
	if r.Closed {
		_, _ = b.WriteString("closed again with Forward_Close\n")
	} else {
		_, _ = fmt.Fprintf(b, "kept open: close it with forward-close %s --yes --connection-serial %d --originator-vendor %d --originator-serial %d and the same --route and path flags\n",
			r.Target, r.Connection.ConnectionSerial, r.Connection.OriginatorVendor, r.Connection.OriginatorSerial)
	}
}

// TableHeaders implements format.TableMarshaler.
func (r *ForwardOpenResult) TableHeaders() []string { return []string{"ATTRIBUTE", "VALUE"} }

// TableRows implements format.TableMarshaler.
func (r *ForwardOpenResult) TableRows(row func(cells ...string)) {
	row("target", r.via())
	row("service", r.Service)
	row("transport", r.Transport)
	r.Connection.rows(row, "")
	row("closed", strconv.FormatBool(r.Closed))
}

// Stays says what is left at the target, for a result that was not written; "" for nothing.
func (r *ForwardOpenResult) Stays() string {
	if r.Closed {
		return ""
	}
	return "the connection is open at the target (" + r.Connection.ClosesIt() + ")"
}

// via names the device that answered: the target, and the route through it.
func (r *ForwardOpenResult) via() string { return Messaging{Target: r.Target, Route: r.Route}.via() }

// ForwardCloseResult is the result of `forward-close`.
type ForwardCloseResult struct {
	Target           string  `json:"target"`
	Route            string  `json:"route,omitempty"`
	ConnectionSerial uint16  `json:"connection_serial"`
	OriginatorVendor uint16  `json:"originator_vendor"`
	OriginatorSerial uint32  `json:"originator_serial"`
	Path             string  `json:"path"`
	RTTMs            float64 `json:"rtt_ms"`
}

// WriteText implements format.TextMarshaler.
func (r *ForwardCloseResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "Forward_Close of connection serial %d vendor %d originator %d (%s) at %s accepted in %.1f ms",
		r.ConnectionSerial, r.OriginatorVendor, r.OriginatorSerial, r.Path, r.via(), r.RTTMs)
}

// TableHeaders implements format.TableMarshaler.
func (r *ForwardCloseResult) TableHeaders() []string {
	return []string{"TARGET", "CONNECTION_SERIAL", "ORIGINATOR_VENDOR", "ORIGINATOR_SERIAL", "PATH"}
}

// TableRows implements format.TableMarshaler.
func (r *ForwardCloseResult) TableRows(row func(cells ...string)) {
	row(r.via(), strconv.Itoa(int(r.ConnectionSerial)), strconv.Itoa(int(r.OriginatorVendor)), strconv.FormatUint(uint64(r.OriginatorSerial), 10), r.Path)
}

func (r *ForwardCloseResult) via() string { return Messaging{Target: r.Target, Route: r.Route}.via() }

// IOSample is one record of the `io` stream: input data as it arrived.
type IOSample struct {
	// ReceivedAt is when the data arrived (RFC 3339, UTC, milliseconds).
	ReceivedAt string `json:"received_at"`
	// Seq counts the samples written, from 1.
	Seq  uint64 `json:"seq"`
	Run  bool   `json:"run"`
	Size int    `json:"size"`
	Data string `json:"data"`
	// Connection is the I/O connection, in the first record: what forward-close needs when the
	// target keeps it.
	Connection *Connection `json:"connection,omitempty"`
}

// IOLeft is the last record of the `io` stream, in JSON only, when the connection may still be
// open at the target. Text has it on stderr, as every format does.
type IOLeft struct {
	Connection Connection `json:"connection"`
	// CloseError is why the connection was not closed.
	CloseError string `json:"close_error"`
	// ClosesIt is how to close it.
	ClosesIt string `json:"closes_it"`
}

// WriteText implements format.TextMarshaler.
func (s *IOSample) WriteText(b format.TextWriter) {
	mode := "run "
	if !s.Run {
		mode = "idle"
	}
	_, _ = fmt.Fprintf(b, "%s  #%-6d %s  ", s.ReceivedAt, s.Seq, mode)
	writeHex(b, s.Data)
}

// TableHeaders implements format.TableMarshaler.
func (s *IOSample) TableHeaders() []string { return []string{"RECEIVED", "SEQ", "RUN", "SIZE", "DATA"} }

// TableRows implements format.TableMarshaler.
func (s *IOSample) TableRows(row func(cells ...string)) {
	row(s.ReceivedAt, strconv.FormatUint(s.Seq, 10), strconv.FormatBool(s.Run), strconv.Itoa(s.Size), orDash(s.Data))
}

// Check is one check of `diagnose`.
type Check struct {
	Name string `json:"name"`
	// Status is "ok", "error" or "skipped" (a check that needs one that failed).
	Status     string  `json:"status"`
	DurationMs float64 `json:"duration_ms"`
	// Detail has the fields of the other commands under their names, with their types. A
	// status word is named by what it is the status of: Status above is that of the check.
	Detail map[string]any `json:"detail,omitempty"`
	Error  *ErrorInfo     `json:"error,omitempty"`
}

// DiagnoseResult is the result of `diagnose`.
type DiagnoseResult struct {
	Target string `json:"target"`
	// OK is true when every check passed.
	OK         bool    `json:"ok"`
	Passed     int     `json:"passed"`
	Failed     int     `json:"failed"`
	Skipped    int     `json:"skipped"`
	DurationMs float64 `json:"duration_ms"`
	Checks     []Check `json:"checks"`
}

// WriteText implements format.TextMarshaler.
func (r *DiagnoseResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "Diagnosis of %s: %d passed, %d failed, %d skipped in %.0f ms\n", r.Target, r.Passed, r.Failed, r.Skipped, r.DurationMs)
	for _, c := range r.Checks {
		_, _ = fmt.Fprintf(b, "  %-7s %-20s %8.1f ms  %s\n", strings.ToUpper(c.Status), c.Name, c.DurationMs, c.detailText())
	}
}

// detailText renders the detail of a check, or its error.
func (c Check) detailText() string {
	if c.Error != nil {
		return printable(c.Error.Message)
	}
	return DetailText(c.Detail)
}

// hexDigits are the details that are in hex in a text, with their digits.
var hexDigits = map[string]int{"session": 8, "serial_number": 8, "device_status": 4, "interface_status": 8}

// DetailText renders a map as key=value pairs in key order, without the texts that are empty;
// what does not print (a device's product or host name may hold anything) is escaped.
// A session handle, a serial number and the status words are in hex, as in the other commands,
// whatever integer they are; every other number is decimal.
func DetailText(m map[string]any) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := m[k]
		if digits := hexDigits[k]; digits > 0 {
			v = fmt.Sprintf("0x%0*X", digits, v)
		}
		switch x := v.(type) {
		case string:
			if x == "" {
				continue
			}
		case []Service:
			names := make([]string, len(x))
			for i, s := range x {
				names[i] = s.Name
			}
			v = strings.Join(names, ",")
		}
		parts = append(parts, fmt.Sprintf("%s=%v", k, v))
	}
	return printable(strings.Join(parts, " "))
}

// TableHeaders implements format.TableMarshaler.
func (r *DiagnoseResult) TableHeaders() []string { return []string{"CHECK", "STATUS", "MS", "DETAIL"} }

// TableRows implements format.TableMarshaler.
func (r *DiagnoseResult) TableRows(row func(cells ...string)) {
	for _, c := range r.Checks {
		row(c.Name, c.Status, fmt.Sprintf("%.1f", c.DurationMs), orDash(c.detailText()))
	}
}
