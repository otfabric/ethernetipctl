// SPDX-License-Identifier: MIT

//go:build e2e && unix

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ends waits for a process that runs without a reader of its output.
func ends(t *testing.T, cmd *exec.Cmd, within time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(within):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("%.80q did not end within %v", cmd.Args, within)
	}
}

// A watch whose output nobody reads ends by a signal and by --duration.
func TestTagWatchWithoutReader(t *testing.T) {
	_, addr := startAdapter(t, "--logix")
	for name, duration := range map[string]string{"signal": "0", "duration": "1500ms"} {
		t.Run(name, func(t *testing.T) {
			args := []string{"tag", "watch", addr, "--interval", "100ms", "--format", "json", "--duration", duration}
			for range 100 {
				args = append(args, "Motors[0].Name") // 100 of them fill a pipe in a few rounds
			}
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			var stderr bytes.Buffer
			cmd := exec.Command(os.Getenv("ETHERNETIPCTL_E2E_BIN"), args...)
			cmd.Stdout, cmd.Stderr = w, &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			_ = w.Close()
			if name == "signal" {
				time.Sleep(1500 * time.Millisecond)
				_ = cmd.Process.Signal(syscall.SIGTERM)
			}
			ends(t, cmd, 20*time.Second)
			if code := cmd.ProcessState.ExitCode(); code != 10 || !strings.Contains(stderr.String(), "did not take a record") {
				t.Errorf("exit %d: %s", code, stderr.String())
			}
		})
	}
}

// A process that stood still across the end of --duration begins no round afterwards.
func TestTagWatchHaltAcrossTheEnd(t *testing.T) {
	_, addr := startAdapter(t, "--logix")
	p := start(t, "tag", "watch", addr, "Count", "--interval", "500ms", "--duration", "2s", "--format", "json")
	p.waitLine(t, `"round":1,`)
	if err := p.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	if err := p.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the watch goes on")
	}
	if err := p.cmd.Wait(); err != nil {
		t.Errorf("%v: %s", err, p.errOut())
	}
	var first time.Time
	for i, l := range strings.Split(strings.TrimSpace(p.out()), "\n") {
		var r struct {
			StartedAt time.Time `json:"started_at"`
		}
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = r.StartedAt
		}
		if d := r.StartedAt.Sub(first); d >= 2*time.Second {
			t.Errorf("a round began %v after the first: %s", d, l)
		}
	}
}

// A second signal ends a command that waits for what no signal interrupts.
func TestSecondSignalEndsTheProcess(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nobody-writes.json")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Getenv("ETHERNETIPCTL_E2E_BIN"), "snapshot", "inspect", p)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	defer close(ended)
	go func() {
		for {
			select {
			case <-ended:
				return
			case <-time.After(300 * time.Millisecond):
				_ = cmd.Process.Signal(os.Interrupt)
			}
		}
	}()
	ends(t, cmd, 20*time.Second)
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || !st.Signaled() || st.Signal() != syscall.SIGINT {
		t.Errorf("%v, want the end by SIGINT", cmd.ProcessState)
	}
}

// ioFlags are those of an I/O connection with outputs, which times out only 5 s after the
// last packet.
func ioFlags(addr string, more ...string) []string {
	return append([]string{"io", addr, "--config", "151", "--output", "150", "--input", "100", "--output-size", "32", "--input-size", "32", "--yes",
		"--rpi", "10ms", "--timeout-multiplier", "7", "--io-address", "127.0.0.1:0", "--format", "json"}, more...)
}

// closedInOrder waits until the adapter says that a connection was closed, and fails when it
// was not by its originator: a connection that was left alone times out.
func closedInOrder(t *testing.T, a *proc) {
	t.Helper()
	var ev struct {
		Detail string `json:"detail"`
	}
	if l := a.waitLine(t, `"connection-closed"`); json.Unmarshal([]byte(l), &ev) != nil || ev.Detail != "" {
		t.Errorf("the connection was not closed by Forward_Close: %s", l)
	}
}

// io whose output nobody reads ends by a signal and by --duration, and lets go of the
// outputs.
func TestIOWithoutReader(t *testing.T) {
	for name, duration := range map[string]string{"signal": "0", "duration": "1s"} {
		t.Run(name, func(t *testing.T) {
			a, addr := startAdapter(t)
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			// The pipe is full before the first sample.
			_ = w.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
			if _, err := w.Write(make([]byte, 1<<20)); !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("filling the pipe: %v", err)
			}
			var stderr bytes.Buffer
			cmd := exec.Command(os.Getenv("ETHERNETIPCTL_E2E_BIN"), ioFlags(addr, "--duration", duration)...)
			cmd.Stdout, cmd.Stderr = w, &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			_ = w.Close()
			a.waitLine(t, `"connection-opened"`)
			if name == "signal" {
				time.Sleep(500 * time.Millisecond)
				_ = cmd.Process.Signal(syscall.SIGTERM)
			}
			ends(t, cmd, 20*time.Second)
			if code := cmd.ProcessState.ExitCode(); code != 10 || !strings.Contains(stderr.String(), "did not take a record") {
				t.Errorf("exit %d: %s", code, stderr.String())
			}
			closedInOrder(t, a)
		})
	}
}

// A terminal that closes ends io in order, which closes its connection first. That gives two signals,
// of the system and of the shell, and the second does not end the process sooner.
func TestHangup(t *testing.T) {
	_, addr := startAdapter(t)
	relay, halted := halting(t, addr, 2) // the answers to RegisterSession and Forward_Open
	p := start(t, ioFlags(relay, "--timeout", "2s")...)
	p.waitLine(t, `"seq":1`)
	if err := p.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case <-halted: // at the Forward_Close
	case <-time.After(20 * time.Second):
		t.Fatal("no Forward_Close")
	}
	if code := p.signal(t, syscall.SIGHUP); code != 0 || !strings.Contains(p.errOut(), "the connection may still be open at the target") {
		t.Errorf("exit %d: %s", code, p.errOut())
	}
}

// Under nohup the signal stays ignored: a stream goes on, until another one ends it.
func TestHangupIsIgnoredWithNohup(t *testing.T) {
	_, addr := startAdapter(t, "--logix")
	p := startCommand(t, exec.Command("sh", "-c", `trap "" HUP; exec "$0" "$@"`, os.Getenv("ETHERNETIPCTL_E2E_BIN"),
		"tag", "watch", addr, "Count", "--interval", "100ms", "--format", "json"))
	p.waitLine(t, `"round":1,`)
	if err := p.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		p.waitLine(t, `"round":`)
	}
	if code := p.signal(t, syscall.SIGTERM); code != 0 {
		t.Errorf("exit %d: %s", code, p.errOut())
	}
}

// A reader that went away (io ... | head -1) is an output that fails, exit 10, and not the
// end of the process: the I/O connection is closed.
func TestClosedPipe(t *testing.T) {
	a, addr := startAdapter(t)
	for _, args := range [][]string{ioFlags(addr), {"identify", addr}} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
		var stderr bytes.Buffer
		cmd := exec.Command(os.Getenv("ETHERNETIPCTL_E2E_BIN"), args...)
		cmd.Stdout, cmd.Stderr = w, &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_ = w.Close()
		ends(t, cmd, 20*time.Second)
		if code := cmd.ProcessState.ExitCode(); code != 10 || !strings.Contains(stderr.String(), "broken pipe") {
			t.Errorf("%s: %v: %s", args[0], cmd.ProcessState, stderr.String())
		}
	}
	closedInOrder(t, a)
}
