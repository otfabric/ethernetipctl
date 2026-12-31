// SPDX-License-Identifier: MIT

//go:build e2e

package e2e

import (
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// Interrupting the built binary: Ctrl-C and SIGTERM, and Ctrl-Break on Windows, end a
// stream normally (0) and a one-shot command with 130, as docs/exitcodes.md says. The
// process must end promptly, and its stdout must stay valid JSON.

// interrupt is a way to ask a process of start to end.
type interrupt struct {
	name string
	send func(*os.Process) error
}

func TestSignalAdapter(t *testing.T) {
	for _, by := range interrupts {
		t.Run(by.name, func(t *testing.T) {
			a, _ := startAdapter(t)
			if code := a.stop(t, by); code != 0 {
				t.Errorf("adapter after %s: exit %d, want 0\n%s", by.name, code, a.errOut())
			}
			out := a.out()
			if !strings.Contains(out, `"stopping"`) {
				t.Errorf("no stopping event:\n%s", out)
			}
			jsonLines(t, out)
		})
	}
}

func TestSignalIO(t *testing.T) {
	_, addr := startAdapter(t)
	for _, by := range interrupts {
		t.Run(by.name, func(t *testing.T) {
			io := start(t, "io", addr, "--config", "151", "--output", "152", "--input", "100", "--input-size", "32",
				"--rpi", "10ms", "--io-address", "127.0.0.1:0", "--format", "json")
			io.waitLine(t, `"seq":1`)
			if code := io.stop(t, by); code != 0 {
				t.Errorf("io after %s: exit %d, want 0\n%s", by.name, code, io.errOut())
			}
			jsonLines(t, io.out())
			if !strings.Contains(io.errOut(), "sample(s) written") {
				t.Errorf("no summary on stderr:\n%s", io.errOut())
			}
		})
	}
}

func TestSignalDiscover(t *testing.T) {
	for _, by := range interrupts {
		t.Run(by.name, func(t *testing.T) {
			silent, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = silent.Close() }()
			d := start(t, "discover", "--address", silent.LocalAddr().String(), "--wait", "30s", "--format", "json")
			// The request arrived: discover is collecting.
			_ = silent.SetReadDeadline(time.Now().Add(10 * time.Second))
			if _, _, err := silent.ReadFrom(make([]byte, 64)); err != nil {
				t.Fatalf("no ListIdentity request: %v", err)
			}
			if code := d.stop(t, by); code != 130 {
				t.Errorf("discover after %s: exit %d, want 130\n%s", by.name, code, d.errOut())
			}
			var env struct{ Error struct{ Kind, Code string } }
			if err := json.Unmarshal([]byte(d.out()), &env); err != nil || env.Error.Kind != "interrupted" || env.Error.Code != "context_canceled" {
				t.Errorf("stdout is not the interrupted error object (%v):\n%s", err, d.out())
			}
		})
	}
}

// A one-shot command waiting for a device that never answers ends with 130 at Ctrl-C,
// well before its --timeout.
func TestSignalOneShotWaitingForDevice(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			accepted <- c
		}
	}()
	t.Cleanup(func() { _ = l.Close() })
	p := start(t, "identify", l.Addr().String(), "--timeout", "60s", "--format", "json")
	select {
	case c := <-accepted:
		defer func() { _ = c.Close() }()
	case <-time.After(10 * time.Second):
		t.Fatal("identify did not connect")
	}
	if code := p.stop(t, interrupts[0]); code != 130 {
		t.Errorf("identify after %s: exit %d, want 130\n%s", interrupts[0].name, code, p.errOut())
	}
	var env struct{ Error struct{ Kind string } }
	if err := json.Unmarshal([]byte(p.out()), &env); err != nil || env.Error.Kind != "interrupted" {
		t.Errorf("stdout:\n%s", p.out())
	}
}

// Bound violations reach the process exit code as documented: 2 for a value a flag cannot
// hold, 3 for one that makes no sense, with the JSON error object on stdout.
func TestBoundsExitCodes(t *testing.T) {
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"identify", "127.0.0.1", "--port", "65536"}, 2},
		{[]string{"identify", "127.0.0.1", "--timeout", "NaN"}, 2},
		{[]string{"write", "127.0.0.1", "@1/1/1", "--type", "SINT", "--value", "128", "--yes"}, 3},
		{[]string{"write", "127.0.0.1", "@1/1/1", "--type", "UINT", "--value", "-1", "--yes"}, 3},
		{[]string{"tag", "read", "127.0.0.1", "X", "--count", "65536"}, 3},
		{[]string{"forward-open", "127.0.0.1", "--output", "1", "--input", "1", "--rpi", "4294967296us"}, 3},
	} {
		output, code := runStdout(t, append(c.args, "--format", "json")...)
		if code != c.code {
			t.Errorf("%v: exit %d, want %d\n%s", c.args, code, c.code, output)
			continue
		}
		var env struct{ Error struct{ Kind, Code string } }
		if err := json.Unmarshal([]byte(output), &env); err != nil || env.Error.Code == "" {
			t.Errorf("%v: stdout is not a JSON error object: %v\n%s", c.args, err, output)
		}
	}
}
