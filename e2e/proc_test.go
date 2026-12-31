// SPDX-License-Identifier: MIT

//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// proc is a running ethernetipctl.
type proc struct {
	cmd    *exec.Cmd
	mu     sync.Mutex
	stdout bytes.Buffer
	stderr bytes.Buffer
	lines  chan string
	done   chan struct{}
}

func start(t *testing.T, args ...string) *proc {
	t.Helper()
	bin := os.Getenv("ETHERNETIPCTL_E2E_BIN")
	if bin == "" {
		t.Fatal("ETHERNETIPCTL_E2E_BIN is not set; run make e2e")
	}
	p := &proc{cmd: exec.Command(bin, args...), lines: make(chan string, 1024), done: make(chan struct{})}
	prepare(p.cmd)
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p.cmd.Stderr = &lockedWriter{mu: &p.mu, w: &p.stderr}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(p.done)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			p.mu.Lock()
			p.stdout.WriteString(sc.Text() + "\n")
			p.mu.Unlock()
			select {
			case p.lines <- sc.Text():
			default:
			}
		}
	}()
	t.Cleanup(func() { _ = p.cmd.Process.Kill(); _ = p.cmd.Wait() })
	return p
}

type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

// waitLine waits for a stdout line containing sub.
func (p *proc) waitLine(t *testing.T, sub string) string {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case l := <-p.lines:
			if strings.Contains(l, sub) {
				return l
			}
		case <-timeout:
			t.Fatalf("no line with %q\nstdout:\n%s\nstderr:\n%s", sub, p.out(), p.errOut())
		}
	}
}

func (p *proc) out() string    { p.mu.Lock(); defer p.mu.Unlock(); return p.stdout.String() }
func (p *proc) errOut() string { p.mu.Lock(); defer p.mu.Unlock(); return p.stderr.String() }

// stop interrupts the process and returns the exit code, failing if it does not end in 5 s.
func (p *proc) stop(t *testing.T, by interrupt) int {
	t.Helper()
	if err := by.send(p.cmd.Process); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { <-p.done; exited <- p.cmd.Wait() }()
	select {
	case err := <-exited:
		var ee *exec.ExitError
		switch {
		case err == nil:
			return 0
		case errors.As(err, &ee):
			return ee.ExitCode()
		default:
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%v did not end within 5s of %s\nstderr:\n%s", p.cmd.Args, by.name, p.errOut())
	}
	return -1
}

// startAdapter runs the binary's adapter on loopback and returns it and its address.
func startAdapter(t *testing.T, extra ...string) (*proc, string) {
	t.Helper()
	a := start(t, append([]string{"adapter", "--listen", "127.0.0.1:0", "--io-address", "127.0.0.1:0", "--format", "json"}, extra...)...)
	var ev struct{ Address string }
	if err := json.Unmarshal([]byte(a.waitLine(t, `"listening"`)), &ev); err != nil || ev.Address == "" {
		t.Fatalf("listening event: %v", err)
	}
	return a, ev.Address
}

// runStdout runs the binary and returns its stdout alone.
func runStdout(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	cmd := exec.Command(os.Getenv("ETHERNETIPCTL_E2E_BIN"), args...)
	cmd.Stdout = &out
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return out.String(), 0
	case errors.As(err, &ee):
		return out.String(), ee.ExitCode()
	}
	t.Fatal(err)
	return "", -1
}

func jsonLines(t *testing.T, s string) {
	t.Helper()
	for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("stdout line is not JSON: %v\n%s", err, line)
		}
	}
}
