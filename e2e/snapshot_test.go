// SPDX-License-Identifier: MIT

//go:build e2e && !windows

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The exit codes of the snapshot commands, from the built binary.
func TestSnapshotExitCodes(t *testing.T) {
	const before, after = "../testdata/snapshot.json", "../testdata/snapshot-after.json"
	for _, tc := range []struct {
		args []string
		exit int
		has  string
	}{
		{[]string{"snapshot", "inspect", before}, 0, "tag"},
		{[]string{"snapshot", "inspect", "../testdata/garbage.eds"}, 3, ""},
		// It has a tag that the controller did not list: nothing shows that it is the same.
		{[]string{"snapshot", "compare", before, before}, 1, "indeterminate"},
		{[]string{"snapshot", "compare", before, after}, 1, "changed"},
		{[]string{"snapshot", "compare", before}, 2, ""},
	} {
		if out, code := run(t, tc.args...); code != tc.exit || !strings.Contains(out, tc.has) {
			t.Errorf("%v: exit %d, want %d\n%s", tc.args, code, tc.exit, out)
		}
	}
}

// A snapshot of the adapter of the same binary: the file, its protection, and nothing
// left of one that failed.
func TestSnapshotFile(t *testing.T) {
	_, addr := startAdapter(t, "--logix")
	dir := t.TempDir()
	file := filepath.Join(dir, "a.json")
	take := []string{"snapshot", "take", addr, "Count", "--output", file}
	if out, code := run(t, take...); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	first, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, take...); code != 3 || !strings.Contains(out, "--force") {
		t.Errorf("an existing file: exit %d\n%s", code, out)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != string(first) {
		t.Errorf("the file changed: %v", err)
	}
	if out, code := run(t, append(take, "--force")...); code != 0 {
		t.Errorf("--force: exit %d\n%s", code, out)
	}
	if out, code := run(t, "snapshot", "compare", file, "--controller", addr); code != 0 {
		t.Errorf("compare: exit %d\n%s", code, out)
	}
	if es, err := os.ReadDir(dir); err != nil || len(es) != 1 {
		t.Errorf("%v %v: more than the snapshot", es, err)
	}
}

// Ctrl-C ends a watch normally, after whole records.
func TestSignalTagWatch(t *testing.T) {
	_, addr := startAdapter(t, "--logix")
	p := start(t, "tag", "watch", addr, "Count", "--interval", "100ms", "--format", "json")
	p.waitLine(t, `"round":2`)
	if code := p.signal(t, os.Interrupt); code != 0 {
		t.Errorf("exit %d\n%s", code, p.errOut())
	}
	jsonLines(t, p.out())
}
