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
	"sync/atomic"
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
			m := r.want(t, 7).json(t)
			if got := outcomes(t, m); got != outcome+" "+outcome {
				t.Errorf("%s: %s, want %s", name, got, outcome)
			}
			// The error of a tag, and that of the exchange, call only a refusal one.
			x, _ := m["tags"].([]any)[0].(map[string]any)
			for what, e := range map[string]any{"the tag": x["error"], "the exchange": m["exchange_error"]} {
				e, ok := e.(map[string]any)
				if msg, _ := e["message"].(string); ok && strings.Contains(msg, outcomeTexts["refused"]) != (outcome == "refused") {
					t.Errorf("%s is %s and the error of %s says %q", name, outcome, what, msg)
				}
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

// toConnectionManager tells whether data, that of SendRRData, is a request to the Connection
// Manager, @6/1, and no Unconnected_Send: the codes of its services are those of others too.
func toConnectionManager(data []byte) bool {
	return len(data) > 22 && data[16] != 0x52 && bytes.Equal(data[17:22], []byte{2, 0x20, 6, 0x24, 1})
}

// Every command that changes a device says of an error whether the change was sent, was
// refused, or may have been carried out.
func TestOutcomeOfAChange(t *testing.T) {
	t.Parallel()
	// extended is the extended status of an answer to Forward_Open and Forward_Close.
	answer := func(t *testing.T, status byte, extended ...byte) string {
		return startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
			b := cipReplyTo(data, status, nil)
			if len(extended) > 0 {
				b[3] = 1
				b = append(b, extended...)
			}
			if toConnectionManager(data) { // and the connection triad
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
		for name, args := range unconfirmed(silentListener(t)) { // it is connected in that time
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				wantOutcome(t, map[string][]string{name: args}, 5, "not_sent", "--timeout", patience.String())
			})
		}
	})
	t.Run("refused", func(t *testing.T) { wantOutcome(t, unconfirmed(answer(t, 0x0F)), 6, "refused") })
	t.Run("refused connection", func(t *testing.T) {
		wantOutcome(t, connection(answer(t, 0x01, 0x07, 0x01)), 6, "refused")
	})
	// A device on the way passed the request on, and got no answer.
	t.Run("lost behind a bridge", func(t *testing.T) {
		for _, extended := range []byte{0x03, 0x04, 0x07} {
			wantOutcome(t, unconfirmed(answer(t, 0x01, extended, 0x02)), 6, "unknown")
		}
	})
	// The status 0x01 of any other request comes from a device on the way: the write of a bit,
	// whose service has the code of Forward_Close, is as unknown as that of a word.
	t.Run("connection failure of a request", func(t *testing.T) {
		for _, extended := range [][]byte{nil, {0x00, 0x01}, {0x05, 0x02}, {0x01, 0x03}, {0x11, 0x03}, {0x01, 0x20}} {
			addr := answer(t, 0x01, extended...)
			changes := unconfirmed(addr)
			maps.DeleteFunc(changes, func(name string, _ []string) bool { return connection(addr)[name] != nil })
			wantOutcome(t, changes, 6, "unknown")
			if len(extended) > 0 {
				wantOutcome(t, connection(addr), 6, "refused")
			}
		}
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
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				d := startFakeDevice(t, func(net.Conn, encapHeader, []byte) bool { cancel(); return true })
				r := runCtx(t, ctx, append(unconfirmed(d.addr)[name], "--yes", "--format", "json")...)
				if name == "tag write-many" {
					if got := outcomes(t, r.want(t, 7).json(t)); got != "unknown unknown" {
						t.Errorf("%s", got)
					}
				} else if r.want(t, 130).outcome(t) != "unknown" {
					t.Errorf("%s", r.stdout)
				}
			})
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

// A change over a Class 3 connection that is lost once it was sent may have been carried out.
func TestOutcomeOfAConnectedChange(t *testing.T) {
	f := startFixture(t)
	p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
		if dir == "up" && len(b) > 1 && b[0] == 0x70 && b[1] == 0 { // SendUnitData
			return nil, false
		}
		return b, true
	})
	changes := unconfirmed(p.addr)
	for name := range changes {
		if strings.HasPrefix(name, "forward-") || strings.HasPrefix(name, "io ") || strings.HasPrefix(name, "reset") {
			delete(changes, name) // these have no --connected
		}
	}
	if len(changes) != 5 {
		t.Errorf("%d changes", len(changes))
	}
	wantOutcome(t, changes, 4, "unknown", "--connected")
}

// A request that fails before it is sent, over a session that is open, changed nothing.
func TestOutcomeOfAChangeThatIsTooLarge(t *testing.T) {
	d := startFakeDevice(t, func(net.Conn, encapHeader, []byte) bool { return true })
	r := run(t, "write", d.addr, "@1/1/1", "--data", strings.Repeat("00", 70000), "--yes", "--format", "json").want(t, 3)
	if r.outcome(t) != "not_sent" || d.requests.Load() != 0 {
		t.Errorf("%d requests: %s", d.requests.Load(), r.stdout)
	}
}

// Some parts of a value were taken and the next one was refused: the tag is neither written nor
// refused, and no error of the result says so.
func TestOutcomeOfAValueInParts(t *testing.T) {
	values := strings.TrimSuffix(strings.Repeat("1,", 900), ",")
	device := func() string {
		var n atomic.Int64
		return startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
			status := byte(0)
			if n.Add(1) == 2 {
				status = 0x0F
			}
			_, err := c.Write(reply(h, rrData(cipReplyTo(data, status, nil))))
			return err == nil
		}).addr
	}
	m := run(t, "tag", "write-many", device(), "Arr=DINT:"+values, "B=DINT:1", "--yes", "--format", "json").want(t, 7).json(t)
	if got := outcomes(t, m); got != "unknown not_sent" {
		t.Errorf("%s", got)
	}
	e, _ := m["exchange_error"].(map[string]any)
	if msg, _ := e["message"].(string); !strings.Contains(msg, "the target answered with an error: ") || strings.Contains(msg, "refused the request") {
		t.Errorf("exchange_error %v", e)
	}
	r := run(t, "tag", "write", device(), "Arr", "--type", "DINT", "--value", values, "--yes", "--format", "json").want(t, 6)
	if r.has(t, "the target answered with an error: ").outcome(t) != "unknown" {
		t.Error(r.stdout)
	}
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

// A command that the target does not support ends with exit 8, and the outcome is that of any
// other error at the same place: unknown for the change, written for what comes after it.
func TestOutcomeUnsupported(t *testing.T) {
	device := func(from int64) string {
		var n atomic.Int64
		f := startFixture(t)
		return startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
			if dir == "down" && len(b) >= 24 && b[0] == 0x6F && n.Add(1) >= from {
				h := slices.Clone(b[:24])
				h[2], h[3], h[8] = 0, 0, 1 // no data, status 0x0001
				return h, true
			}
			return b, true
		}).addr
	}
	wantOutcome(t, unconfirmed(device(1)), 8, "unknown")
	r := run(t, "forward-open", device(2), "--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "1s",
		"--config-data", "a1a2a3a4a5a6a7a8a9aa", "--yes", "--format", "json").want(t, 8)
	if got := r.outcome(t); got != "written" {
		t.Errorf("%s: %s", got, r.stdout)
	}
}

// An error of a command that changes nothing has no outcome, also when its request was sent.
func TestNoOutcomeWithoutAChange(t *testing.T) {
	addr := refusedAddr(t)
	none := func(r result, args []string) {
		t.Helper()
		if strings.Contains(r.stdout, "outcome") || strings.Contains(r.stdout, "the change") {
			t.Errorf("%v: %s", args, r.stdout)
		}
	}
	heartbeat := []string{"--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7"}
	for _, args := range [][]string{
		{"read", addr, "@1/1/7"}, {"tag", "read", addr, "Count"}, {"identify", addr}, {"session", addr, "--connected"},
		append([]string{"forward-open", addr}, heartbeat...), append([]string{"io", addr, "--io-address", "127.0.0.1:0"}, heartbeat...),
	} {
		none(run(t, append(args, "--format", "json")...).want(t, 4), args)
		none(run(t, append(args, "--format", "json", "--bogus")...).want(t, 2), args)
		// Refused, and then without an answer that can be read.
		for _, answer := range [][]byte{{0, 0, 0x0F, 0}, {1}} {
			args := slices.Clone(args)
			d := startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
				b := slices.Clone(answer)
				if len(b) > 1 && len(data) > 16 {
					b[0] = data[16] | 0x80
				}
				_, err := c.Write(reply(h, rrData(b)))
				return err == nil
			})
			args[slices.Index(args, addr)] = d.addr
			none(run(t, append(args, "--format", "json")...).want(t, 6), args)
		}
	}
}

// An invocation that does not come to the command has the outcome as well: a command line that
// does not parse, and a malformed environment variable, of this command or of another.
func TestOutcomeOfAnInvocationThatDoesNotRun(t *testing.T) {
	all := unconfirmed("192.0.2.1")
	for name, args := range all {
		for _, more := range [][]string{{"--bogus"}, {"--timeout", "soon"}, {"--yes=maybe"}} {
			r := run(t, slices.Concat(args, more, []string{"--format", "json"})...).want(t, 2)
			if kind, _ := r.errorCode(t); kind != "usage" || r.has(t, outcomeTexts["not_sent"]).outcome(t) != "not_sent" {
				t.Errorf("%s %v: %s", name, more, r.stdout)
			}
		}
		run(t, append(args, "--bogus")...).want(t, 2).errHas(t, outcomeTexts["not_sent"])
		run(t, append(args, "--yes", "--format", "xml")...).want(t, 3).errHas(t, outcomeTexts["not_sent"])
	}
	run(t, "write", "192.0.2.1", "--format", "json").want(t, 2).has(t, `"outcome": "not_sent"`)
	for _, variable := range []string{"ETHERNETIPCTL_TIMEOUT", "ETHERNETIPCTL_PORT", "ETHERNETIPCTL_CONNECTED"} {
		t.Run(variable, func(t *testing.T) {
			t.Setenv(variable, "x")
			for name, args := range all {
				r := run(t, append(args, "--yes", "--format", "json")...).want(t, 3).has(t, variable)
				if kind, _ := r.errorCode(t); kind != "invalid_input" || r.outcome(t) != "not_sent" {
					t.Errorf("%s: %s", name, r.stdout)
				}
				run(t, append(args, "--yes")...).want(t, 3).errHas(t, outcomeTexts["not_sent"])
			}
			for _, args := range [][]string{
				{"identify", "192.0.2.1"}, {"assembly", "read", "192.0.2.1", "100"}, {"nope"}, {"version"},
				{"forward-open", "192.0.2.1", "--", "--config-data"}, {"io", "192.0.2.1", "--config", "151", "--output-size", "0"},
				{"io", "192.0.2.1", "--config-data=", "--output-sizes", "1"}, {"io", "192.0.2.1", "--output-size"},
				{"forward-open", "192.0.2.1", "--", "--config-data", "01"}, {"io", "192.0.2.1", "--", "--output-size=4"},
				{"io", "192.0.2.1", "--output-size-max", "4"}, {"io", "192.0.2.1", "--output-size-max=4", "--config-datas=01"},
				{"io", "192.0.2.1", "--output-size", "4", "--output-size", "0"}, {"io", "192.0.2.1", "--output-size=4", "--output-size=0x0"},
				{"io", "192.0.2.1", "--output-size", "00"}, {"io", "192.0.2.1", "--output-size=+0"},
				{"io", "192.0.2.1", "--config-data", "01", "--config-data="}, {"io", "192.0.2.1", "--input", "--output-size=4"},
			} {
				if r := run(t, append([]string{"--format", "json"}, args...)...).want(t, 3).has(t, variable); r.outcome(t) != "" {
					t.Errorf("%v: %s", args, r.stdout)
				}
			}
			for _, args := range [][]string{
				{"io", "192.0.2.1", "--output-data", "01"}, {"io", "192.0.2.1", "--output-data=0"}, {"io", "192.0.2.1", "--config-data", "00"},
				{"io", "192.0.2.1", "--output-size", "0", "--output-size", "4"}, {"io", "192.0.2.1", "--output-size", "0x4"},
				{"io", "192.0.2.1", "--output-size", "many"}, {"forward-open", "192.0.2.1", "--config-data=", "--config-data", "01"},
			} {
				if r := run(t, append([]string{"--format", "json"}, args...)...).want(t, 3).has(t, variable); r.outcome(t) != "not_sent" {
					t.Errorf("%v: %s", args, r.stdout)
				}
			}
		})
	}
}
