// SPDX-License-Identifier: MIT

package format

import (
	"bytes"
	"fmt"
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
	if prints(s, false) {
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

// prints tells whether [Printable], or [PrintableLines] with lines, has nothing to escape in s.
func prints(s string, lines bool) bool {
	for _, r := range s {
		if (r == utf8.RuneError || !strconv.IsPrint(r)) && (!lines || r != '\n' && r != '\t') {
			return false
		}
	}
	return true
}

// PrintableLines is [Printable] for a text of several lines: a newline and a tab stay.
func PrintableLines(s string) string {
	if prints(s, true) {
		return s
	}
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

// OneLine is [Printable] for an error: the lines that it has, as an error about several things
// does, are parts of one line.
func OneLine(s string) string {
	if !strings.Contains(s, "\n") {
		return Printable(s)
	}
	var b strings.Builder
	sep := ""
	for l := range strings.Lines(s) {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		b.WriteString(sep)
		b.WriteString(Printable(l))
		sep = "; "
		if strings.ContainsRune(":?", rune(l[len(l)-1])) {
			sep = " "
		}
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

// Shorten is s when it has at most n octets, and otherwise its first n with what was cut: "abc...
// (1000 octets)". It is for a text of a file or device that stands in every row of a result.
func Shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return fmt.Sprintf("%s... (%d octets)", strings.ToValidUTF8(s[:n], ""), len(s))
}
