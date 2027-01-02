// SPDX-License-Identifier: MIT

package cmd

import (
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// shellWords splits the first command of a line of sh into its words. It knows quotes,
// backslashes and comments, and no expansion.
func shellWords(line string) []string {
	var words []string
	var word strings.Builder
	var quote rune
	in, escaped := false, false
	end := func() {
		if in {
			words = append(words, word.String())
		}
		word.Reset()
		in = false
	}
	for _, r := range line {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			in, escaped = true, true
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t':
			end()
		case r == '#' && !in || strings.ContainsRune("|;&>", r):
			end()
			return words
		default:
			word.WriteRune(r)
			in = true
		}
	}
	end()
	return words
}

// commandLines are the lines of text that run ethernetipctl, without the name.
func commandLines(text string) [][]string {
	var out [][]string
	for line := range strings.Lines(strings.ReplaceAll(text, "\\\n", " ")) {
		line = strings.TrimPrefix(strings.TrimSpace(line), "$ ")
		if words := shellWords(line); len(words) > 1 && words[0] == "ethernetipctl" {
			out = append(out, words[1:])
		}
	}
	return out
}

// notHere matches what looks like a command line and is a placeholder or an output, or
// needs a file or a network interface of its reader.
var notHere = regexp.MustCompile(`^(<command|\d+\.\d+\.\d+ )| --project line1\.L5X | --multicast-interface `)

// Every command line in a code block of the documents, and in the help, is one that the tool
// takes: the command, its arguments, flags and values, and --yes where it changes a device.
// Those with a device run against an address that nothing listens on, so that all that is
// checked before a connection is checked.
func TestDocumentedCommandLines(t *testing.T) {
	busy(t)
	lines := map[string][][]string{}
	files := []string{"README.md", "SECURITY.md", "LIMITATIONS.md", "TESTING.md"}
	for _, dir := range []string{"docs", "docs/guides"} {
		more, err := filepath.Glob(filepath.Join("..", dir, "*.md"))
		must(t, err)
		for _, f := range more {
			rel, err := filepath.Rel("..", f)
			must(t, err)
			files = append(files, filepath.ToSlash(rel))
		}
	}
	fence := regexp.MustCompile("(?ms)^```[a-z]*\n(.*?)^```")
	for _, f := range files {
		for _, block := range fence.FindAllStringSubmatch(document(t, f), -1) {
			if !strings.Contains(block[1], "$ echo $?") { // one that is there for its error
				lines[f] = append(lines[f], commandLines(block[1])...)
			}
		}
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		lines["the help of "+c.CommandPath()] = commandLines(c.Example)
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(NewRootCmd())

	address := regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+(:\d+)?$`)
	nobody := closedPort(t)
	parsed, ran := 0, 0
	for from, all := range lines {
		for _, args := range all {
			if notHere.MatchString(strings.Join(args, " ")) {
				continue
			}
			root := NewRootCmd()
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			c, rest, err := root.Find(args)
			if err == nil {
				err = c.ParseFlags(rest)
			}
			if err == nil {
				err = c.ValidateArgs(c.Flags().Args())
			}
			if err != nil {
				t.Errorf("%s: %q: %v", from, args, err)
				continue
			}
			parsed++
			at := slices.IndexFunc(args, address.MatchString)
			if at < 0 || c.Name() == "discover" || c.Name() == "adapter" || c.Name() == "compare" {
				continue // no device, or also a file that is not here
			}
			args = slices.Clone(args)
			args[at] = nobody
			if r := run(t, args...); r.code == 2 || r.code == 3 {
				t.Errorf("%s: %q: exit %d: %s%s", from, args, r.code, r.stdout, r.stderr)
			}
			ran++
		}
	}
	if parsed < 150 || ran < 80 {
		t.Errorf("only %d lines, %d of them against a device", parsed, ran)
	}
}
