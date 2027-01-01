// SPDX-License-Identifier: MIT

package format

import (
	"fmt"
	"io"
	"strings"
)

// TextMarshaler produces human-oriented CLI text (default --format text).
type TextMarshaler interface {
	MarshalTextOutput() (string, error)
}

// TableMarshaler produces a rectangular grid for --format table.
type TableMarshaler interface {
	TableHeaders() []string
	TableRows() [][]string
}

// Write renders v to w according to f. JSON always uses encoding/json.
// Text requires TextMarshaler; table requires TableMarshaler.
// Text and table outputs get exactly one trailing newline after successful write, and what does
// not print in them is escaped, whatever string of a result it is in.
// JSON is encoded fully into memory first, then written in one Write (no partial JSON on encode
// failure), except for a [List].
func Write(w io.Writer, f OutputFormat, v any) error {
	if l, ok := v.(List); ok {
		switch f {
		case FormatJSON:
			return writeListJSON(w, l)
		case FormatText:
			return writeListText(w, l)
		case FormatTable:
			_, n := l.JSONHead()
			return writeTable(w, l.TableHeaders(), n, l.TableRow)
		}
	}
	switch f {
	case FormatJSON:
		return WriteJSON(w, v, false)
	case FormatText:
		tm, ok := v.(TextMarshaler)
		if !ok {
			return fmt.Errorf("text output is not supported for this result type")
		}
		s, err := tm.MarshalTextOutput()
		if err != nil {
			return err
		}
		return writeTextWithTrailingNewline(w, s)
	case FormatTable:
		tm, ok := v.(TableMarshaler)
		if !ok {
			return fmt.Errorf("table output is not supported for this command")
		}
		rows := tm.TableRows()
		return writeTable(w, tm.TableHeaders(), len(rows), func(i int) []string { return rows[i] })
	default:
		return fmt.Errorf("unsupported format %q", f)
	}
}

func writeTextWithTrailingNewline(w io.Writer, s string) error {
	s = PrintableLines(s)
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	_, err := io.WriteString(w, s)
	return err
}
