// SPDX-License-Identifier: MIT

package cmd

import (
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// What is published under a version stays as it is: the release workflow only makes new versions,
// of main, and the workflow it calls is told not to replace a file of a release. Its steps have a
// shell in which a pipe fails with any of its commands.
func TestReleaseMakesOnlyNewVersions(t *testing.T) {
	b, err := os.ReadFile("../.github/workflows/release.yml")
	must(t, err)
	var w struct {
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
			With map[string]any
		}
	}
	must(t, yaml.Unmarshal(b, &w))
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
