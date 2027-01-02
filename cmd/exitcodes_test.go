// SPDX-License-Identifier: MIT

package cmd

import (
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// refusedCodes returns the codes that docs/exitcodes.md gives to the CIP general statuses.
func refusedCodes(t *testing.T) map[uint8]string {
	t.Helper()
	doc, err := os.ReadFile("../docs/exitcodes.md")
	must(t, err)
	_, row, ok := strings.Cut(string(doc), "\n| `refused` |")
	if !ok {
		t.Fatal("no row of the kind refused")
	}
	row, _, _ = strings.Cut(row, "\n")
	out := map[uint8]string{}
	for _, m := range regexp.MustCompile("`([a-z_]+)` \\(0x([0-9A-F]{2})\\b(?:, 0x([0-9A-F]{2})\\b)?").FindAllStringSubmatch(row, -1) {
		for _, h := range m[2:] {
			if h == "" {
				continue
			}
			n, err := strconv.ParseUint(h, 16, 8)
			must(t, err)
			out[uint8(n)] = m[1]
		}
	}
	if len(out) != 13 {
		t.Fatalf("%d statuses with a code of their own in the document: %v", len(out), out)
	}
	return out
}

// Each general status a device can answer gives exit code 6, the kind refused, the code that
// the document has for it (cip_error for all others), the status itself, and one request.
func TestEveryCIPStatusHasItsDocumentedCode(t *testing.T) {
	t.Parallel()
	codes := refusedCodes(t)
	var status atomic.Uint32
	d := startFakeDevice(t, func(c net.Conn, h encapHeader, req []byte) bool {
		_, _ = c.Write(reply(h, rrData(cipReplyTo(req, byte(status.Load()), nil))))
		return true
	})
	for s := 1; s <= 0xFF; s++ {
		status.Store(uint32(s))
		want := codes[uint8(s)]
		if want == "" {
			want = "cip_error"
		}
		before := d.requests.Load()
		r := run(t, "read", d.addr, "@1/1/7", "--timeout", "5s", "--format", "json").want(t, 6)
		kind, code := r.errorCode(t)
		e, _ := r.json(t)["error"].(map[string]any)
		if kind != "refused" || code != want || e["cip_status"] != float64(s) {
			t.Errorf("status 0x%02X: %s %s, cip_status %v; want refused %s", s, kind, code, e["cip_status"], want)
		}
		if n := d.requests.Load() - before; n != 1 {
			t.Errorf("status 0x%02X: %d requests", s, n)
		}
	}
}

// A target that does not know an encapsulation command is exit code 8, the only one that no
// CIP status gives.
func TestUnsupportedCommandIsExit8(t *testing.T) {
	d := startFakeDevice(t, func(c net.Conn, h encapHeader, _ []byte) bool {
		h.status = 1 // invalid or unsupported encapsulation command
		_, _ = c.Write(reply(h, nil))
		return true
	})
	for _, command := range []string{"services", "interfaces"} {
		r := run(t, command, d.addr, "--timeout", "5s", "--format", "json").want(t, 8)
		if kind, code := r.errorCode(t); kind != "unsupported" || code != "unsupported" {
			t.Errorf("%s: %s %s", command, kind, code)
		}
	}
}

// A port that is taken is exit code 4 with the code listen_failed, in JSON too.
func TestListenFailedInJSON(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { _ = l.Close() }()
	r := run(t, "adapter", "--listen", l.Addr().String(), "--io-address", "127.0.0.1:0", "--duration", "10s", "--format", "json").want(t, 4)
	if kind, code := r.errorCode(t); kind != "transport" || code != "listen_failed" {
		t.Errorf("%s %s", kind, code)
	}
}

// At the bound of a flag or of the number of arguments a command goes on to the target,
// which is not there (exit code 4); one above it is refused before that, with its code.
func TestBoundsOfFlagsAndArguments(t *testing.T) {
	t.Parallel()
	addr := refusedAddr(t)
	tags := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "T" + strconv.Itoa(i)
		}
		return out
	}
	io := func(more ...string) []string {
		return append([]string{"io", addr, "--config", "151", "--output", "152", "--input", "100", "--io-address", "127.0.0.1:0", "--yes"}, more...)
	}
	for _, c := range []struct {
		name     string
		at, over []string
		code     string
	}{
		{"tags of snapshot take", append(append([]string{"snapshot", "take", addr}, tags(4096)...), "--output", "-"),
			append(append([]string{"snapshot", "take", addr}, tags(4097)...), "--output", "-"), "snapshot_limit_exceeded"},
		{"tags of tag watch", append([]string{"tag", "watch", addr}, tags(100)...), append([]string{"tag", "watch", addr}, tags(101)...), "invalid_input"},
		{"--interval", []string{"tag", "watch", addr, "T", "--interval", "100ms"}, []string{"tag", "watch", addr, "T", "--interval", "99999us"}, "invalid_value"},
		{"--count of tag read", []string{"tag", "read", addr, "T", "--count", "65535"}, []string{"tag", "read", addr, "T", "--count", "65536"}, "invalid_value"},
		{"--count of tag read, low", []string{"tag", "read", addr, "T", "--count", "1"}, []string{"tag", "read", addr, "T", "--count", "0"}, "invalid_value"},
		{"template ID", []string{"tag", "types", addr, "0x0FFF"}, []string{"tag", "types", addr, "0x1000"}, "invalid_value"},
		{"--input-size of io", io("--rpi", "10ms", "--input-size", "65000"), io("--rpi", "10ms", "--input-size", "65001"), "invalid_value"},
		{"--output-size of io", io("--rpi", "10ms", "--output-size", "65000"), io("--rpi", "10ms", "--output-size", "65001"), "invalid_value"},
		{"--rpi of io", io("--rpi", "4294967295us"), io("--rpi", "4294967296us"), "invalid_value"},
		{"--timeout-multiplier of io", io("--rpi", "10ms", "--timeout-multiplier", "7"), io("--rpi", "10ms", "--timeout-multiplier", "8"), "invalid_value"},
	} {
		if r := run(t, append(c.at, "--format", "json")...); r.code != 4 {
			t.Errorf("%s, at the bound: exit %d\n%.300s", c.name, r.code, r.stdout)
		}
		r := run(t, append(c.over, "--format", "json")...)
		if r.code != 3 {
			t.Errorf("%s, above the bound: exit %d\n%.300s", c.name, r.code, r.stdout)
			continue
		}
		if kind, code := r.errorCode(t); kind != "invalid_input" || code != c.code {
			t.Errorf("%s, above the bound: %s %s, want %s", c.name, kind, code, c.code)
		}
	}
}
