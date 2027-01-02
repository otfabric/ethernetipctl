// SPDX-License-Identifier: MIT

package format

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// StreamWriter renders a sequence of records of the same shape, one at a time, for commands
// that produce output continuously:
//
//   - text: one [TextMarshaler] rendering per record;
//   - json: one compact JSON object per line (JSON Lines);
//   - table: a header before the first record, then one line per row. Column widths are
//     fixed by the first record, at maxColumnWidth at most; wider cells are not truncated.
type StreamWriter struct {
	w      io.Writer
	f      OutputFormat
	widths []int
}

// NewStreamWriter returns a StreamWriter that renders to w in format f.
func NewStreamWriter(w io.Writer, f OutputFormat) *StreamWriter {
	return &StreamWriter{w: w, f: f}
}

// JSON reports whether the records are written as JSON.
func (s *StreamWriter) JSON() bool { return s.f == FormatJSON }

// minStreamColumnWidth leaves room for typical values under a short header such as an address.
const minStreamColumnWidth = 8

// Write renders one record.
func (s *StreamWriter) Write(v any) error {
	switch s.f {
	case FormatJSON:
		return WriteJSON(s.w, v, true)
	case FormatText:
		tm, ok := v.(TextMarshaler)
		if !ok {
			return fmt.Errorf("text output is not supported for this result type")
		}
		return writeText(s.w, tm)
	case FormatTable:
		tm, ok := v.(TableMarshaler)
		if !ok {
			return fmt.Errorf("table output is not supported for this command")
		}
		return s.writeTable(tm)
	default:
		return fmt.Errorf("unsupported format %q", s.f)
	}
}

func (s *StreamWriter) writeTable(tm TableMarshaler) error {
	headers := tm.TableHeaders()
	first := s.widths == nil
	widths := s.widths
	if first {
		widths = make([]int, len(headers))
		for i, h := range headers {
			widths[i] = max(len(h), minStreamColumnWidth)
		}
	}
	if err := checkRows(s.w, tm, headers, func(j int, c string) {
		if first {
			widths[j] = max(widths[j], min(len(c), maxColumnWidth))
		}
	}); err != nil {
		return err
	}
	s.widths = widths
	bw := bufio.NewWriterSize(s.w, partSize)
	row := func(cells ...string) { s.writeRow(bw, printableCells(cells)) }
	if first {
		row(headers...)
		rule := make([]string, len(headers))
		for i := range rule {
			rule[i] = "-"
		}
		row(rule...)
	}
	tm.TableRows(row)
	return bw.Flush()
}

// writeRow pads every cell to its column width, separated by two spaces, and leaves out the
// spaces at the end of the line.
func (s *StreamWriter) writeRow(w *bufio.Writer, cells []string) {
	spaces := 0
	for i, c := range cells {
		if text := strings.TrimRight(c, " "); text != "" {
			for range spaces {
				_ = w.WriteByte(' ')
			}
			_, _ = w.WriteString(text)
			spaces = len(c) - len(text)
		} else {
			spaces += len(c)
		}
		spaces += max(s.widths[i]-utf8.RuneCountInString(c), 0) + 2
	}
	_ = w.WriteByte('\n')
}
