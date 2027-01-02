// SPDX-License-Identifier: MIT

//go:build e2e && unix

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// halting relays the connections of a client to addr, and keeps back every message of the
// client after the first n of a connection. It closes the channel when it keeps one back.
func halting(t *testing.T, addr string, n int) (string, <-chan struct{}) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	halted := make(chan struct{})
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		d, err := net.Dial("tcp", addr)
		if err != nil {
			return
		}
		defer func() { _ = d.Close() }()
		go func() { _, _ = io.Copy(c, d) }()
		for i := 0; ; i++ {
			h := make([]byte, 24)
			if _, err := io.ReadFull(c, h); err != nil {
				return
			}
			b := make([]byte, int(h[2])|int(h[3])<<8)
			if _, err := io.ReadFull(c, b); err != nil {
				return
			}
			if i == n {
				close(halted)
			}
			if i < n {
				_, _ = d.Write(append(h, b...))
			}
		}
	}()
	return l.Addr().String(), halted
}

// A signal during `snapshot take` ends it with 130 and leaves no file, whatever it had read
// by then, and a file that --force was to replace stays as it was.
func TestSignalSnapshotTake(t *testing.T) {
	_, addr := startAdapter(t, "--logix")
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		for _, answered := range []int{0, 1, 3, 4} {
			t.Run(fmt.Sprintf("%v after %d", sig, answered), func(t *testing.T) {
				relay, halted := halting(t, addr, answered)
				dir := t.TempDir()
				file := filepath.Join(dir, "a.json")
				args := []string{"snapshot", "take", relay, "Count", "Speed", "--output", file, "--timeout", "60s", "--format", "json"}
				if answered == 4 {
					if err := os.WriteFile(file, []byte("before"), 0o600); err != nil {
						t.Fatal(err)
					}
					args = append(args, "--force")
				}
				p := start(t, args...)
				select {
				case <-halted:
				case <-p.done:
					t.Fatalf("it ended by itself\n%s%s", p.out(), p.errOut())
				case <-time.After(20 * time.Second):
					t.Fatal("no request")
				}
				if code := p.signal(t, sig); code != 130 {
					t.Errorf("exit %d, want 130\n%s", code, p.errOut())
				}
				var env struct{ Error struct{ Kind string } }
				if err := json.Unmarshal([]byte(p.out()), &env); err != nil || env.Error.Kind != "interrupted" {
					t.Errorf("stdout (%v):\n%s", err, p.out())
				}
				es, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				if answered != 4 {
					if len(es) != 0 {
						t.Errorf("left: %v", es)
					}
				} else if b, err := os.ReadFile(file); err != nil || string(b) != "before" || len(es) != 1 {
					t.Errorf("left: %v, %q, %v", es, b, err)
				}
			})
		}
	}
}

// An output that stops taking data is output_file_write_failed, exit 10: a pipe whose
// reader leaves, with more to write than a pipe holds.
func TestOutputWriteFails(t *testing.T) {
	dir := t.TempDir()
	eds, err := os.ReadFile("../testdata/otfabric_adapter.eds")
	if err != nil {
		t.Fatal(err)
	}
	var more strings.Builder
	for i := 1000; i < 4000; i++ {
		_, _ = fmt.Fprintf(&more, "        Assem%d = \"Assembly of number %d\", \"20 04 25 %02X %02X\", 4, 0x0000, ,,\n                32, ;\n", i, i, i&0xFF, i>>8)
	}
	large := filepath.Join(dir, "large.eds")
	if err := os.WriteFile(large, bytes.Replace(eds, []byte("\n[Connection Manager]"), []byte(more.String()+"\n[Connection Manager]"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	p := start(t, "eds", "codegen", large, "--output", pipe, "--force", "--format", "json")
	opened := make(chan error, 1)
	go func() {
		r, err := os.Open(pipe)
		if err == nil {
			_, err = io.ReadFull(r, make([]byte, 16))
			_ = r.Close()
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("nobody wrote\n%s%s", p.out(), p.errOut())
	}
	<-p.done
	_ = p.cmd.Wait()
	var env struct{ Error struct{ Kind, Code string } }
	if err := json.Unmarshal([]byte(p.out()), &env); err != nil || p.cmd.ProcessState.ExitCode() != 10 || env.Error.Kind != "output" || env.Error.Code != "output_file_write_failed" {
		t.Errorf("%v, %v\n%s%s", p.cmd.ProcessState, err, p.out(), p.errOut())
	}
}

// forward-close closes what forward-open --keep left open, and needs --yes, as
// forward-open with configuration data and io with output data do: without it nothing is sent.
func TestConnectionNeedsYes(t *testing.T) {
	_, addr := startAdapter(t)
	triad := []string{addr, "--config", "151", "--output", "152", "--input", "100", "--connection-serial", "5", "--originator-serial", "6"}
	open := append([]string{"forward-open", "--input-size", "32", "--rpi", "1s", "--timeout-multiplier", "4", "--keep"}, triad...)
	if out, code := run(t, open...); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	closing := append([]string{"forward-close"}, triad...)
	if out, code := run(t, closing...); code != 2 || !strings.Contains(out, "--yes") {
		t.Errorf("forward-close without --yes: exit %d\n%s", code, out)
	}
	if out, code := run(t, append(closing, "--yes")...); code != 0 {
		t.Errorf("forward-close: exit %d\n%s", code, out)
	}
	data := strings.Repeat("00", 10)
	nobody := "127.0.0.1:1" // a connection to it would be exit 4
	for _, args := range [][]string{
		{"forward-open", nobody, "--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "10ms", "--config-data", data},
		{"io", nobody, "--config", "151", "--output", "150", "--input", "100", "--output-size", "32", "--input-size", "32", "--rpi", "10ms", "--output-data", strings.Repeat("00", 32)},
	} {
		if out, code := run(t, args...); code != 2 || !strings.Contains(out, "--yes") {
			t.Errorf("%v without --yes: exit %d\n%s", args, code, out)
		}
	}
}

// A model without a finding is exit 0 of adapter --check.
func TestAdapterCheckWithoutFindings(t *testing.T) {
	out, err := exec.Command(os.Getenv("ETHERNETIPCTL_E2E_BIN"), "adapter", "--project", "../testdata/adapter.L5X", "--allow-client", "127.0.0.1", "--check").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
