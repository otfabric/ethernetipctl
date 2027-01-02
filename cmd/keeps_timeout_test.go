// SPDX-License-Identifier: MIT

package cmd

import (
	"net"
	"strings"
	"testing"
)

// An I/O connection that timed out is closed at the target, which may keep it: the next run is
// another originator, and gets in.
func TestIOClosesAConnectionThatTimedOut(t *testing.T) {
	t.Parallel()
	k := startKeeper(t, false, false)
	for range 3 {
		r := run(t, keptArgs(k.addr)...).want(t, 5).errHas(t, "error: timeout")
		if k.isHeld() || strings.Contains(r.stderr, "may still be open") {
			t.Fatalf("held %t\n%s", k.isHeld(), r.stderr)
		}
	}
}

// When the close of a connection that timed out has no answer, that is told of in every format, and
// the exit code is that of the timeout.
func TestIOTellsOfATimedOutConnectionThatIsNotClosed(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"text", "table", "json"} {
		k := startKeeper(t, false, true)
		r := run(t, keptArgs(k.addr, "--format", format)...).want(t, 5)
		r.errHas(t, "\nthe connection may still be open at the target, which can keep it until it is closed: ", "(forward-close --yes --connection-serial ")
		if format != "json" {
			if r.stdout != "" {
				t.Errorf("%s: stdout\n%s", format, r.stdout)
			}
			continue
		}
		lines := r.lines(t)
		if len(lines) != 2 || lines[0]["close_error"] == nil || lines[0]["connection"] == nil || lines[1]["error"] == nil {
			t.Errorf("records\n%s", r.stdout)
		}
	}
}

// Of a session that the target resets before it answers the close, and that cannot be opened again, the
// reason is said why it cannot. The library ends its attempts a moment before the timeout, to know the
// reason in time. A machine that stops this process for longer than that moment leaves the command with
// the general statement, which is as true: then, and only then, the test looks again, a few times.
// Which statement belongs to which error is the subject of TestCloseErrorSaysWhatBecameOfTheClose.
func TestIOTellsWhyThereIsNoOtherSession(t *testing.T) {
	t.Parallel()
	const lost = "the connection to the target was lost before it answered Forward_Close, and "
	closeError := func(then func(*fakeDevice)) any {
		device := make(chan *fakeDevice, 1)
		d := startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
			if routedService(data) == 0x54 {
				_, err := c.Write(reply(h, rrData(forwardOpenReply(data))))
				return err == nil
			}
			then(<-device)
			_ = c.(*net.TCPConn).SetLinger(0) // its close is a reset
			return false
		})
		device <- d
		return run(t, keptArgs(d.addr, "--format", "json")...).want(t, 5).lines(t)[0]["close_error"]
	}
	for want, then := range map[string]func(*fakeDevice){
		"the target cannot be reached (connection refused)":                                func(d *fakeDevice) { _ = d.l.Close() },
		"there is no session with the target (no answer within " + patience.String() + ")": func(d *fakeDevice) { d.noSession.Store(true) },
	} {
		got := closeError(then)
		for more := 4; more > 0 && got == "the target did not answer Forward_Close within "+patience.String(); more-- {
			got = closeError(then)
		}
		if got != lost+want {
			t.Errorf("close_error %q\nwant %q", got, lost+want)
		}
	}
}
