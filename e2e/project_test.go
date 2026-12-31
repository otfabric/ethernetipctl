// SPDX-License-Identifier: MIT

//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The exit codes of the project commands, from the built binary.
func TestProjectExitCodes(t *testing.T) {
	const line, adapter = "../testdata/line.L5X", "../testdata/adapter.L5X"
	for _, tc := range []struct {
		args []string
		exit int
		has  string
	}{
		{[]string{"project", "inspect", line}, 0, `controller "Line1"`},
		{[]string{"project", "validate", adapter}, 0, "resolved"},
		{[]string{"project", "validate", line}, 1, "type-not-described"},
		{[]string{"project", "validate", "../testdata/garbage.eds"}, 3, "not an L5X file"},
		{[]string{"project", "compare", adapter, adapter}, 0, "COMPATIBLE: "},
		{[]string{"project", "compare", line, line}, 1, "INDETERMINATE: "},
		{[]string{"project", "compare", adapter, line}, 1, "INCOMPATIBLE: "},
		{[]string{"project", "compare", adapter}, 2, "nothing to compare with"},
	} {
		if out, code := run(t, tc.args...); code != tc.exit || !strings.Contains(out, tc.has) {
			t.Errorf("%v: exit %d, want %d\n%s", tc.args, code, tc.exit, out)
		}
	}
}

// A project against the simulated controller of the binary itself, over TCP: what the
// controller cannot tell is exit 1, and 0 once the caller answers for it.
func TestProjectCompareWithController(t *testing.T) {
	const line, adapter = "../testdata/line.L5X", "../testdata/adapter.L5X"
	_, addr := startAdapter(t, "--logix")
	for _, tc := range []struct {
		args []string
		exit int
		has  string
	}{
		{[]string{"identify", addr}, 0, "ListIdentity"},
		{[]string{"tag", "read", addr, "Count"}, 0, "Count"},
		{[]string{"project", "compare", adapter, "--controller", addr}, 1, "INDETERMINATE: "},
		{[]string{"project", "compare", adapter, "--controller", addr, "--accept", "constant,member-access"}, 0, "accepted by the caller, not verified"},
		{[]string{"project", "compare", line, "--controller", addr}, 1, "INCOMPATIBLE: "},
	} {
		if out, code := run(t, tc.args...); code != tc.exit || !strings.Contains(out, tc.has) {
			t.Errorf("%v: exit %d, want %d\n%s", tc.args, code, tc.exit, out)
		}
	}
}

func TestGenerateGoWritesAFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "tags.go")
	args := []string{"generate", "go", "--project", "../testdata/line.L5X", "--package", "line", "--output", out}
	if text, code := run(t, args...); code != 0 || !strings.Contains(text, "fingerprint l5x1:") {
		t.Fatalf("exit %d\n%s", code, text)
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "package line\n") {
		t.Fatalf("%v\n%s", err, b)
	}
	if text, code := run(t, args...); code != 3 || !strings.Contains(text, "--force") {
		t.Errorf("an existing file: exit %d\n%s", code, text)
	}
}
