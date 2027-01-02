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
			Name            string
			Uses            string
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
			out, err := runStep(t, steps[0].Run, "gh", "[ \"$*\" = 'api repos/o/r/git/ref/heads/main --jq .object.sha' ] || exit 9\n"+tc.gh,
				"GITHUB_REPOSITORY=o/r", "GITHUB_REF="+tc.ref, "GITHUB_SHA="+tc.sha)
			if (err == nil) != tc.ok || !strings.Contains(out, tc.says) || tc.ok && out != "" {
				t.Errorf("%v: %s", err, out)
			}
		})
	}
}

// runStep runs the script of a step as the runner does, with a program of that name in the place of
// the real one.
func runStep(t *testing.T, script, program, does string, env ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, program), []byte("#!/bin/sh\n"+does+"\n"), 0o700))
	cmd := exec.CommandContext(t.Context(), "bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + dir + ":" + os.Getenv("PATH")}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The image is built and pushed only when the registry says that there is none of the version: any
// other failure of the question ends the job. What the tag has afterwards is this image.
func TestAPublishedImageIsNotReplaced(t *testing.T) {
	at := map[string]int{}
	steps := readReleaseWorkflow(t).Jobs["image"].Steps
	for i, s := range steps {
		if s.If != "" || s.ContinueOnError != nil {
			t.Errorf("step %d %s: if %q, continue-on-error %v", i, s.Name, s.If, s.ContinueOnError)
		}
		if s.Name != "" {
			at[s.Name] = i
		}
		if strings.HasPrefix(s.Uses, "docker/build-push-action@") && s.Name != "Build and push" {
			t.Errorf("step %d pushes too", i)
		}
	}
	look, push, after := at["The tag is not published yet"], at["Build and push"], at["The tag has this image"]
	if look == 0 || look > push || push > after {
		t.Fatalf("steps %d, %d and %d", look, push, after)
	}
	const question = `[ "$*" = "buildx imagetools inspect $IMAGE:$VERSION" ] || exit 9; `
	for name, tc := range map[string]struct {
		docker string
		ok     bool
		says   string
	}{
		"free":                       {`echo "ERROR: r.io/i:1.2.3: not found" >&2; exit 1`, true, ""},
		"free, after a warning":      {`printf 'WARN: x\nERROR: r.io/i:1.2.3: not found\n' >&2; exit 1`, true, ""},
		"published":                  {`echo "Name: r.io/i:1.2.3"`, false, "::error::r.io/i:1.2.3 exists; "},
		"no network":                 {`echo "ERROR: failed to do request: dial tcp: i/o timeout" >&2; exit 1`, false, "is not known"},
		"not allowed":                {`echo "ERROR: unexpected status: 403 Forbidden" >&2; exit 1`, false, "is not known"},
		"a token service, not found": {`echo "ERROR: failed to fetch oauth token: r.io/i:1.2.3: not found" >&2; exit 1`, false, "is not known"},
		"another image":              {`echo "ERROR: r.io/i:1.2.30: not found" >&2; exit 1`, false, "is not known"},
		"a failure after it":         {`printf 'ERROR: r.io/i:1.2.3: not found\nERROR: unauthorized\n' >&2; exit 1`, false, "is not known"},
		"nothing said":               {`exit 1`, false, "is not known"},
	} {
		out, err := runStep(t, steps[look].Run, "docker", question+tc.docker, "IMAGE=r.io/i", "VERSION=1.2.3")
		if (err == nil) != tc.ok || !strings.Contains(out, tc.says) {
			t.Errorf("%s: %v: %s", name, err, out)
		}
	}
	for name, tc := range map[string]struct {
		docker string
		ok     bool
	}{"this image": {"echo sha256:1", true}, "another image": {"echo sha256:2", false}, "no answer": {"exit 1", false}} {
		out, err := runStep(t, steps[after].Run, "docker", `[ "$*" = "buildx imagetools inspect --format {{.Manifest.Digest}} $IMAGE:$VERSION" ] || exit 9; `+tc.docker,
			"IMAGE=r.io/i", "VERSION=1.2.3", "DIGEST=sha256:1")
		if (err == nil) != tc.ok {
			t.Errorf("%s afterwards: %v: %s", name, err, out)
		}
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
