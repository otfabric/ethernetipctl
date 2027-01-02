// SPDX-License-Identifier: MIT

package format

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
)

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// After a write that failed, or that took a part, nothing more is written and the error stays.
func TestOutputEndsWithAFailedWrite(t *testing.T) {
	broken := errors.New("broken")
	for _, c := range []struct {
		n         int
		err, want error
	}{{0, broken, broken}, {2, broken, broken}, {2, nil, io.ErrShortWrite}} {
		var got strings.Builder
		first := true
		w := NewOutput(writerFunc(func(p []byte) (int, error) {
			if string(p) == "before" || !first {
				return got.Write(p)
			}
			first = false
			_, _ = got.Write(p[:c.n])
			return c.n, c.err
		}))
		if n, err := w.Write([]byte("before")); n != 6 || err != nil {
			t.Errorf("%d, %v", n, err)
		}
		if n, err := w.Write([]byte("document")); n != c.n || !errors.Is(err, c.want) {
			t.Errorf("%d, %v", n, err)
		}
		if n, err := w.Write([]byte("more")); n != 0 || !errors.Is(err, c.want) {
			t.Errorf("after it: %d, %v", n, err)
		}
		if got.String() != "before"+"document"[:c.n] {
			t.Errorf("%q", got.String())
		}
	}
}

type oddResult string

func (r oddResult) WriteText(w TextWriter)              { _, _ = w.Write([]byte("a " + string(r) + "\n\tb")) }
func (r oddResult) TableHeaders() []string              { return []string{"A", "B"} }
func (r oddResult) TableRows(row func(cells ...string)) { row("1", string(r)+"\n") }

// A string that a result did not escape is escaped when it is written, in every form.
func TestWritingEscapes(t *testing.T) {
	const odd = "x\x1b[2J\u202e\u009b\x7f"
	const escaped = `x\x1b[2J\u202e\u009b\x7f`
	list := makeList(1)
	list.Target, list.Items[0].Name = odd, odd
	for _, f := range []OutputFormat{FormatText, FormatTable} {
		for name, write := range map[string]func(w io.Writer) error{
			"result": func(w io.Writer) error { return Write(w, f, oddResult(odd)) },
			"stream": func(w io.Writer) error { return NewStreamWriter(w, f).Write(oddResult(odd)) },
			"list":   func(w io.Writer) error { return Write(w, f, list) },
		} {
			var b strings.Builder
			if err := write(&b); err != nil {
				t.Fatal(err)
			}
			want := 1
			if name == "list" && f == FormatText {
				want = 2
			}
			if strings.ContainsAny(b.String(), "\x1b\u202e\u009b\x7f") || strings.Count(b.String(), escaped) != want {
				t.Errorf("%s %s: %q", name, f, b.String())
			}
			if name != "list" && f == FormatTable && !strings.Contains(b.String(), escaped+`\n`) {
				t.Errorf("%s: a cell of two lines: %q", name, b.String())
			}
		}
	}
}

// each is a result that writes one character by itself, in each way that a TextWriter has.
type each string

func (e each) WriteText(w TextWriter) {
	_, _ = w.Write([]byte(e))
	_, _ = fmt.Fprintf(w, "|%s|", string(e))
	_, _ = w.WriteString(string(e))
}
func (e each) TableHeaders() []string              { return []string{"A"} }
func (e each) TableRows(row func(cells ...string)) { row(string(e)) }

// A single character that a terminal takes for a command is escaped however it is written: each of
// C0 but LF and tab in text, DEL, and each of C1.
func TestControlsOfATerminal(t *testing.T) {
	for r := rune(0); r < 0xA0; r++ {
		if r >= ' ' && r < 0x7F || r == '\n' || r == '\t' {
			continue
		}
		want := strings.Trim(strconv.QuoteRune(r), "'")
		for f, n := range map[OutputFormat]int{FormatText: 3, FormatTable: 1} {
			var b strings.Builder
			if err := Write(&b, f, each(string(r))); err != nil {
				t.Fatal(err)
			}
			if strings.ContainsRune(b.String(), r) || strings.Count(b.String(), want) != n {
				t.Errorf("%U in %s: %q", r, f, b.String())
			}
		}
	}
}
