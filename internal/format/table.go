// SPDX-License-Identifier: MIT

package format

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// maxColumnWidth is the widest that a column is made, in characters: every row has its width. A
// longer cell is written whole, and only the rest of its own row is out of line.
const maxColumnWidth = 256

// writeTable writes the rows under their headers, each column as wide as its widest cell, up to
// maxColumnWidth, and two spaces between them. It keeps no row.
func writeTable(w io.Writer, tm TableMarshaler) error {
	headers := tm.TableHeaders()
	width := make([]int, len(headers))
	for i, h := range headers {
		width[i] = max(utf8.RuneCountInString(h), 1)
	}
	if err := checkRows(w, tm, headers, func(j int, c string) {
		width[j] = max(width[j], min(utf8.RuneCountInString(c), maxColumnWidth))
	}); err != nil {
		return err
	}
	bw := bufio.NewWriterSize(w, partSize)
	line := func(cells ...string) {
		for j, c := range printableCells(cells) {
			_, _ = bw.WriteString(c)
			if j < len(cells)-1 { // no spaces at the end of a line
				for range max(width[j]-utf8.RuneCountInString(c), 0) + 2 {
					_ = bw.WriteByte(' ')
				}
			}
		}
		_ = bw.WriteByte('\n')
	}
	line(headers...)
	// The rule under each header is as wide as the header: a lone "-" reads as an empty
	// cell, the marker of a missing value.
	rule := make([]string, len(headers))
	for i, h := range headers {
		rule[i] = strings.Repeat("-", max(utf8.RuneCountInString(h), 1))
	}
	line(rule...)
	tm.TableRows(line)
	return bw.Flush() // the first error of the writes
}

// checkRows tells of a table that is not rectangular, and calls cell for each cell of its rows. It
// ends, with ErrInterrupted, with the output of [UntilDone].
func checkRows(w io.Writer, tm TableMarshaler, headers []string, cell func(column int, c string)) error {
	if len(headers) == 0 {
		return fmt.Errorf("table has no headers")
	}
	var err error
	out, _ := w.(*untilDone)
	tm.TableRows(func(cells ...string) {
		if out != nil && err == nil {
			err = out.ended()
		}
		if len(cells) != len(headers) {
			err = cmp.Or(err, fmt.Errorf("table row has %d columns, want %d", len(cells), len(headers)))
		}
		if err != nil {
			return
		}
		for j, c := range printableCells(cells) {
			cell(j, c)
		}
	})
	return err
}

// printableCells escapes what does not print in the cells of a row, in place.
func printableCells(cells []string) []string {
	for i, c := range cells {
		if p := Printable(c); p != c {
			cells[i] = p
		}
	}
	return cells
}
