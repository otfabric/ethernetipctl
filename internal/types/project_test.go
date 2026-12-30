// SPDX-License-Identifier: MIT

package types

import "testing"

// The tag list of a controller as a whole has no name, and is told in words.
func TestProjectNameText(t *testing.T) {
	for want, n := range map[string]ProjectName{
		"controller (its tag list)": {Kind: "controller"},
		`tag Pump\x1b`:              {Kind: "tag", Name: "Pump\x1b"},
	} {
		if got := n.text(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
