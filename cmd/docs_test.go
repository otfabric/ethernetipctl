// SPDX-License-Identifier: MIT

package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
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
