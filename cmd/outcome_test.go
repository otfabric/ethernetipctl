// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net"
	"slices"
	"strings"
	"testing"
)

// outcome returns the outcome of the JSON error object of r.
func (r result) outcome(t testing.TB) string {
	t.Helper()
	m, _ := r.json(t)["error"].(map[string]any)
	s, _ := m["outcome"].(string)
	return s
}

// outcomeTexts are the ends of the messages of the outcomes.
var outcomeTexts = map[string]string{
	"not_sent": "(the change was not sent)",
	"refused":  "the target refused the request: ",
	"unknown":  "(the change may have been carried out)",
	"written":  "(the change was carried out)",
}

// wantOutcome runs each change of a device with more flags, in JSON and as text.
func wantOutcome(t *testing.T, changes map[string][]string, code int, outcome string, more ...string) {
	t.Helper()
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		args := slices.Concat(changes[name], []string{"--yes"}, more)
		r := run(t, append(args, "--format", "json")...)
		if name == "tag write-many" && (outcome == "refused" || outcome == "unknown") {
			if got := outcomes(t, r.want(t, 7).json(t)); got != outcome+" "+outcome {
				t.Errorf("%s: %s, want %s", name, got, outcome)
			}
			continue
		}
		if got := r.want(t, code).outcome(t); got != outcome {
			t.Errorf("%s: outcome %q, want %q:\n%s", name, got, outcome, r.stdout)
		}
		r.has(t, outcomeTexts[outcome])
		text := run(t, args...).want(t, code).errHas(t, outcomeTexts[outcome])
		for o, s := range outcomeTexts {
			if o != outcome && strings.Contains(text.stderr, s) {
				t.Errorf("%s is %s and says %q: %s", name, outcome, s, text.stderr)
			}
		}
	}
}

// Every command that changes a device says of an error whether the change was sent, was
// refused, or may have been carried out.
func TestOutcomeOfAChange(t *testing.T) {
	// extended is the extended status of an answer to Forward_Open and Forward_Close.
	answer := func(t *testing.T, status byte, extended ...byte) string {
		return startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
			b := cipReplyTo(data, status, nil)
			if len(extended) > 0 {
				b[3] = 1
				b = append(b, extended...)
			}
			if s := data[16]; s == 0x54 || s == 0x5B || s == 0x4E { // and the connection triad
				b = append(b, 1, 0, 0xFF, 0xFF, 1, 0, 0, 0, 0, 0)
			}
			_, err := c.Write(reply(h, rrData(b)))
			return err == nil
		}).addr
	}
	connection := func(addr string) map[string][]string {
		all := unconfirmed(addr)
		for name := range all {
			if !strings.HasPrefix(name, "forward-") && !strings.HasPrefix(name, "io ") {
				delete(all, name)
			}
		}
		return all
	}
	t.Run("invalid", func(t *testing.T) {
		wantOutcome(t, unconfirmed("127.0.0.1:1"), 3, "not_sent", "--timeout", "-1s")
	})
	t.Run("invalid format", func(t *testing.T) {
		for _, args := range unconfirmed("127.0.0.1:1") {
			run(t, append(args, "--yes", "--format", "xml")...).want(t, 3).errHas(t, outcomeTexts["not_sent"])
		}
	})
	t.Run("not connected", func(t *testing.T) { wantOutcome(t, unconfirmed(refusedAddr(t)), 4, "not_sent") })
	t.Run("no session", func(t *testing.T) {
		wantOutcome(t, unconfirmed(silentListener(t)), 5, "not_sent", "--timeout", "100ms")
	})
	t.Run("refused", func(t *testing.T) { wantOutcome(t, unconfirmed(answer(t, 0x0F)), 6, "refused") })
	t.Run("refused connection", func(t *testing.T) {
		wantOutcome(t, connection(answer(t, 0x01, 0x07, 0x01)), 6, "refused")
	})
	// A device on the way passed the request on, and got no answer.
	t.Run("lost behind a bridge", func(t *testing.T) {
		wantOutcome(t, connection(answer(t, 0x01, 0x04, 0x02)), 6, "unknown")
	})
	t.Run("malformed answer", func(t *testing.T) {
		d := startFakeDevice(t, func(c net.Conn, h encapHeader, _ []byte) bool {
			_, err := c.Write(reply(h, rrData([]byte{0x01})))
			return err == nil
		})
		changes := unconfirmed(d.addr)
		delete(changes, "tag write-many")
		wantOutcome(t, changes, 6, "unknown")
	})
	t.Run("interrupted", func(t *testing.T) {
		for name := range unconfirmed("") {
			ctx, cancel := context.WithCancel(context.Background())
			d := startFakeDevice(t, func(net.Conn, encapHeader, []byte) bool { cancel(); return true })
			r := runCtx(t, ctx, append(unconfirmed(d.addr)[name], "--yes", "--format", "json")...)
			if name == "tag write-many" {
				if got := outcomes(t, r.want(t, 7).json(t)); got != "unknown unknown" {
					t.Errorf("%s: %s", name, got)
				}
			} else if r.want(t, 130).outcome(t) != "unknown" {
				t.Errorf("%s: %s", name, r.stdout)
			}
			cancel()
		}
	})
	t.Run("interrupted before", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		f := startFixture(t)
		for name, args := range unconfirmed(f.addr) {
			if r := runCtx(t, ctx, append(args, "--yes", "--format", "json")...).want(t, 130); r.outcome(t) != "not_sent" {
				t.Errorf("%s: %s", name, r.stdout)
			}
		}
	})
}

// fullOutput is a stdout that takes nothing.
type fullOutput struct{}

func (fullOutput) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// A change that was carried out is told of when its result cannot be written, also when the
// JSON error object cannot be written either.
func TestOutcomeWhenTheResultIsNotWritten(t *testing.T) {
	f := startFixture(t)
	for name, args := range unconfirmed(f.addr) {
		if strings.HasPrefix(name, "io ") || strings.HasPrefix(name, "forward-") {
			continue // io has no result; forward-open and forward-close are below
		}
		for _, format := range []string{"text", "json"} {
			var stderr bytes.Buffer
			code := Run(t.Context(), append(slices.Clone(args), "--yes", "--format", format), fullOutput{}, &stderr)
			if code != 10 || !strings.Contains(stderr.String(), outcomeTexts["written"]) {
				t.Errorf("%s --format %s: exit %d\n%s", name, format, code, stderr.String())
			}
		}
	}
	open := func(args ...string) []string {
		return append(args, f.addr, "--config", "151", "--output", "152", "--input", "100", "--connection-serial", "9", "--originator-serial", "9")
	}
	run(t, open("forward-open", "--input-size", "32", "--rpi", "1s", "--timeout-multiplier", "4", "--keep")...).want(t, 0)
	var stderr bytes.Buffer
	if code := Run(t.Context(), open("forward-close", "--yes"), fullOutput{}, &stderr); code != 10 || !strings.Contains(stderr.String(), outcomeTexts["written"]) {
		t.Errorf("forward-close: exit %d\n%s", code, stderr.String())
	}
	// Of several tags only some were written: nothing certain can be said of all.
	stderr.Reset()
	if code := Run(t.Context(), []string{"tag", "write-many", f.addr, "Count=DINT:1", "NoSuchTag=DINT:1", "--yes"}, fullOutput{}, &stderr); code != 10 || !strings.Contains(stderr.String(), outcomeTexts["unknown"]) {
		t.Errorf("write-many: exit %d\n%s", code, stderr.String())
	}
}

// An I/O connection that ends with an error: the target took --config-data with it, and tells
// of no outputs whether they arrived.
func TestOutcomeOfAnIOConnection(t *testing.T) {
	f := startFixture(t)
	f.requireUDP(t)
	args := []string{"io", f.addr, "--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "10ms", "--timeout-multiplier", "7",
		"--config-data", "a1a2a3a4a5a6a7a8a9aa", "--io-address", "127.0.0.1:0", "--yes"}
	var stderr bytes.Buffer
	if code := Run(t.Context(), args, fullOutput{}, &stderr); code != 10 || !strings.Contains(stderr.String(), outcomeTexts["written"]) {
		t.Errorf("--config-data: exit %d\n%s", code, stderr.String())
	}
	for name, want := range map[string]string{"io with zeros": "unknown", "io with output data": "unknown"} {
		var stderr bytes.Buffer
		args := append(unconfirmed(f.addr)[name], "--yes")
		if code := Run(t.Context(), args, fullOutput{}, &stderr); code != 10 || !strings.Contains(stderr.String(), outcomeTexts[want]) {
			t.Errorf("%s: exit %d, want the outcome %s\n%s", name, code, want, stderr.String())
		}
	}
}

// An error of a command that changes nothing has no outcome.
func TestNoOutcomeWithoutAChange(t *testing.T) {
	addr := refusedAddr(t)
	heartbeat := []string{"--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "100ms"}
	for _, args := range [][]string{
		{"read", addr, "@1/1/7"}, {"tag", "read", addr, "Count"}, {"identify", addr}, {"session", addr, "--connected"},
		append([]string{"forward-open", addr}, heartbeat...), append([]string{"io", addr, "--io-address", "127.0.0.1:0"}, heartbeat...),
	} {
		r := run(t, append(args, "--format", "json")...).want(t, 4)
		if strings.Contains(r.stdout, "outcome") || strings.Contains(r.stdout, "the change") {
			t.Errorf("%v: %s", args, r.stdout)
		}
	}
}
