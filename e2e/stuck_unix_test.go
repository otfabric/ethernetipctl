// SPDX-License-Identifier: MIT

//go:build e2e && unix

package e2e

import (
	"bytes"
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
