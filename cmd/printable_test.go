// SPDX-License-Identifier: MIT

package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// unprintableIn adds what the output of a command has that does not print to the errors of t.
func unprintableIn(t *testing.T, r result, args []string) {
	t.Helper()
	for name, s := range map[string]string{"stdout": r.stdout, "stderr": r.stderr} {
		if name == "stdout" && args[0] == "eds" && args[1] == "codegen" {
			continue // the source that go-ethernetip writes
		}
		// U+FFFD stands for an octet that is not UTF-8, and prints.
		if got := unprintable(strings.ReplaceAll(s, "\uFFFD", "?")); len(got) > 0 {
			t.Errorf("%v: %s has %v:\n%.300q", args, name, got, s)
		}
	}
}

// Whatever a file holds, no character that does not print reaches the terminal: in a result,
// in an error or in the causes of one, in each format.
func TestFilesStayPrintable(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		file string
		args func(p string) [][]string
	}{
		{adapterEDS, func(p string) [][]string {
			return [][]string{{"eds", "inspect", p}, {"eds", "validate", p}, {"eds", "codegen", p}}
		}},
		{lineL5X, func(p string) [][]string {
			return [][]string{{"project", "inspect", p}, {"project", "validate", p}, {"project", "compare", p, lineL5X},
				{"generate", "go", "--project", p}, {"adapter", "--project", p, "--check", "--allow-any-client"}}
		}},
		{beforeJSON, func(p string) [][]string {
			return [][]string{{"snapshot", "inspect", p}, {"snapshot", "compare", p, beforeJSON}}
		}},
		{"../testdata/scenario.yaml", func(p string) [][]string {
			return [][]string{{"adapter", "--project", lineL5X, "--scenario", p, "--check", "--allow-any-client"}}
		}},
		{"../testdata/adapter.yaml", func(p string) [][]string {
			return [][]string{{"adapter", "--config", p, "--listen", "127.0.0.1:0", "--io-address", "127.0.0.1:0", "--duration", "1ms"}}
		}},
	} {
		b, err := os.ReadFile(c.file)
		must(t, err)
		p := filepath.Join(dir, "x"+filepath.Ext(c.file))
		for i := 0; i < len(b); i += max(1, len(b)/6) {
			for _, ins := range []string{"\x1b[2J", "\u009b2J", `\e[2J`, `\u009b2J`, "&#x9b;", "\u202e\u2028", "\x7f\xff"} {
				must(t, os.WriteFile(p, []byte(string(b[:i])+ins+string(b[i:])), 0o600))
				for _, args := range c.args(p) {
					for _, f := range []string{"text", "json", "table"} {
						args := append(args, "--debug", "--format", f)
						unprintableIn(t, run(t, args...), args)
					}
				}
			}
		}
	}
}

// The names of a file that are refused are in the error, escaped.
func TestNamesInErrorsAreEscaped(t *testing.T) {
	const esc = `\x1b[2J`
	model := filepath.Join(t.TempDir(), "m.yaml")
	for text, want := range map[string]string{
		`identity: {vendor_id: 1, product_code: 1, revision: "1.1", serial_number: 1, product_name: x}` + "\n" +
			`logix: {tags: [{name: "a\e[2J", type: DINT, access: no}]}`: "tag a" + esc,
		`"a\e[2J": 1`: "field a" + esc,
	} {
		must(t, os.WriteFile(model, []byte(text), 0o600))
		run(t, "adapter", "--config", model, "--listen", "127.0.0.1:0", "--debug").want(t, 3).errHas(t, "error: ", "cause: ", want)
	}
	before, err := os.ReadFile(beforeJSON)
	must(t, err)
	p := filepath.Join(t.TempDir(), "s.json")
	must(t, os.WriteFile(p, []byte(strings.Replace(string(before), `"controller"`, `"con\u001b[2Jtroller"`, 1)), 0o600))
	r := run(t, "snapshot", "inspect", p).want(t, 3).errHas(t, esc)
	unprintableIn(t, r, []string{"snapshot", "inspect"})
}

// JSON has the characters that do not print as \uXXXX, and its strings keep them.
func TestJSONIsPrintable(t *testing.T) {
	const name = "a\u007f\u009b\u202e\U000e0001b"
	r := run(t, "eds", "inspect", "no"+name, "--format", "json").want(t, 3).has(t, `no`+"a"+`\u007f\u009b\u202e\udb40\udc01b`)
	unprintableIn(t, r, []string{"eds", "inspect"})
	var env struct{ Error struct{ Message string } }
	must(t, json.Unmarshal([]byte(r.stdout), &env))
	if !strings.Contains(env.Error.Message, name) {
		t.Errorf("message %q", env.Error.Message)
	}
}
