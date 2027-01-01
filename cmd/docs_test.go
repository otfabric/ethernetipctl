// SPDX-License-Identifier: MIT

package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func document(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The guides are for the library of go.mod, whose API their code uses, and for an image
// that is one of the two newest versions of RELEASE.md: the newest one is not published
// while its pull request is open.
func TestDocumentedVersions(t *testing.T) {
	mod := regexp.MustCompile(`github\.com/otfabric/go-ethernetip (v[0-9.]+)`).FindStringSubmatch(document(t, "go.mod"))
	if mod == nil {
		t.Fatal("go.mod does not name go-ethernetip")
	}
	var newest []string
	for _, m := range regexp.MustCompile(`(?m)^## v([0-9.]+)$`).FindAllStringSubmatch(document(t, "RELEASE.md"), 2) {
		newest = append(newest, m[1])
	}
	guides, err := filepath.Glob("../docs/guides/*.md")
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{"docs/adapter-config.md"}
	for _, g := range guides {
		paths = append(paths, strings.TrimPrefix(filepath.ToSlash(g), "../"))
	}
	library := regexp.MustCompile(`go-ethernetip[@ ](v[0-9]+\.[0-9]+\.[0-9]+)`)
	image := regexp.MustCompile(`ghcr\.io/otfabric/ethernetipctl:([0-9]+\.[0-9]+\.[0-9]+)`)
	libraries, images := 0, map[string]bool{}
	for _, p := range paths {
		text := document(t, p)
		for _, m := range library.FindAllStringSubmatch(text, -1) {
			libraries++
			if m[1] != mod[1] {
				t.Errorf("%s is for go-ethernetip %s, go.mod has %s", p, m[1], mod[1])
			}
		}
		for _, m := range image.FindAllStringSubmatch(text, -1) {
			images[m[1]] = true
			if !slices.Contains(newest, m[1]) {
				t.Errorf("%s uses the image %s, the newest versions are %v", p, m[1], newest)
			}
		}
	}
	if libraries == 0 || len(images) != 1 {
		t.Errorf("the library is named %d times, and the images are %v", libraries, images)
	}
}

// The list of commands at the head of docs/commands.md is that of the tool.
func TestDocumentedCommands(t *testing.T) {
	_, line, ok := strings.Cut(document(t, "docs/commands.md"), "\nSubcommands: ")
	line, _, _ = strings.Cut(line, "\n")
	if !ok {
		t.Fatal("docs/commands.md has no list of commands")
	}
	stdout := run(t, "--help").stdout
	_, list, _ := strings.Cut(stdout, "Available Commands:\n")
	list, _, _ = strings.Cut(list, "\n\n")
	var want []string
	for l := range strings.Lines(list) {
		want = append(want, "`"+strings.Fields(l)[0]+"`")
	}
	if len(want) < 20 || line != strings.Join(want, ", ") {
		t.Errorf("docs/commands.md has %s\nthe tool %s", line, strings.Join(want, ", "))
	}
}

// flagRows are the rows of docs/commands.md for the flags of cmd's own, from its help.
func flagRows(cmd *cobra.Command) string {
	var b strings.Builder
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		name, usage := pflag.UnquoteUsage(f)
		if name != "" {
			name = " " + name
		}
		short := ""
		if f.Shorthand != "" {
			short = "`-" + f.Shorthand + "`"
		}
		// What the help has after the description: the default.
		one := pflag.NewFlagSet("", pflag.ContinueOnError)
		one.AddFlag(f)
		_, rest, _ := strings.Cut(one.FlagUsages(), usage)
		usage += strings.TrimRight(rest, "\n")
		b.WriteString("| `--" + f.Name + name + "` | " + short + " | " + strings.ReplaceAll(usage, "|", `\|`) + " |\n")
	})
	return b.String()
}

// Each command of docs/commands.md has the usage line and the flags of its help: go test
// ./cmd -run DocumentedFlags -update writes them.
func TestDocumentedFlags(t *testing.T) {
	text := document(t, "docs/commands.md")
	now := text
	const head = "| Flag | Short | Meaning |\n|---|---|---|\n"
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, s := range c.Commands() {
			walk(s)
		}
		title := "\n## `" + c.CommandPath() + "`"
		at := strings.Index(now, title)
		if at < 0 {
			if c.Name() != "help" {
				t.Errorf("no section %s", title)
			}
			return
		}
		rest := now[at+len(title):]
		section, after, more := strings.Cut(rest, "\n## ")
		if more {
			after = "\n## " + after
		}
		want := section
		if c.HasParent() {
			want = regexp.MustCompile("(?m)^Usage: .*$").ReplaceAllLiteralString(section, "Usage: `"+c.UseLine()+"`")
		}
		if i := strings.Index(want, head); i >= 0 {
			end := i + len(head)
			for strings.HasPrefix(want[end:], "| ") {
				end += strings.Index(want[end:], "\n") + 1
			}
			want = want[:i+len(head)] + flagRows(c) + want[end:]
		} else if flagRows(c) != "" {
			t.Errorf("%s has no table of flags", title)
		}
		if want != section {
			now = now[:at+len(title)] + want + after
			if !*update {
				t.Errorf("%s is not that of --help:%s", title, want)
			}
		}
	}
	walk(NewRootCmd())
	if *update && now != text {
		must(t, os.WriteFile("../docs/commands.md", []byte(now), 0o600))
	}
}
