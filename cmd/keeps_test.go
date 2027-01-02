// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// keeper is a target that keeps the connection of an originator until that closes it, also after it
// timed out, and refuses one of another until then. It sends no input.
type keeper struct {
	*fakeDevice
	mu   sync.Mutex
	held []byte // the triad
	// silent carries a Forward_Open out and does not answer it; deaf does neither with a
	// Forward_Close.
	silent, deaf bool
	// hears is the number of the Forward_Close from which on it is not deaf any more, 0 for never.
	hears, closes int
	// late is set for a Forward_Open that comes after the Forward_Close that was sent after it: that
	// finds nothing, and the connection is opened then, without an answer. coming is its triad.
	late   bool
	coming []byte
}

func startKeeper(t *testing.T, silent, deaf bool) *keeper {
	k := &keeper{silent: silent, deaf: deaf}
	k.fakeDevice = startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
		answer := k.answer(data)
		if answer == nil {
			return true
		}
		_, err := c.Write(reply(h, rrData(answer)))
		return err == nil
	})
	return k
}

func (k *keeper) answer(data []byte) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	service := routedService(data)
	body := data[16+2+2*int(data[17]):]
	switch service {
	case 0x54:
		if k.held != nil && !bytes.Equal(k.held, body[10:18]) {
			return extendedReply(service, 1, 0x0106) // ownership conflict
		}
		if k.late {
			k.coming = slices.Clone(body[10:18])
			return nil
		}
		k.held = slices.Clone(body[10:18])
		if k.silent {
			return nil
		}
		return forwardOpenReply(data)
	case 0x4E:
		if k.coming != nil {
			k.held, k.coming, k.late = k.coming, nil, false
			return extendedReply(service, 1, 0x0107)
		}
		if k.closes++; k.deaf && (k.hears == 0 || k.closes < k.hears) {
			return nil
		}
		if !bytes.Equal(k.held, body[2:10]) {
			return extendedReply(service, 1, 0x0107) // connection not found
		}
		k.held = nil
		return append(append(extendedReply(service, 0), body[2:10]...), 0, 0)
	default:
		return extendedReply(service, 0x08)
	}
}

// hear ends silent and deaf.
func (k *keeper) hear() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.silent, k.deaf = false, false
}

func (k *keeper) isHeld() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.held != nil
}

// keptArgs are the flags of an io whose connection times out after 40 ms without input.
func keptArgs(addr string, more ...string) []string {
	return slices.Concat([]string{"io", addr, "--config", "151", "--output", "152", "--input", "100", "--input-size", "32",
		"--rpi", "10ms", "--timeout-multiplier", "0", "--io-address", "127.0.0.1:0", "--timeout", patience.String()}, more)
}

// The two places with the numbers that forward-close needs.
var (
	closesItText = regexp.MustCompile(`forward-close --yes --connection-serial (\d+) --originator-vendor (\d+) --originator-serial (\d+), with the same --route and path flags, closes it`)
	triadText    = regexp.MustCompile(`^I/O connection to .*, triad serial (\d+) vendor (\d+) originator (\d+), path `)
)

// What a command says of a connection that it may leave is enough to close it, when the target keeps
// it: another run is refused before that, and not after.
func TestAConnectionThatIsKeptCanBeClosed(t *testing.T) {
	t.Parallel()
	open := append([]string{"forward-open", "ADDR", "--timeout", patience.String()}, connArgs("152")...)
	for name, c := range map[string]struct {
		silent, deaf, late bool
		args               []string
		code               int
	}{
		"io, no answer to its open and close":       {true, true, false, keptArgs("ADDR"), 5},
		"io, its open comes after its close":        {false, false, true, keptArgs("ADDR"), 5},
		"io, no close":                              {false, true, false, keptArgs("ADDR"), 5},
		"forward-open, no answer to its open":       {true, false, false, open, 5},
		"forward-open, no answer to its close":      {false, true, false, open, 5},
		"forward-open --keep, no room for a result": {false, false, false, append(slices.Clone(open), "--keep"), 10},
	} {
		for _, format := range []string{"text", "table", "json"} {
			t.Run(name+" "+format, func(t *testing.T) {
				t.Parallel()
				k := startKeeper(t, c.silent, c.deaf)
				k.late = c.late
				args := append(slices.Clone(c.args), "--format", format)
				args[1] = k.addr
				var out, stderr bytes.Buffer
				stdout := io.Writer(&out)
				if c.code == 10 {
					stdout = fullOutput{}
				}
				r := result{code: Run(t.Context(), args, stdout, &stderr), stdout: out.String(), stderr: stderr.String()}.want(t, c.code)
				if !k.isHeld() {
					t.Fatal("the target has no connection")
				}
				run(t, keptArgs(k.addr)...).want(t, 6).errHas(t, "0x0106")
				k.hear()
				numbers := closesItText.FindStringSubmatch(r.stdout + r.stderr)
				if numbers == nil { // io says them when it has its connection
					numbers = triadText.FindStringSubmatch(r.stderr)
				}
				if numbers == nil {
					t.Fatalf("no triad in\n%s%s", r.stdout, r.stderr)
				}
				run(t, "forward-close", k.addr, "--config", "151", "--output", "152", "--input", "100", "--yes",
					"--connection-serial", numbers[1], "--originator-vendor", numbers[2], "--originator-serial", numbers[3]).want(t, 0)
				if k.isHeld() {
					t.Error("the connection is still there")
				}
				run(t, keptArgs(k.addr)...).want(t, 5) // it gets in, and there is no input
			})
		}
	}
}

// The scanner closes what a Forward_Open without an answer may have opened. When that is answered, at
// once or later, the next run gets in. That is not sure, as the close can come before the open: the
// numbers are told of with that reservation.
func TestIOClosesWhatAnOpenWithoutAnAnswerOpened(t *testing.T) {
	t.Parallel()
	for _, hears := range []int{1, 2} {
		for _, format := range []string{"text", "json"} {
			t.Run(fmt.Sprintf("close %d %s", hears, format), func(t *testing.T) {
				t.Parallel()
				k := startKeeper(t, true, true)
				k.hears = hears
				r := run(t, keptArgs(k.addr, "--format", format)...).want(t, 5)
				if k.isHeld() || k.closes != hears {
					t.Errorf("held %t after %d closes", k.isHeld(), k.closes)
				}
				// The whole of it: what the library says of its first close is not for the user any more.
				numbers := regexp.MustCompile(`^opening .*: triad serial (\d+) vendor (\d+) originator (\d+)\n`).FindStringSubmatch(r.stderr)
				if numbers == nil {
					t.Fatalf("no numbers\n%s", r.stderr)
				}
				want := fmt.Sprintf("timeout: no answer from the target: timeout: context deadline exceeded; "+
					"the Forward_Close after it was answered, so that the target should not hold the connection; if it refuses others with 0x0106, "+
					"forward-close --yes --connection-serial %s --originator-vendor %s --originator-serial %s, with the same --route and path flags, closes it", numbers[1], numbers[2], numbers[3])
				got := strings.TrimPrefix(r.stderr, numbers[0])
				if format == "json" {
					got = fmt.Sprintf("error: %v (", r.lines(t)[0]["error"].(map[string]any)["message"])
				}
				if got = strings.TrimSuffix(strings.TrimPrefix(got, "error: "), "\n"); strings.TrimSuffix(got, " (") != want {
					t.Errorf("got  %s\nwant %s", got, want)
				}
				k.hear()
				run(t, keptArgs(k.addr)...).want(t, 5) // and not 6
			})
		}
	}
}

// With an answer after which the scanner sends no Forward_Close, and that settles nothing, the
// numbers are told of.
func TestIOTellsWhatAnOpenThatTimedOutMayLeave(t *testing.T) {
	t.Parallel()
	d := startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
		_, err := c.Write(reply(h, rrData(extendedReply(routedService(data), 1, 0x0203)))) // connection timed out
		return err == nil
	})
	r := run(t, keptArgs(d.addr)...).want(t, 6).errHas(t, "; the connection may be open at the target")
	if n := d.requests.Load(); n != 1 || !closesItText.MatchString(r.stderr) {
		t.Errorf("%d requests\n%s", n, r.stderr)
	}
}
