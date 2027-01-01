// SPDX-License-Identifier: MIT

package format

import (
	"errors"
	"io"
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

func (r oddResult) MarshalTextOutput() (string, error) { return "a " + string(r) + "\n\tb", nil }
func (r oddResult) TableHeaders() []string             { return []string{"A", "B"} }
func (r oddResult) TableRows() [][]string              { return [][]string{{"1", string(r) + "\n"}} }

// A string that a result did not escape is escaped when it is written, in every form.
func TestWritingEscapes(t *testing.T) {
	const odd = "x\x1b[2J\u202e\u009b"
	const escaped = `x\x1b[2J\u202e\u009b`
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
			if strings.ContainsAny(b.String(), "\x1b\u202e\u009b") || strings.Count(b.String(), escaped) != want {
				t.Errorf("%s %s: %q", name, f, b.String())
			}
			if name != "list" && f == FormatTable && !strings.Contains(b.String(), escaped+`\n`) {
				t.Errorf("%s: a cell of two lines: %q", name, b.String())
			}
		}
	}
}
