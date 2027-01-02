// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// acceptedReply is the answer of a target that carried out the request in the data of SendRRData.
func acceptedReply(data []byte) []byte {
	service := routedService(data)
	switch {
	case (service == 0x54 || service == 0x5B) && toConnectionManager(data):
		return forwardOpenReply(data)
	case service == 0x4E && toConnectionManager(data):
		fc := data[16+2+2*int(data[17]):]
		return append(append(extendedReply(service, 0), fc[2:10]...), 0, 0) // the triad, no application data
	case service == 0x0A:
		return append(extendedReply(service, 0), severalReplies(extendedReply(0x4D, 0), extendedReply(0x4D, 0))...)
	default:
		return extendedReply(service, 0)
	}
}

// aftermath is what becomes of a change that the target carried out.
type aftermath struct {
	// answer changes the answer, which is that of acceptedReply.
	answer func(answer []byte) []byte
	// lost ends the session with the answer, interrupt the command.
	lost, interrupt bool
	// full is a stdout that takes nothing.
	full bool
	// flags are more of them for io, and only says that the case is for io alone.
	flags []string
	only  bool
}

// A change that the target carried out is never "not sent" and never "refused", whatever happens
// after it: the session is lost, the answer is one that the command does not take, or something
// fails on this side. Of a connection it is told that it may be open, or that it is closed again.
func TestOutcomeOfAChangeThatWasCarriedOut(t *testing.T) {
	t.Parallel()
	// The answer to Forward_Open: 4 octets, the connection IDs, the triad, the intervals.
	set := func(at int, b ...byte) func([]byte) []byte {
		return func(answer []byte) []byte {
			if len(answer) >= 26 {
				copy(answer[at:], b)
			}
			return answer
		}
	}
	values := strings.TrimSuffix(strings.Repeat("1,", 900), ",")
	for name, after := range map[string]aftermath{
		"nothing":                       {},
		"the session is lost":           {lost: true},
		"interrupted":                   {interrupt: true},
		"interrupted, no session":       {interrupt: true, lost: true},
		"no room for the result":        {full: true},
		"no room, no session":           {full: true, lost: true},
		"an answer of one octet":        {answer: func([]byte) []byte { return []byte{1} }},
		"the answer of another service": {answer: func(b []byte) []byte { b[0] = 0xB3; return b }},
		"refused as another service":    {answer: func([]byte) []byte { return extendedReply(0x33, 8) }},
		"a cut answer":                  {answer: func(b []byte) []byte { return b[:len(b)-1] }},
		"no O->T connection ID":         {answer: set(4, 0, 0, 0, 0)},
		"no T->O connection ID":         {answer: set(8, 0, 0, 0, 0)},
		"another triad":                 {answer: set(12, 0xEE, 0xEE, 0xEE, 0xEE)},
		"no O->T interval":              {answer: set(20, 0, 0, 0, 0)},
		"a longer O->T interval":        {answer: set(20, 0xFF, 0xFF, 0xFF, 0xFF)},
		"no T->O interval":              {answer: set(24, 0, 0, 0, 0)},
		"no multicast address":          {flags: []string{"--multicast"}, only: true},
		"no multicast address, lost":    {flags: []string{"--multicast"}, only: true, lost: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			changes := unconfirmed("ADDR")
			changes["tag write in parts"] = []string{"tag", "write", "ADDR", "Arr", "--type", "DINT", "--value", values}
			// Two commands at once: what io closes after a lost answer has a second, and forty commands
			// together take longer than that on a slow machine.
			turn := make(chan struct{}, 2)
			var wg sync.WaitGroup
			for _, change := range slices.Sorted(maps.Keys(changes)) {
				isIO := strings.HasPrefix(change, "io ")
				if after.only && !isIO {
					continue
				}
				for _, more := range [][]string{nil, {"--route", "1/0"}} {
					for _, format := range []string{"text", "json"} {
						ctx, cancel := context.WithCancel(t.Context())
						var done atomic.Int64
						d := startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
							answer := acceptedReply(data)
							if h.command != 0x6F || len(answer) == 0 {
								return true
							}
							if done.Add(1) > 1 && toConnectionManager(data) { // closes the connection
								_, err := c.Write(reply(h, rrData(answer)))
								return err == nil
							}
							if after.answer != nil {
								answer = after.answer(answer)
							}
							_, err := c.Write(reply(h, rrData(answer)))
							if after.interrupt {
								cancel()
							}
							return err == nil && !after.lost
						})
						args := slices.Concat(changes[change], more, []string{"--yes", "--timeout", "20s", "--format", format})
						args[slices.Index(args, "ADDR")] = d.addr
						if isIO {
							args = append(append(args, after.flags...), "--duration", "50ms")
						}
						wg.Go(func() {
							turn <- struct{}{}
							defer func() { <-turn }()
							defer cancel()
							var stdout, stderr bytes.Buffer
							var w io.Writer = &stdout
							if after.full {
								w = fullOutput{}
							}
							code := Run(ctx, args, w, &stderr)
							what, said := fmt.Sprintf("%s %v %s, exit %d", change, more, format, code), stdout.String()+stderr.String()
							if done.Load() == 0 {
								t.Errorf("%s: nothing was carried out\n%s", what, said)
							}
							for _, wrong := range []string{"not_sent", "the change was not sent", `"refused"`, outcomeTexts["refused"]} {
								if strings.Contains(said, wrong) {
									t.Errorf("%s: %q\n%s", what, wrong, said)
								}
							}
							isOpen := isIO || strings.HasPrefix(change, "forward-open")
							unknown := strings.Contains(said, outcomeTexts["unknown"])
							each := change == "tag write-many" && strings.Contains(said, "unknown") // at each tag
							if code != 0 && !unknown && !each && !strings.Contains(said, outcomeTexts["written"]) {
								t.Errorf("%s: no outcome\n%s", what, said)
							}
							// io closes what an open without a usable answer opened, and each close is answered here.
							mayBe, closed := strings.Contains(said, "may be open") || strings.Contains(said, "may still be open"), strings.Contains(said, "the target should not hold the connection; ")
							if isOpen && unknown && code != 10 && (mayBe == isIO || closed != isIO || !closesItText.MatchString(said)) {
								t.Errorf("%s: may be open %t, closed again %t\n%s", what, mayBe, closed, said)
							}
						})
					}
				}
			}
			wg.Wait()
		})
	}
}
