// SPDX-License-Identifier: MIT

package cmd

import (
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The examples of every --help are command lines that the tool takes: the command and its
// flags exist, their values can be held, and the arguments are as many as it wants. docsync
// looks at those in the documents.
func TestExamplesOfTheHelpParse(t *testing.T) {
	t.Parallel()
	words := regexp.MustCompile(`'[^']*'|"[^"]*"|[^\s'"]+`)
	n := 0
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for line := range strings.SplitSeq(strings.ReplaceAll(c.Example, "\\\n", " "), "\n") {
			line, _, _ = strings.Cut(strings.TrimSpace(line), " #")
			args := words.FindAllString(line, -1)
			if len(args) == 0 || args[0] == "#" {
				continue
			}
			if args[0] != "ethernetipctl" {
				t.Errorf("%s: an example that is no command: %q", c.CommandPath(), line)
				continue
			}
			n++
			for i, a := range args {
				if a == "|" || a == ">" {
					args = args[:i]
					break
				}
				args[i] = strings.Trim(a, `'"`)
			}
			cmd, rest, err := NewRootCmd().Find(args[1:])
			if err == nil {
				err = cmd.ParseFlags(rest)
			}
			if err == nil {
				err = cmd.ValidateArgs(cmd.Flags().Args())
			}
			if err == nil {
				err = cmd.ValidateRequiredFlags()
			}
			if err != nil {
				t.Errorf("%s: %q: %v", c.CommandPath(), line, err)
			}
		}
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(NewRootCmd())
	if n < 40 {
		t.Errorf("only %d examples", n)
	}
}
