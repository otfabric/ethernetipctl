// SPDX-License-Identifier: MIT

package format

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Printable returns a string of a device or of a file for text and table output: every rune that
// strconv.Quote escapes (control characters, DEL, C1, U+2028 and U+2029, other runes that
// do not print) and every octet that is not UTF-8 is written as its Go escape ("\x1b",
// "\r", "\u2028", "\xff"); everything else is kept as it is. [escapeJSON] does the same for JSON.
func Printable(s string) string {
	plain := true
	for _, r := range s {
		if r == utf8.RuneError || !strconv.IsPrint(r) {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			_, _ = fmt.Fprintf(&b, `\x%02x`, s[i])
		case strconv.IsPrint(r):
			b.WriteString(s[i : i+n])
		default:
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		}
		i += n
	}
	return b.String()
}

// PrintableLines is [Printable] for a message of several lines: a newline and a tab stay.
func PrintableLines(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		n := strings.IndexAny(s[i:], "\n\t")
		if n < 0 {
			b.WriteString(Printable(s[i:]))
			break
		}
		b.WriteString(Printable(s[i : i+n]))
		b.WriteByte(s[i+n])
		i += n + 1
	}
	return b.String()
}

// escapeJSON writes the characters of a JSON document that do not print (DEL, C1, those
// that turn the direction of the text, and so on) as \uXXXX, which encoding/json does for
// C0 and U+2028 only. They are in strings, so the document has the same value. It returns
// doc itself when there are none.
func escapeJSON(doc []byte) []byte {
	var b *bytes.Buffer
	from := 0
	for i := 0; i < len(doc); {
		if c := doc[i]; c < utf8.RuneSelf && c != 0x7F {
			i++
			continue
		}
		r, n := utf8.DecodeRune(doc[i:])
		if r == utf8.RuneError || strconv.IsPrint(r) {
			i += n
			continue
		}
		if b == nil {
			b = bytes.NewBuffer(make([]byte, 0, len(doc)+64))
		}
		b.Write(doc[from:i])
		if hi, lo := utf16.EncodeRune(r); hi != utf8.RuneError {
			_, _ = fmt.Fprintf(b, `\u%04x\u%04x`, hi, lo)
		} else {
			_, _ = fmt.Fprintf(b, `\u%04x`, r)
		}
		i += n
		from = i
	}
	if b == nil {
		return doc
	}
	b.Write(doc[from:])
	return b.Bytes()
}

// WriteJSON writes v as one JSON document in one Write: indented, or compact on one line. A
// character that does not print is escaped. A value that has no JSON writes nothing.
func WriteJSON(w io.Writer, v any, compact bool) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	if !compact {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(escapeJSON(buf.Bytes()))
	return err
}
