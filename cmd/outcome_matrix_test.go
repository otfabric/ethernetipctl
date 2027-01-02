// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
)

// answerCase is an answer to a change, and what becomes of the change with it.
type answerCase struct {
	name  string
	reply behaviour
	// exit and request are the exit code and the outcome of a change by a request (write, reset,
	// assembly write, tag write, tag write-many); connection is the outcome of a Forward_Open or
	// Forward_Close.
	exit                int
	request, connection string
	timeout             string // of the command, when the answer never comes
	why                 string // where it is not obvious
}

// extendedReply is a CIP reply with an extended status.
func extendedReply(service, status byte, extended ...uint16) []byte {
	b := []byte{service | 0x80, 0, status, byte(len(extended))}
	for _, x := range extended {
		b = binary.LittleEndian.AppendUint16(b, x)
	}
	return b
}

// routedService is the service that the data of SendRRData asks for: that of the message in an
// Unconnected_Send, when it is one.
func routedService(data []byte) byte {
	switch {
	case len(data) > 26 && data[16] == 0x52:
		return data[26]
	case len(data) > 16:
		return data[16]
	default:
		return 0
	}
}

// severalReplies is the data of the answer to a Multiple_Service_Packet.
func severalReplies(replies ...[]byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(len(replies)))
	at := 2 + 2*len(replies)
	for _, r := range replies {
		b = binary.LittleEndian.AppendUint16(b, uint16(at))
		at += len(r)
	}
	return append(b, bytes.Join(replies, nil)...)
}

func answerCases() []answerCase {
	const refused, unknown, written = "refused", "unknown", "written"
	raw := func(f func(data []byte) []byte) behaviour {
		return func(c net.Conn, h encapHeader, data []byte) bool {
			_, err := c.Write(reply(h, rrData(f(data))))
			return err == nil
		}
	}
	status := func(code byte, extended ...uint16) behaviour {
		return raw(func(data []byte) []byte { return extendedReply(routedService(data), code, extended...) })
	}
	byRouter := func(code byte, extended ...uint16) behaviour {
		return raw(func([]byte) []byte { return extendedReply(0x52, code, extended...) })
	}
	encapStatus := func(code uint32) behaviour {
		return func(c net.Conn, h encapHeader, _ []byte) bool {
			h.status = code
			_, err := c.Write(reply(h, nil))
			return err == nil
		}
	}
	all := []answerCase{
		// A general status of the target: it looked at the request and did not do it.
		{"0x02", status(0x02), 6, refused, refused, "", ""},
		{"0x08", status(0x08), 6, refused, refused, "", ""},
		{"0x0F", status(0x0F), 6, refused, refused, "", ""},
		{"0xFF/0x2104", status(0xFF, 0x2104), 6, refused, refused, "", "an offset beyond the end of the tag"},
		{"0xFF/0x2105", status(0xFF, 0x2105), 6, refused, refused, "", "elements beyond the end of the tag"},
		{"0xFF/0x2107", status(0xFF, 0x2107), 6, refused, refused, "", "another type than that of the tag"},
		// A general status that does not say so.
		{"0x01", status(0x01), 6, unknown, unknown, "", "a connection failed, maybe that on which the answer should have come"},
		{"0x06", status(0x06), 6, unknown, unknown, "", "a part was transferred"},
		{"0x07", status(0x07), 6, unknown, unknown, "", "the connection was lost with the request under way"},
		{"0x0A", status(0x0A), 6, unknown, unknown, "", "an attribute of a list failed, and others may not have"},
		{"0x11", status(0x11), 6, unknown, unknown, "", "the answer is too large: the request was carried out"},
		{"0x19", status(0x19), 6, unknown, unknown, "", "a value that was not saved may be in effect"},
		{"0x1D", status(0x1D), 6, unknown, unknown, "", "an attribute of a list failed, and others may not have"},
		{"0x1E", status(0x1E), 6, unknown, unknown, "", "an embedded service failed, and others may not have"},
		{"0x1F", status(0x1F), 6, unknown, unknown, "", "the vendor alone knows what it says"},
		{"0x22", status(0x22), 6, unknown, unknown, "", "the one who passed it on got an invalid answer"},
		{"0x27", status(0x27), 6, unknown, unknown, "", "an attribute that was not expected, among others"},
		{"0x2B", status(0x2B), 6, unknown, unknown, "", "an error of a device on the way"},
		{"0x30", status(0x30), 6, unknown, unknown, "", "a code without a meaning of its own"},
		{"0xFF", status(0xFF), 6, unknown, unknown, "", "the vendor alone knows what it says"},
		{"0xFF/0x2106", status(0xFF, 0x2106), 6, unknown, unknown, "", "as 0xFF"},
		// Success.
		{"0x00", raw(func(data []byte) []byte {
			b := extendedReply(routedService(data), 0)
			if routedService(data) == 0x0A {
				b = append(b, severalReplies(extendedReply(0x4D, 0), extendedReply(0x4D, 0))...)
			}
			return b
		}), 0, written, unknown, "", "a connection without its identifiers is none that can be told of"},
		{"0x00 of the router", byRouter(0x00), 6, unknown, unknown, "", "the answer is that of another service"},
		// What is no answer to the request.
		{"one octet", raw(func([]byte) []byte { return []byte{1} }), 6, unknown, unknown, "", ""},
		{"another service", raw(func([]byte) []byte { return extendedReply(0x33, 0) }), 6, unknown, unknown, "", ""},
		{"another service, refused", raw(func([]byte) []byte { return extendedReply(0x33, 8) }), 6, unknown, unknown, "", "what was refused is not the change"},
		{"cut", func(net.Conn, encapHeader, []byte) bool { return false }, 4, unknown, unknown, "", ""},
		{"cut in the answer", func(c net.Conn, h encapHeader, data []byte) bool {
			_, _ = c.Write(reply(h, rrData(extendedReply(routedService(data), 0)))[:30])
			return false
		}, 4, unknown, unknown, "", ""},
		{"silence", func(net.Conn, encapHeader, []byte) bool { return true }, 5, unknown, unknown, "2s", ""},
		{"another context", func(c net.Conn, h encapHeader, data []byte) bool {
			h.context[0] ^= 0xFF
			_, err := c.Write(reply(h, rrData(extendedReply(routedService(data), 0))))
			return err == nil
		}, 5, unknown, unknown, "2s", "the answer to an earlier request"},
		{"encapsulation 0x0001", encapStatus(0x01), 8, unknown, unknown, "", "the command is not supported, and the target may not be the one who says so"},
		{"encapsulation 0x0064", encapStatus(0x64), 6, unknown, unknown, "", ""},
	}
	// 0x01 with an extended status. For a connection it is how the Connection Manager refuses;
	// other requests have it from a device on the way, which cannot tell what the target did.
	for _, x := range []uint16{0x0100, 0x0106, 0x0107, 0x0205, 0x0206, 0x0311, 0x0312} {
		all = append(all, answerCase{fmt.Sprintf("0x01/0x%04X", x), status(0x01, x), 6, unknown, refused, "", "the Connection Manager alone refuses with it"})
	}
	for _, x := range []uint16{0x0203, 0x0204, 0x0207} {
		all = append(all, answerCase{fmt.Sprintf("0x01/0x%04X", x), status(0x01, x), 6, unknown, unknown, "", "passed on, and no answer came back"})
	}
	for _, x := range []uint16{0x0100, 0x0106, 0x0107, 0x0203, 0x0204, 0x0205, 0x0206, 0x0207, 0x0311, 0x0312} {
		all = append(all, answerCase{fmt.Sprintf("0x01/0x%04X of the router", x), byRouter(0x01, x), 6, unknown, unknown, "", "a router cannot tell what the target did"})
	}
	return all
}

// What becomes of each change with each answer, to the device itself and through a route. The
// two are the same, but for one answer.
func TestOutcomeMatrix(t *testing.T) {
	t.Parallel()
	cases := answerCases()
	runs := 0
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := startFakeDevice(t, c.reply)
			changes := unconfirmed(d.addr)
			if len(changes) != 12 {
				t.Errorf("%d changes", len(changes))
			}
			var wg sync.WaitGroup
			for _, name := range slices.Sorted(maps.Keys(changes)) {
				for _, route := range []string{"", "1/0"} {
					runs++
					args := slices.Concat(changes[name], []string{"--yes", "--format", "json", "--timeout", "20s"})
					if c.timeout != "" {
						args = append(args, "--timeout", c.timeout)
					}
					if route != "" {
						args = append(args, "--route", route)
					}
					wg.Go(func() {
						exit, want := c.exit, c.request
						if strings.HasPrefix(name, "forward-") || strings.HasPrefix(name, "io ") {
							want = c.connection
						}
						switch {
						case want != "written" && name == "tag write-many":
							exit = 7
						case want == "unknown" && exit == 0:
							exit = 6
						}
						r := run(t, args...)
						got := "written"
						switch m := r.json(t); {
						case m["error"] != nil:
							got = r.outcome(t)
						case m["tags"] != nil:
							got = outcomes(t, m)
							want += " " + want
						}
						if got != want || r.code != exit {
							t.Errorf("%s, route %q: %s, exit %d; want %s, exit %d (%s)\n%s", name, route, got, r.code, want, exit, c.why, r.stdout)
						}
					})
				}
			}
			wg.Wait()
		})
	}
	if len(cases) < 42 || runs < 42*12*2 {
		t.Errorf("only %d runs of %d answers", runs, len(cases))
	}
}

// In one answer for several tags each has its own outcome: what the target confirmed is written and
// what it refused is refused, whatever became of the others.
func TestOutcomeOfEachTag(t *testing.T) {
	ok, refused := extendedReply(0x4D, 0), extendedReply(0x4D, 0x0F)
	for name, c := range map[string]struct {
		status byte
		data   []byte
		want   string
	}{
		"one refused":            {0x1E, severalReplies(ok, refused), "written refused"},
		"the other refused":      {0x1E, severalReplies(refused, ok), "refused written"},
		"both refused":           {0x1E, severalReplies(refused, refused), "refused refused"},
		"a connection failure":   {0x1E, severalReplies(ok, extendedReply(0x4D, 1, 0x0204)), "written unknown"},
		"a part was transferred": {0x1E, severalReplies(extendedReply(0x4D, 6), refused), "unknown refused"},
		// An answer that contradicts itself confirms nothing.
		"another service":         {0x1E, severalReplies(ok, extendedReply(0x4C, 0)), "unknown unknown"},
		"one that is cut off":     {0x1E, severalReplies(ok, refused[:2]), "unknown unknown"},
		"one answer for two tags": {0x00, severalReplies(ok), "unknown unknown"},
	} {
		d := startFakeDevice(t, func(c2 net.Conn, h encapHeader, data []byte) bool {
			_, err := c2.Write(reply(h, rrData(append(extendedReply(routedService(data), c.status), c.data...))))
			return err == nil
		})
		for _, more := range [][]string{nil, {"--route", "1/0"}} {
			m := run(t, append(unconfirmed(d.addr)["tag write-many"], append(more, "--yes", "--format", "json")...)...).want(t, 7).json(t)
			if got := outcomes(t, m); got != c.want {
				t.Errorf("%s %v: %s, want %s\n%v", name, more, got, c.want, m)
			}
		}
	}
}

// cut is what a proxy does with the packet that has the change.
type cut int

const (
	cutNothing    cut = iota
	cutRequest        // the device does not get it
	cutReply          // the device gets it, and its answer does not come back
	cutInReply        // a part of the answer does
	cutAfterReply     // the session ends with it
)

// isChange tells whether the packet from the CLI has one of the requests of throughProxy.
func isChange(packet []byte) bool {
	at := 0
	switch {
	case len(packet) > 40 && packet[0] == 0x6F: // SendRRData
		if at = 40; packet[at] == 0x52 && len(packet) > 50 {
			at = 50
		}
	case len(packet) > 46 && packet[0] == 0x70: // SendUnitData, with a sequence count
		at = 46
	default:
		return false
	}
	return slices.Contains([]byte{0x0A, 0x10, 0x4D, 0x4E}, packet[at])
}

// throughProxy are changes, and how the device tells whether it has the new value.
var throughProxy = map[string]struct {
	look     []string
	was, now string
}{
	"write":              {[]string{"read", "", "@0xF5/1/8", "--type", "USINT"}, "USINT 1", "USINT 5"},
	"assembly write":     {[]string{"assembly", "read", "", "150"}, "00 00 00", "07 07 07"},
	"tag write":          {[]string{"tag", "read", "", "Count"}, "[0] 42", "[0] 7"},
	"tag write of a bit": {[]string{"tag", "read", "", "Flags"}, "[0] 0", "[0] 8"},
	"tag write-many":     {[]string{"tag", "read-many", "", "Count", "Flags"}, "DINT     42", "DINT     7"},
}

// A change of which the answer was lost on the way may have been carried out, whether the device
// has the new value or not; one that was confirmed has been.
func TestOutcomeThroughAProxy(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cut     cut
		name    string
		changed bool
		outcome string
	}{{cutNothing, "nothing", true, "written"}, {cutRequest, "the request", false, "unknown"}, {cutReply, "the answer", true, "unknown"}, {cutInReply, "a part of the answer", true, "unknown"}, {cutAfterReply, "what follows the answer", true, "written"}} {
		for _, more := range [][]string{nil, {"--route", "1/0"}, {"--connected"}, {"--connected", "--route", "1/0"}} {
			for name, check := range throughProxy {
				f := startFixture(t)
				var mu sync.Mutex
				sent := false // the change is under way: what comes back next is its answer
				p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
					mu.Lock()
					defer mu.Unlock()
					switch {
					case dir == "up" && isChange(b):
						sent = true
						if c.cut == cutRequest {
							return nil, false
						}
					case dir == "down" && sent && c.cut == cutReply:
						return nil, false
					case dir == "down" && sent && c.cut == cutInReply:
						return b[:len(b)-3], false
					case dir == "down" && sent && c.cut == cutAfterReply:
						return b, false
					}
					return b, true
				})
				r := run(t, slices.Concat(unconfirmed(p.addr)[name], more, []string{"--yes", "--format", "json"})...)
				m, got, want, exit := r.json(t), "written", c.outcome, 4
				if m["error"] != nil {
					got = r.outcome(t)
				} else if m["tags"] != nil {
					got, want, exit = outcomes(t, m), want+" "+want, 7
				}
				if c.outcome == "written" {
					exit = 0
				}
				if got != want || r.code != exit {
					t.Errorf("%s %v, cut %s: %s, exit %d; want %s, exit %d\n%s", name, more, c.name, got, r.code, want, exit, r.stdout)
				}
				look := slices.Clone(check.look)
				look[slices.Index(look, "")] = f.addr
				has := check.was
				if c.changed {
					has = check.now
				}
				run(t, look...).want(t, 0).has(t, has)
				mu.Lock()
				if !sent {
					t.Errorf("%s %v: no change went through the proxy", name, more)
				}
				mu.Unlock()
			}
		}
	}
}
