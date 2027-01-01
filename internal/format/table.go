// SPDX-License-Identifier: MIT

package format

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// writeTable writes n rows under headers, each column as wide as its widest cell and two
// spaces between them. It calls rowOf twice for each row and keeps none.
func writeTable(w io.Writer, headers []string, n int, rowOf func(i int) []string) error {
	row := func(i int) []string { return printableCells(rowOf(i)) }
	if len(headers) == 0 {
		return fmt.Errorf("table has no headers")
	}
	width := make([]int, len(headers))
	for i, h := range headers {
		width[i] = max(utf8.RuneCountInString(h), 1)
	}
	for i := range n {
		cells := row(i)
		if len(cells) != len(headers) {
			return fmt.Errorf("table row has %d columns, want %d", len(cells), len(headers))
		}
		for j, c := range cells {
			width[j] = max(width[j], utf8.RuneCountInString(c))
		}
	}
	bw := bufio.NewWriterSize(w, listBuffer)
	line := func(cells []string) {
		for j, c := range cells {
			_, _ = bw.WriteString(c)
			if j < len(cells)-1 { // no spaces at the end of a line
				for range width[j] - utf8.RuneCountInString(c) + 2 {
					_ = bw.WriteByte(' ')
				}
			}
		}
		_ = bw.WriteByte('\n')
	}
	line(headers)
	// The rule under each header is as wide as the header: a lone "-" reads as an empty
	// cell, the marker of a missing value.
	rule := make([]string, len(headers))
	for i, h := range headers {
		rule[i] = strings.Repeat("-", max(utf8.RuneCountInString(h), 1))
	}
	line(rule)
	for i := range n {
		line(row(i))
	}
	return bw.Flush() // the first error of the writes
}

// printableCells escapes what does not print in the cells of a row, in place.
func printableCells(cells []string) []string {
	for i, c := range cells {
		cells[i] = Printable(c)
	}
	return cells
}
