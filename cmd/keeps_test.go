// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"io"
	"net"
	"regexp"
	"slices"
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
		k.held = slices.Clone(body[10:18])
		if k.silent {
			return nil
		}
		return forwardOpenReply(data)
	case 0x4E:
		if k.deaf {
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
		"--rpi", "10ms", "--timeout-multiplier", "0", "--io-address", "127.0.0.1:0", "--timeout", "1s"}, more)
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
	open := append([]string{"forward-open", "ADDR", "--timeout", "1s"}, connArgs("152")...)
	for name, c := range map[string]struct {
		silent, deaf bool
		args         []string
		code         int
	}{
		"io, no answer to its open":                 {true, false, keptArgs("ADDR"), 5},
		"io, no close":                              {false, true, keptArgs("ADDR"), 5},
		"forward-open, no answer to its open":       {true, false, open, 5},
		"forward-open, no answer to its close":      {false, true, open, 5},
		"forward-open --keep, no room for a result": {false, false, append(slices.Clone(open), "--keep"), 10},
	} {
		for _, format := range []string{"text", "table", "json"} {
			t.Run(name+" "+format, func(t *testing.T) {
				t.Parallel()
				k := startKeeper(t, c.silent, c.deaf)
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
