// SPDX-License-Identifier: MIT

package format

import (
	"fmt"
	"io"
)

// TextMarshaler produces human-oriented CLI text (default --format text).
type TextMarshaler interface {
	WriteText(w TextWriter)
}

// TableMarshaler produces a rectangular grid for --format table. TableRows calls row for each
// row, and is called twice for one table: the widths come first.
type TableMarshaler interface {
	TableHeaders() []string
	TableRows(row func(cells ...string))
}

// Write renders v to w according to f: JSON as encoding/json has it, text of a TextMarshaler and
// a table of a TableMarshaler. Each is written in parts as it is made ([WriteJSON]), so that a
// large result is not in memory a second time. Text and table end in one newline, and what does
// not print in them is escaped.
func Write(w io.Writer, f OutputFormat, v any) error {
	switch f {
	case FormatJSON:
		return WriteJSON(w, v, false)
	case FormatText:
		tm, ok := v.(TextMarshaler)
		if !ok {
			return fmt.Errorf("text output is not supported for this result type")
		}
		return writeText(w, tm)
	case FormatTable:
		tm, ok := v.(TableMarshaler)
		if !ok {
			return fmt.Errorf("table output is not supported for this command")
		}
		return writeTable(w, tm)
	default:
		return fmt.Errorf("unsupported format %q", f)
	}
}
