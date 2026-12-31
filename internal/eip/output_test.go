// SPDX-License-Identifier: MIT

package eip

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/errs"
)

func contentOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// onlyFiles checks that a directory has these names and no temporary file.
func onlyFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	all, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(want) {
		t.Errorf("%v, want %v", all, want)
	}
	for i := range min(len(all), len(want)) {
		if all[i].Name() != want[i] {
			t.Errorf("%s, want %s", all[i].Name(), want[i])
		}
	}
}

// skipLinks skips a test on a machine that cannot make links (Windows wants a privilege
// for symbolic ones), or fails it with ETHERNETIPCTL_REQUIRE_LINKS=1, which CI sets.
func skipLinks(t *testing.T, err error) {
	t.Helper()
	if os.Getenv("ETHERNETIPCTL_REQUIRE_LINKS") == "1" {
		t.Fatalf("ETHERNETIPCTL_REQUIRE_LINKS=1: %v", err)
	}
	t.Skipf("no links here: %v (ETHERNETIPCTL_REQUIRE_LINKS=1 makes this a failure)", err)
}

// A file that is replaced is replaced by name: another name of it, by a hard or a symbolic
// link, keeps the old content.
func TestWriteFileReplacesTheNameOnly(t *testing.T) {
	dir := t.TempDir()
	project, hard, soft := filepath.Join(dir, "a.L5X"), filepath.Join(dir, "b.go"), filepath.Join(dir, "c.go")
	if err := os.WriteFile(project, []byte("project"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(project, hard); err != nil {
		skipLinks(t, err)
	}
	outs := []string{hard}
	if err := os.Symlink(project, soft); err == nil {
		outs = append(outs, soft)
	} else if os.Getenv("ETHERNETIPCTL_REQUIRE_LINKS") == "1" {
		t.Fatalf("ETHERNETIPCTL_REQUIRE_LINKS=1: %v", err)
	}
	for _, out := range outs {
		if !sameFile(project, out) {
			t.Errorf("%s is not seen to be the project", out)
		}
		if err := writeFile(out, []byte("code"), false); codeOf(err) != errs.CodeOutputFileCreateFailed || contentOf(t, out) != "project" {
			t.Errorf("%s without force: %v", out, err)
		}
		if err := writeFile(out, []byte("code"), true); err != nil {
			t.Fatal(err)
		}
		if contentOf(t, out) != "code" || contentOf(t, project) != "project" || sameFile(project, out) {
			t.Errorf("%s: %q, project %q", out, contentOf(t, out), contentOf(t, project))
		}
		if st, err := os.Stat(out); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", out, st.Mode(), err)
		}
	}
	names := []string{"a.L5X", "b.go", "c.go"}
	onlyFiles(t, dir, names[:1+len(outs)]...)
}

// Of several writers without force one wins, and what is there is its whole content.
func TestWriteFileOneWinner(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.go")
	var wins atomic.Int64
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			data := make([]byte, 64<<10)
			for j := range data {
				data[j] = 'a' + byte(i)
			}
			if err := writeFile(path, data, false); err == nil {
				wins.Add(1)
			} else if codeOf(err) != errs.CodeOutputFileCreateFailed {
				t.Errorf("%v", err)
			}
		})
	}
	wg.Wait()
	b := contentOf(t, path)
	if wins.Load() != 1 || len(b) != 64<<10 || b[0] != b[len(b)-1] {
		t.Errorf("%d writers won, %d octets", wins.Load(), len(b))
	}
	onlyFiles(t, dir, "out.go")
}

// What fails leaves what was there, and nothing else.
func TestWriteFileFails(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(filepath.Join(sub, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		if err := writeFile(sub, []byte("x"), force); codeOf(err) != errs.CodeOutputFileCreateFailed {
			t.Errorf("a directory, force %t: %v", force, err)
		}
		if err := writeFile(filepath.Join(dir, "no", "x"), []byte("x"), force); codeOf(err) != errs.CodeOutputFileCreateFailed {
			t.Errorf("no directory, force %t: %v", force, err)
		}
	}
	onlyFiles(t, dir, "sub")

	// The way for a file system without hard links keeps to the same rules.
	path := filepath.Join(dir, "x")
	if err := createFile(path, []byte("one")); err != nil || contentOf(t, path) != "one" {
		t.Errorf("%v", err)
	}
	if err := createFile(path, []byte("two")); codeOf(err) != errs.CodeOutputFileCreateFailed || contentOf(t, path) != "one" {
		t.Errorf("a name that exists: %v", err)
	}
	if err := createFile(filepath.Join(dir, "no", "x"), nil); codeOf(err) != errs.CodeOutputFileCreateFailed {
		t.Errorf("no directory: %v", err)
	}
	f, err := os.Open(path) // for reading: every write fails
	if err != nil {
		t.Fatal(err)
	}
	if err := fill(f, []byte("x")); codeOf(err) != errs.CodeOutputFileWriteFailed {
		t.Errorf("a write that fails: %v", err)
	}
}

// With --force, a symbolic link to a directory or to nothing is replaced as one to a file
// is, and what it leads to stays; one to a device is written through.
// On Windows a link to a directory is refused and stays, and one to a device is replaced.
func TestWriteFileLinks(t *testing.T) {
	windows, device := runtime.GOOS == "windows", os.DevNull
	if windows {
		device = `\\.\NUL` // "NUL" in a link is a file beside it, not the device
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "a-dir")
	if err := os.MkdirAll(filepath.Join(target, "kept"), 0o700); err != nil {
		t.Fatal(err)
	}
	toDir, toNothing, toDevice := filepath.Join(dir, "b"), filepath.Join(dir, "c"), filepath.Join(dir, "d")
	for link, to := range map[string]string{toDir: target, toNothing: filepath.Join(dir, "nothing"), toDevice: device} {
		if err := os.Symlink(to, link); err != nil {
			skipLinks(t, err)
		}
		if err := writeFile(link, []byte("x"), false); codeOf(err) != errs.CodeOutputFileCreateFailed {
			t.Errorf("%s without force: %v", to, err)
		}
		refused, through := windows && link == toDir, !windows && link == toDevice
		if err := writeFile(link, []byte("x"), true); refused != (err != nil) || refused && codeOf(err) != errs.CodeOutputFileCreateFailed {
			t.Errorf("%s: %v", to, err)
		}
		st, err := os.Lstat(link)
		if err != nil {
			t.Fatal(err)
		}
		if replaced := st.Mode().IsRegular(); replaced != (!refused && !through) {
			t.Errorf("a link to %s: %v", to, st.Mode())
		}
	}
	onlyFiles(t, dir, "a-dir", "b", "c", "d")
	onlyFiles(t, target, "kept")
}

// With --force, a device is written to and not replaced.
func TestWriteFileDevice(t *testing.T) {
	if err := writeFile(os.DevNull, []byte("x"), true); err != nil {
		t.Errorf("%s: %v", os.DevNull, err)
	}
	if st, err := os.Stat(os.DevNull); err != nil || st.Mode().IsRegular() {
		t.Errorf("%s was replaced: %v", os.DevNull, err)
	}
	if err := writeDevice(filepath.Join(t.TempDir(), "none"), nil); codeOf(err) != errs.CodeOutputFileCreateFailed {
		t.Errorf("no device: %v", err)
	}
}
