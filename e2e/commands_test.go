// SPDX-License-Identifier: MIT

//go:build e2e && !windows

package e2e

import (
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every command of the built binary against the adapter of the same binary, in each format:
// the exit code, something on stdout, and JSON that is JSON.
func TestEveryCommand(t *testing.T) {
	_, addr := startAdapter(t, "--echo", "--logix")
	dir := t.TempDir()
	snap := filepath.Join(dir, "a.json")
	data := strings.Repeat("07", 32)
	path := []string{"--config", "151", "--output", "152", "--input", "100"}
	for _, c := range []struct {
		code int
		args []string
	}{
		{0, []string{"discover", "--address", addr, "--wait", "300ms"}},
		{0, []string{"identify", addr}},
		{0, []string{"status", addr}},
		{0, []string{"services", addr}},
		{0, []string{"interfaces", addr}},
		{0, []string{"read", addr, "@1/1/7", "--type", "SHORT_STRING"}},
		{0, []string{"write", addr, "@4/150/3", "--data", data, "--yes"}},
		{0, []string{"objects", addr}},
		{0, []string{"object", addr, "identity"}},
		{0, []string{"reset", addr, "--yes"}},
		{0, []string{"session", addr, "--connected"}},
		{0, slices.Concat([]string{"forward-open", addr, "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7"}, path)},
		{6, slices.Concat([]string{"forward-close", addr, "--yes", "--connection-serial", "1", "--originator-serial", "1"}, path)},
		{0, []string{"connections", addr}},
		{0, slices.Concat([]string{"io", addr, "--input-size", "32", "--rpi", "20ms", "--timeout-multiplier", "7", "--count", "1", "--io-address", "127.0.0.1:0"}, path)},
		{0, []string{"assembly", "read", addr, "100"}},
		{0, []string{"assembly", "write", addr, "150", "--data", data, "--yes"}},
		{0, []string{"diagnose", addr}},
		{0, []string{"tag", "list", addr}},
		{0, []string{"tag", "read", addr, "Count"}},
		{0, []string{"tag", "write", addr, "Count", "--type", "DINT", "--value", "42", "--yes"}},
		{0, []string{"tag", "read-many", addr, "Count", "Speed"}},
		{7, []string{"tag", "read-many", addr, "Count", "Nope"}},
		{7, []string{"tag", "write-many", addr, "Count=DINT:42", "Nope=DINT:1", "--yes"}},
		{0, []string{"tag", "decode", addr, "Motors[0]"}},
		{0, []string{"tag", "types", addr, "0x123"}},
		{0, []string{"tag", "watch", addr, "Count", "--count", "1"}},
		{0, []string{"snapshot", "take", addr, "Count", "--output", snap, "--force"}},
		{0, []string{"snapshot", "compare", snap, "--controller", addr}},
		{0, []string{"snapshot", "inspect", snap}},
		{0, []string{"eds", "inspect", "../testdata/otfabric_adapter.eds"}},
		{0, []string{"eds", "validate", "../testdata/otfabric_adapter.eds"}},
		{3, []string{"eds", "validate", "../testdata/invalid.eds"}},
		{0, []string{"eds", "generate", "--from-device", addr, "--output", filepath.Join(dir, "a.eds"), "--force"}},
		{0, []string{"eds", "codegen", "../testdata/otfabric_adapter.eds", "--output", filepath.Join(dir, "a.go"), "--force"}},
		{0, []string{"project", "inspect", "../testdata/line.L5X"}},
		{1, []string{"project", "validate", "../testdata/line.L5X"}},
		{1, []string{"project", "compare", "../testdata/adapter.L5X", "--controller", addr}},
		{0, []string{"generate", "go", "--project", "../testdata/line.L5X", "--output", filepath.Join(dir, "b.go"), "--force"}},
		{1, []string{"adapter", "--project", "../testdata/line.L5X", "--allow-client", "127.0.0.1", "--check"}},
		{6, []string{"read", addr, "@1/1/99"}},
		{6, []string{"tag", "write", addr, "Nope", "--type", "DINT", "--value", "1", "--yes"}},
	} {
		for _, format := range []string{"text", "table", "json"} {
			out, code := runStdout(t, append(c.args, "--format", format)...)
			if code != c.code {
				t.Errorf("%v: exit %d, want %d\n%s", c.args, code, c.code, out)
				continue
			}
			if format == "json" {
				var v map[string]any
				if c.args[0] == "io" {
					jsonLines(t, out)
				} else if err := json.Unmarshal([]byte(out), &v); err != nil {
					t.Errorf("%v: stdout is no JSON: %v\n%s", c.args, err, out)
				}
			} else if out == "" && c.code != 6 {
				t.Errorf("%v --format %s: nothing on stdout", c.args, format)
			}
		}
	}
}

// A change without --yes, a target that is not there, one that never answers and one that
// does not know the command, from the built binary.
func TestFailureExitCodes(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := l.Addr().String()
	_ = l.Close()
	// It answers RegisterSession, and every other command with the status "unsupported".
	old, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	go func() {
		for {
			c, err := old.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				for {
					h := make([]byte, 24)
					if _, err := io.ReadFull(c, h); err != nil {
						return
					}
					d := make([]byte, int(h[2])|int(h[3])<<8)
					if _, err := io.ReadFull(c, d); err != nil {
						return
					}
					h[4] = 1 // the session
					if h[0] != 0x65 {
						h[2], h[3], h[8], d = 0, 0, 1, nil
					}
					if _, err := c.Write(append(h, d...)); err != nil {
						return
					}
				}
			}()
		}
	}()
	silent, err := net.Listen("tcp", "127.0.0.1:0") // the system accepts, nobody answers
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = silent.Close() }()
	for _, c := range []struct {
		code int
		kind string
		args []string
	}{
		{2, "usage", []string{"write", gone, "@4/150/3", "--data", "00"}},
		{2, "usage", []string{"reset", gone}},
		{2, "usage", []string{"assembly", "write", gone, "150", "--data", "00"}},
		{2, "usage", []string{"tag", "write", gone, "Count", "--type", "DINT", "--value", "1"}},
		{2, "usage", []string{"tag", "write-many", gone, "Count=DINT:1"}},
		{4, "transport", []string{"identify", gone}},
		{4, "transport", []string{"write", gone, "@4/150/3", "--data", "00", "--yes"}},
		{5, "timeout", []string{"identify", silent.Addr().String(), "--timeout", "200ms"}},
		{8, "unsupported", []string{"services", old.Addr().String()}},
	} {
		out, code := runStdout(t, append(c.args, "--format", "json")...)
		var env struct{ Error struct{ Kind string } }
		if err := json.Unmarshal([]byte(out), &env); err != nil || code != c.code || env.Error.Kind != c.kind {
			t.Errorf("%v: exit %d, want %d %s\n%s", c.args, code, c.code, c.kind, out)
		}
	}
}
