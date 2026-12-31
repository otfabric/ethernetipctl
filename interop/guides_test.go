//go:build interop

// SPDX-License-Identifier: MIT

package interop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// block is a fenced block of a guide.
type block struct{ lang, text string }

func blocks(t *testing.T, path string) []block {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []block
	in := false
	for line := range strings.Lines(string(b)) {
		switch lang, fence := strings.CutPrefix(line, "```"); {
		case fence && !in:
			out, in = append(out, block{lang: strings.TrimSpace(lang)}), true
		case fence:
			in = false
		case in:
			out[len(out)-1].text += line
		}
	}
	return out
}

// TestGuides runs the commands of docs/guides as they are written there, each guide in a
// directory with the project alone: every bash block succeeds, and prints the lines of the
// text block after it, in that order. The simulated controller is the published image that
// the guides name. The tool is built from this checkout, or is ETHERNETIPCTL_GUIDES_TOOL.
//
// The guides use the port 44818 of this computer and a container with the name plc.
func TestGuides(t *testing.T) {
	if out, err := docker("ps", "-aq", "--filter", "name=^plc$"); err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf("a container with the name plc is there already, and the guides would remove it: %s %v", out, err)
	}
	bin := t.TempDir()
	tool := filepath.Join(bin, "ethernetipctl")
	if use := os.Getenv("ETHERNETIPCTL_GUIDES_TOOL"); use != "" {
		if err := os.Symlink(use, tool); err != nil {
			t.Fatal(err)
		}
	} else if out, err := exec.Command("go", "build", "-o", tool, "..").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	project, err := os.ReadFile("../docs/guides/plant.L5X")
	if err != nil {
		t.Fatal(err)
	}
	guides, err := filepath.Glob("../docs/guides/*.md")
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, path := range guides {
		if filepath.Base(path) == "README.md" {
			continue // it installs the tool from the network
		}
		ran++
		t.Run(filepath.Base(path), func(t *testing.T) {
			dir := t.TempDir()
			// The user of the container is another one than ours.
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "plant.L5X"), project, 0o644); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = docker("rm", "-f", "plc") })
			bs := blocks(t, path)
			for i, b := range bs {
				if b.lang != "bash" {
					continue
				}
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
				cmd := exec.CommandContext(ctx, "bash", "-eu", "-c", b.text)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "GOWORK=off", "GOFLAGS=")
				out, err := cmd.CombinedOutput()
				cancel()
				if err != nil {
					t.Fatalf("%v\n%s\n%s", err, b.text, out)
				}
				if i+1 == len(bs) || bs[i+1].lang != "text" {
					continue
				}
				got := strings.Split(string(out), "\n")
				for line := range strings.Lines(bs[i+1].text) {
					want := strings.TrimSpace(line)
					at := slices.IndexFunc(got, func(l string) bool {
						// A line of the guide leaves out what differs from run to run, but a
						// number alone is all of its line.
						return strings.Contains(l, want) && (len(want) > 3 || strings.TrimSpace(l) == want)
					})
					if at < 0 {
						t.Fatalf("%s\ndoes not print %q (or not in that order), but\n%s", b.text, want, out)
					}
					got = got[at+1:]
				}
			}
		})
	}
	if ran != 3 {
		t.Errorf("%d guides", ran)
	}
}
