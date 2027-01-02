// SPDX-License-Identifier: MIT

package cmd

import (
	"strings"
	"testing"
)

// An I/O connection that timed out is closed at the target, which may keep it: the next run is
// another originator, and gets in.
func TestIOClosesAConnectionThatTimedOut(t *testing.T) {
	waits(t)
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
	waits(t)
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
