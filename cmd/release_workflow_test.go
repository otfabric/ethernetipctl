// SPDX-License-Identifier: MIT

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// releaseWorkflow is what the tests read of release.yml.
type releaseWorkflow struct {
	On struct {
		Dispatch struct {
			Inputs struct {
				Bump struct {
					Type    string
					Options []string
				}
			}
		} `yaml:"workflow_dispatch"`
	}
	Defaults struct {
		Run struct{ Shell string }
	}
	Jobs map[string]struct {
		If              string
		Needs           string
		With            map[string]any
		ContinueOnError any `yaml:"continue-on-error"`
		Steps           []struct {
			If              string
			Run             string
			ContinueOnError any `yaml:"continue-on-error"`
		}
	}
}

func readReleaseWorkflow(t *testing.T) (w releaseWorkflow) {
	t.Helper()
	b, err := os.ReadFile("../.github/workflows/release.yml")
	must(t, err)
	must(t, yaml.Unmarshal(b, &w))
	return w
}

// A release is made of the present head of main: the first job fails for any other ref or commit,
// and when it cannot tell, and every other job needs it.
func TestReleaseIsOfTheHeadOfMain(t *testing.T) {
	w := readReleaseWorkflow(t)
	for name, job := range w.Jobs {
		first := name
		for n := 0; w.Jobs[first].Needs != "" && n < len(w.Jobs); n++ {
			first = w.Jobs[first].Needs
		}
		if first != "ref" || job.If != "" || job.ContinueOnError != nil {
			t.Errorf("job %s begins with %s, if %q, continue-on-error %v", name, first, job.If, job.ContinueOnError)
		}
	}
	steps := w.Jobs["ref"].Steps
	if len(steps) != 1 || steps[0].If != "" || steps[0].ContinueOnError != nil {
		t.Fatalf("the steps of ref: %+v", steps)
	}
	const head, old = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	for name, tc := range map[string]struct {
		ref, sha, gh string
		ok           bool
		says         string
	}{
		"the head":       {"refs/heads/main", head, "echo " + head, true, ""},
		"an old commit":  {"refs/heads/main", old, "echo " + head, false, "::error::this run is of " + old + ", and main is at " + head + " now"},
		"another branch": {"refs/heads/other", head, "echo " + head, false, "::error::a release is made from main, not from refs/heads/other"},
		"a tag":          {"refs/tags/v1.0.0", head, "echo " + head, false, "::error::a release is made from main, not from refs/tags/v1.0.0"},
		"no answer":      {"refs/heads/main", head, "exit 1", false, ""},
		"nothing in it":  {"refs/heads/main", head, "true", false, "::error::this run is of "},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			gh := "#!/bin/sh\n[ \"$*\" = 'api repos/o/r/git/ref/heads/main --jq .object.sha' ] || exit 9\n" + tc.gh + "\n"
			must(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(gh), 0o700))
			cmd := exec.CommandContext(t.Context(), "bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", steps[0].Run) // as the runner does
			cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "GITHUB_REPOSITORY=o/r", "GITHUB_REF=" + tc.ref, "GITHUB_SHA=" + tc.sha}
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.ok || !strings.Contains(string(out), tc.says) || tc.ok && len(out) != 0 {
				t.Errorf("%v: %s", err, out)
			}
		})
	}
}

// What is published under a version stays as it is: the release workflow only makes new versions,
// of main, and the workflow it calls is told not to replace a file of a release. Its steps have a
// shell in which a pipe fails with any of its commands.
func TestReleaseMakesOnlyNewVersions(t *testing.T) {
	w := readReleaseWorkflow(t)
	if in := w.On.Dispatch.Inputs.Bump; in.Type != "choice" || !slices.Equal(in.Options, []string{"patch", "minor", "major"}) {
		t.Errorf("bump is a %s of %v", in.Type, in.Options)
	}
	if w.Defaults.Run.Shell != "bash" {
		t.Errorf("the shell is %q", w.Defaults.Run.Shell)
	}
	with := w.Jobs["release-ethernetipctl-binary"].With
	if with["bump"] != "${{ inputs.bump }}" || with["replace-release-assets"] != false {
		t.Errorf("the release is made with %v", with)
	}
}
