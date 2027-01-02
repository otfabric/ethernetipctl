// SPDX-License-Identifier: MIT

package eip

import (
	"io"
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

// A file that is replaced is replaced by name: another name of it, by a hard or a symbolic
// link, keeps the old content.
func TestWriteFileReplacesTheNameOnly(t *testing.T) {
	dir := t.TempDir()
	project, hard, soft := filepath.Join(dir, "a.L5X"), filepath.Join(dir, "b.go"), filepath.Join(dir, "c.go")
	if err := os.WriteFile(project, []byte("project"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(project, hard); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	outs := []string{hard}
	if err := os.Symlink(project, soft); err == nil {
		outs = append(outs, soft)
	}
	for _, out := range outs {
		if !sameFile(project, out) {
			t.Errorf("%s is not seen to be the project", out)
		}
		if err := writeFile(out, octets("code"), false); codeOf(err) != errs.CodeOutputFileCreateFailed || contentOf(t, out) != "project" {
			t.Errorf("%s without force: %v", out, err)
		}
		if err := writeFile(out, octets("code"), true); err != nil {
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
			if err := writeFile(path, octets(string(data)), false); err == nil {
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
		if err := writeFile(sub, octets("x"), force); codeOf(err) != errs.CodeOutputFileCreateFailed {
			t.Errorf("a directory, force %t: %v", force, err)
		}
		if err := writeFile(filepath.Join(dir, "no", "x"), octets("x"), force); codeOf(err) != errs.CodeOutputFileCreateFailed {
			t.Errorf("no directory, force %t: %v", force, err)
		}
	}
	onlyFiles(t, dir, "sub")

	// The way for a file system without hard links keeps to the same rules.
	path := filepath.Join(dir, "x")
	if err := createFile(path, octets("one")); err != nil || contentOf(t, path) != "one" {
		t.Errorf("%v", err)
	}
	if err := createFile(path, octets("two")); codeOf(err) != errs.CodeOutputFileCreateFailed || contentOf(t, path) != "one" {
		t.Errorf("a name that exists: %v", err)
	}
	if err := createFile(filepath.Join(dir, "no", "x"), nil); codeOf(err) != errs.CodeOutputFileCreateFailed {
		t.Errorf("no directory: %v", err)
	}
	f, err := os.Open(path) // for reading: every write fails
	if err != nil {
		t.Fatal(err)
	}
	if err := fill(f, octets("x")); codeOf(err) != errs.CodeOutputFileWriteFailed {
		t.Errorf("a write that fails: %v", err)
	}
}

// With --force, a symbolic link to a directory or to nothing is replaced as one to a file
// is, and what it leads to stays; one to a device is written through.
func TestWriteFileLinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "a-dir")
	if err := os.MkdirAll(filepath.Join(target, "kept"), 0o700); err != nil {
		t.Fatal(err)
	}
	toDir, toNothing, toDevice := filepath.Join(dir, "b"), filepath.Join(dir, "c"), filepath.Join(dir, "d")
	for link, to := range map[string]string{toDir: target, toNothing: filepath.Join(dir, "nothing"), toDevice: os.DevNull} {
		if err := os.Symlink(to, link); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
		if err := writeFile(link, octets("x"), false); codeOf(err) != errs.CodeOutputFileCreateFailed {
			t.Errorf("%s without force: %v", to, err)
		}
		if err := writeFile(link, octets("x"), true); err != nil {
			t.Errorf("%s: %v", to, err)
		}
		st, err := os.Lstat(link)
		if err != nil {
			t.Fatal(err)
		}
		if replaced := st.Mode().IsRegular(); replaced != (link != toDevice) {
			t.Errorf("a link to %s: %v", to, st.Mode())
		}
	}
	onlyFiles(t, dir, "a-dir", "b", "c", "d")
	onlyFiles(t, target, "kept")
}

// With --force, a device is written to and not replaced.
func TestWriteFileDevice(t *testing.T) {
	if err := writeFile(os.DevNull, octets("x"), true); err != nil {
		t.Errorf("%s: %v", os.DevNull, err)
	}
	if st, err := os.Stat(os.DevNull); err != nil || st.Mode().IsRegular() {
		t.Errorf("%s was replaced: %v", os.DevNull, err)
	}
	if err := writeDevice(filepath.Join(t.TempDir(), "none"), nil); codeOf(err) != errs.CodeOutputFileCreateFailed {
		t.Errorf("no device: %v", err)
	}
}

func octets(s string) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := io.WriteString(w, s)
		return err
	}
}
