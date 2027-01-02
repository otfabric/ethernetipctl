// SPDX-License-Identifier: MIT

package cmd

import (
	"encoding/binary"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/server"
)

// A device that goes away, or falls silent, after each of its answers in turn: wherever it
// happens, the command ends with the code of a lost connection (4) or of a missing answer
// (5) before run gives up on it, with one JSON error object or its report, and without a
// file.
func TestADeviceThatStopsAtEachStep(t *testing.T) {
	t.Parallel()
	// The adapter may not see the end of a session before the next ones begin.
	f := startFixture(t, server.WithMaxSessions(512), server.WithMaxSessionsPerSource(256))
	file := filepath.Join(t.TempDir(), "a.json")
	f.run(t, "snapshot", "take", "ADDR", "Count", "Motors", "--output", file).want(t, 0)
	// The writes write what is there: the others read at the same time.
	// done is the exit code when nothing goes wrong, report the one of a command that
	// reports a lost device in its result.
	// Six commands at once; snapshot and project open one session at a time.
	turn := make(chan struct{}, 6)
	for _, c := range []struct {
		done, report int
		args         []string
	}{
		{0, 0, []string{"identify", "ADDR"}},
		{0, 0, []string{"status", "ADDR"}},
		{0, 0, []string{"objects", "ADDR"}},
		{0, 0, []string{"object", "ADDR", "identity"}},
		{0, 0, []string{"connections", "ADDR"}},
		{0, 0, []string{"read", "ADDR", "@1/1/7", "--connected"}},
		{0, 0, []string{"session", "ADDR", "--connected"}},
		{0, 0, []string{"write", "ADDR", "@0xF5/1/13", "--type", "UINT", "--value", "60", "--yes"}},
		{0, 0, []string{"assembly", "write", "ADDR", "150", "--data", strings.Repeat("07", 32), "--yes", "--connected"}},
		{0, 0, []string{"forward-open", "ADDR", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7"}},
		{0, 0, []string{"tag", "list", "ADDR"}},
		{0, 0, []string{"tag", "types", "ADDR", "0x123"}},
		{0, 0, []string{"tag", "decode", "ADDR", "Motors[0]"}},
		{0, 0, []string{"tag", "write", "ADDR", "Count", "--type", "DINT", "--value", "42", "--yes"}},
		{0, 0, []string{"tag", "read-many", "ADDR", "Count", "Speed"}},
		{0, 7, []string{"tag", "write-many", "ADDR", "Count=DINT:42", "--yes"}},
		{0, 0, []string{"snapshot", "take", "ADDR", "Count", "Motors", "--output", "NEW"}},
		{0, 0, []string{"snapshot", "compare", file, "--controller", "ADDR"}},
		{1, 0, []string{"project", "compare", adapterL5X, "--controller", "ADDR"}},
		{0, 1, []string{"diagnose", "ADDR"}},
		{0, 0, []string{"eds", "generate", "--from-device", "ADDR", "--output", "NEW"}},
	} {
		for _, silent := range []bool{false, true} {
			code, name := 4, strings.Join(c.args[:2], " ")+" closed"
			if silent {
				code, name = 5, strings.Join(c.args[:2], " ")+" silent"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				turn <- struct{}{}
				defer func() { <-turn }()
				dir := t.TempDir()
				// through runs the command, and lets the first n answers of the device pass.
				through := func(n int, timeout, out string) (result, int) {
					var seen atomic.Int64
					p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
						if dir == "down" && seen.Add(1) > int64(n) {
							return nil, silent
						}
						return b, true
					})
					args := slices.Clone(c.args)
					for i, a := range args {
						args[i] = strings.NewReplacer("ADDR", p.addr, "NEW", out).Replace(a)
					}
					r := run(t, append(args, "--timeout", timeout, "--format", "json")...)
					return r, int(seen.Load())
				}
				r, answers := through(1000, "10s", filepath.Join(t.TempDir(), "whole"))
				if r.want(t, c.done); answers < 2 {
					t.Fatalf("%d answers", answers)
				}
				timeout := 10 * time.Second
				if silent {
					timeout = 250 * time.Millisecond
				}
				for n := range answers {
					r, _ := through(n, timeout.String(), filepath.Join(dir, strconv.Itoa(n)))
					// Without a TCP connection, for which a slow machine may need longer, the device was not
					// asked anything and the step did not take place. It has 16 s at last.
					for more := timeout; silent && more < 16*time.Second && strings.Contains(r.stdout, `"transport_connect_failed"`); {
						more *= 4
						r, _ = through(n, more.String(), filepath.Join(dir, strconv.Itoa(n)))
					}
					switch {
					case c.report != 0 && r.code == c.report:
						_ = r.json(t)
					case r.code == code:
						_, _ = r.errorCode(t)
					case r.code == c.done && n == answers-1: // that of Forward_Close
						_ = r.json(t)
						continue
					default:
						t.Errorf("after %d answers: exit %d, want %d\n%s", n, r.code, code, r.stdout)
					}
					if fs, err := filepath.Glob(filepath.Join(dir, "*")); err != nil || len(fs) != 0 {
						t.Errorf("after %d answers: files %v", n, fs)
					}
				}
			})
		}
	}
}

// A tag list that never ends stops at the bound of the library, with exit code 6.
func testEndlessTagListIsBounded(t *testing.T) {
	d := startFakeDevice(t, func(c net.Conn, h encapHeader, req []byte) bool {
		if len(req) < 20 || req[16] != 0x55 { // Get_Instance_Attribute_List
			_, _ = c.Write(reply(h, rrData(cipReplyTo(req, 0x08, nil))))
			return true
		}
		path := req[18 : 18+2*int(req[17])]
		first := uint32(path[len(path)-1]) // 24 nn, 25 00 nn nn or 26 00 nn nn nn nn
		if n := len(path); n >= 6 && path[n-6] == 0x26 {
			first = binary.LittleEndian.Uint32(path[n-4:])
		} else if path[n-4] == 0x25 {
			first = uint32(binary.LittleEndian.Uint16(path[n-2:]))
		}
		var tags []byte
		for i := range uint32(2000) {
			tags = binary.LittleEndian.AppendUint32(tags, first+i)
			tags = append(tags, 1, 0, 'A', 0xC4, 0)
			tags = append(tags, make([]byte, 12)...)
			if req[18+len(path)] == 4 { // with the external access
				tags = append(tags, 0)
			}
		}
		_, _ = c.Write(reply(h, rrData(cipReplyTo(req, 0x06, tags))))
		return true
	})
	for _, args := range [][]string{{"tag", "list", d.addr}, {"project", "compare", adapterL5X, "--controller", d.addr}} {
		before := d.requests.Load()
		r := run(t, append(args, "--timeout", "5s", "--format", "json")...).want(t, 6)
		if kind, code := r.errorCode(t); kind != "protocol" || code != "protocol_violation" || !strings.Contains(r.stdout, "tag list beyond") {
			t.Errorf("%v: %s", args, r.stdout)
		}
		if n := d.requests.Load() - before; n > 1000 {
			t.Errorf("%v: %d requests", args, n)
		}
	}
}
