// SPDX-License-Identifier: MIT

package format

import (
	"bufio"
	"io"
	"slices"
)

// TextWriter is where a result writes its text. It keeps the first error of a write, and writes
// nothing after it: the methods of a [TextMarshaler] have no error to look at.
type TextWriter interface {
	io.Writer
	io.StringWriter
	io.ByteWriter
}

// writeText writes the text of tm in parts, with one newline at the end. What does not print is
// escaped, whatever string of a result it is in.
func writeText(w io.Writer, tm TextMarshaler) error {
	t := &text{w: bufio.NewWriterSize(w, partSize)}
	tm.WriteText(t)
	if t.last != '\n' {
		_ = t.w.WriteByte('\n')
	}
	return t.w.Flush() // the first error of the writes
}

// text escapes each write by itself: one has whole characters.
type text struct {
	w    *bufio.Writer
	last byte
}

func (t *text) Write(p []byte) (int, error) {
	if len(p) > 0 && !slices.ContainsFunc(p, func(c byte) bool { return (c < ' ' || c > '~') && c != '\n' && c != '\t' }) {
		t.last = p[len(p)-1]
		return t.w.Write(p)
	}
	if _, err := t.WriteString(string(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (t *text) WriteString(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	s = PrintableLines(s)
	t.last = s[len(s)-1]
	return t.w.WriteString(s)
}

func (t *text) WriteByte(c byte) error {
	t.last = c
	return t.w.WriteByte(c)
}
