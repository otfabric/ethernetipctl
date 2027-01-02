// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/server"
)

// unread is a stderr or stdout that nobody reads until read is called.
type unread struct {
	syncBuffer
	gate chan struct{}
	read func()
}

func newUnread(t *testing.T) *unread {
	u := &unread{gate: make(chan struct{})}
	u.read = sync.OnceFunc(func() { close(u.gate) })
	t.Cleanup(u.read)
	return u
}

func (u *unread) Write(p []byte) (int, error) {
	<-u.gate
	return u.syncBuffer.Write(p)
}

// closings tells of the connections and sessions that end at the target.
type closings struct {
	counters
	closed chan error
	gone   chan struct{}
}

func newClosings() *closings {
	return &closings{closed: make(chan error, 8), gone: make(chan struct{}, 8)}
}

func (c *closings) OnConnectionClosed(_ net.Addr, _ ethernetip.ConnectionInfo, err error) {
	c.closed <- err
}
func (c *closings) OnDisconnect(net.Addr, error) { c.gone <- struct{}{} }

// within waits for c in a test whose command could wait for good.
func within[T any](t *testing.T, what string, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(time.Minute):
		t.Fatalf("%s did not come", what)
		panic("unreachable")
	}
}

// connArgs are the flags of an I/O connection, for forward-open.
func connArgs(output string) []string {
	a := ioArgs(output, "0")[2:] // without "io ADDR"
	return a[:len(a)-2]          // nor --io-address
}

// What a command says on stderr holds nothing at the target: an I/O connection with outputs is
// closed at its end, also when nobody has read a line since it was opened, and with --debug.
func TestOutputsEndBeforeAnyoneReadsStderr(t *testing.T) {
	t.Parallel()
	for name, more := range map[string][]string{
		"duration": {"--duration", "200ms"},
		"count":    {"--count", "1"},
		"debug":    {"--duration", "200ms", "--debug"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newClosings()
			f := startFixture(t, server.WithMetrics(m))
			stderr := newUnread(t)
			var stdout syncBuffer
			args := slices.Concat([]string{"io", f.addr}, ioArgs("150", "32", "--yes", "--output-data", strings.Repeat("11", 32))[2:], more)
			done := make(chan int, 1)
			go func() { done <- Run(t.Context(), args, &stdout, stderr) }()
			if err := within(t, "the close of the connection", m.closed); err != nil {
				t.Errorf("the target closed it with %v", err)
			}
			// The command ends too: its stream is complete.
			if code := within(t, "the end of the command", done); code != 0 {
				t.Errorf("exit %d", code)
			}
			stderr.read()
			eventually(t, "the summary", func() bool { return strings.Contains(stderr.String(), "sample(s) written") })
			if !strings.Contains(stderr.String(), "I/O connection to ") {
				t.Errorf("stderr:\n%s", stderr.String())
			}
		})
	}
}

// The same for the other commands that say something while they have a session or a connection.
func TestConnectionsEndBeforeAnyoneReadsStderr(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"tag watch":               {"tag", "watch", "ADDR", "Count", "--count", "2", "--interval", "100ms", "--connected"},
		"tag watch --debug":       {"tag", "watch", "ADDR", "Count", "--count", "2", "--interval", "100ms", "--connected", "--debug"},
		"forward-open --debug":    append([]string{"forward-open", "ADDR", "--debug"}, connArgs("152")...),
		"session --debug":         {"session", "ADDR", "--connected", "--debug"},
		"tag write --debug":       {"tag", "write", "ADDR", "Count", "--type", "DINT", "--value", "1", "--yes", "--connected", "--debug"},
		"a result that is no use": {"tag", "read", "ADDR", "NoSuchTag", "--connected", "--debug"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newClosings()
			f := startFixture(t, server.WithMetrics(m))
			args := slices.Clone(args)
			args[slices.Index(args, "ADDR")] = f.addr
			stderr := newUnread(t)
			var stdout syncBuffer
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan int, 1)
			go func() { done <- Run(ctx, args, &stdout, stderr) }()
			if err := within(t, "the close of the connection", m.closed); err != nil {
				t.Errorf("the target closed it with %v", err)
			}
			within(t, "the end of the session", m.gone)
			cancel() // a command that is no stream waits for its reader until then
			within(t, "the end of the command", done)
		})
	}
}

// afterwards is a context that is interrupted for whoever asks once it is set, and not for who waits
// already.
type afterwards struct {
	context.Context
	set atomic.Bool
}

func (a *afterwards) Done() <-chan struct{} {
	if !a.set.Load() {
		return a.Context.Done()
	}
	c := make(chan struct{})
	close(c)
	return c
}

func (a *afterwards) Err() error {
	if a.set.Load() {
		return context.Canceled
	}
	return a.Context.Err()
}

// An interrupt between the opening of a connection and its closing leaves none at the target.
func TestForwardOpenClosesAfterAnInterrupt(t *testing.T) {
	m := newClosings()
	f := startFixture(t, server.WithMetrics(m))
	for _, more := range [][]string{nil, {"--config-data", "01020304050607080910", "--yes"}} {
		ctx := &afterwards{Context: t.Context()}
		p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
			if dir == "down" && len(b) > 40 && b[0] == 0x6F && b[40] == 0xD4 { // the answer to Forward_Open
				ctx.set.Store(true)
			}
			return b, true
		})
		var stdout, stderr syncBuffer
		code := Run(ctx, slices.Concat([]string{"forward-open", p.addr, "--format", "json"}, connArgs("152"), more), &stdout, &stderr)
		r := result{code: code, stdout: stdout.String(), stderr: stderr.String()}.want(t, 130)
		r.has(t, "interrupted: the connection was opened, and closed again")
		if got := r.json(t)["error"].(map[string]any)["outcome"]; more != nil && got != "written" || more == nil && got != nil {
			t.Errorf("%v: outcome %v", more, got)
		}
		if err := within(t, "the close of the connection", m.closed); err != nil {
			t.Errorf("the target closed it with %v", err)
		}
	}
}

// forwardOpenReply accepts the Forward_Open in the data of a request.
func forwardOpenReply(data []byte) []byte {
	fo := data[16+2+2*int(data[17]):] // after the service and the path
	b := extendedReply(data[16], 0)
	b = append(b, 1, 0, 0, 0)                    // O->T connection ID
	b = append(b, fo[6:10]...)                   // T->O connection ID
	b = append(b, fo[10:18]...)                  // the triad
	b = append(b, fo[22:26]...)                  // O->T API
	return append(append(b, fo[28:32]...), 0, 0) // T->O API, no application data
}

// A connection that may be left at the target is told of, with what closes it: when the
// Forward_Open has no answer, and when the Forward_Close has none, within the timeout, and after an
// interrupt too.
func TestForwardOpenTellsWhatItMayLeave(t *testing.T) {
	t.Parallel()
	var opens atomic.Int64
	// A target that answers nothing, or Forward_Open only: closing is then called when the
	// Forward_Close is there.
	answers := func(t *testing.T, closing func()) *fakeDevice {
		return startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
			if closing == nil {
				return true
			}
			switch routedService(data) {
			case 0x54:
				_, err := c.Write(reply(h, rrData(forwardOpenReply(data))))
				opens.Add(1)
				return err == nil
			case 0x4E:
				closing()
			}
			return true
		})
	}
	args := func(addr string, more ...string) []string {
		return slices.Concat([]string{"forward-open", addr, "--format", "json", "--connection-serial", "4711", "--originator-serial", "99", "--timeout", patience.String()}, connArgs("152"), more)
	}
	const closes = "(forward-close --yes --connection-serial 4711 --originator-vendor 65535 --originator-serial 99, with the same --route and path flags, closes it)"

	for name, more := range map[string][]string{"": nil, "with configuration data": {"--config-data", "0102", "--yes"}} {
		r := run(t, args(answers(t, nil).addr, more...)...).want(t, 5)
		r.has(t, "; the connection may be open at the target, which can keep it until it is closed "+closes)
		if got := r.json(t)["error"].(map[string]any)["outcome"]; name != "" && got != "unknown" || name == "" && got != nil {
			t.Errorf("%s: outcome %v", name, got)
		}
	}
	run(t, args(answers(t, func() {}).addr)...).want(t, 5).
		has(t, "the connection was opened and may still be open at the target, which can keep it until it is closed: Forward_Close failed: timeout", closes)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	start := time.Now()
	runCtx(t, ctx, args(answers(t, cancel).addr)...).want(t, 5).
		has(t, "the connection was opened and may still be open at the target, which can keep it until it is closed", closes)
	if d := time.Since(start); d < patience {
		t.Errorf("after an interrupt the close waited %v for its answer", d)
	}
	if opens.Load() != 2 {
		t.Errorf("%d connections", opens.Load())
	}

	// A refusal leaves nothing, and says nothing of the sort.
	f := startFixture(t)
	if r := run(t, append([]string{"forward-open", f.addr}, connArgs("777")...)...).want(t, 6); strings.Contains(r.stderr, "may be open") {
		t.Errorf("%s", r.stderr)
	}
	// io tells of the triad that its Forward_Open had.
	run(t, append([]string{"io", answers(t, nil).addr, "--timeout", patience.String()}, ioArgs("152", "0")[2:]...)...).want(t, 5).
		errHas(t, "; the connection may be open at the target, which can keep it until it is closed (forward-close --yes --connection-serial ")
}

// io says so when the close of its connection had no answer. The stream is complete all the same.
func TestIOTellsOfACloseWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
		if dir == "up" && len(b) > 40 && b[0] == 0x6F && b[40] == 0x4E {
			return nil, true // the Forward_Close does not arrive
		}
		return b, true
	})
	r := run(t, append([]string{"io", p.addr, "--timeout", patience.String(), "--count", "1"}, ioArgs("152", "0")[2:]...)...).want(t, 0)
	r.errHas(t, "1 sample(s) written", "\nthe connection may still be open at the target, which can keep it until it is closed: the target did not answer Forward_Close within "+patience.String()+" (forward-close ")
	// The numbers that close it, then those of the open connection, the summary, and this.
	if n := strings.Count(r.stderr, "\n"); n != 4 {
		t.Errorf("%d lines:\n%s", n, r.stderr)
	}
	// JSON has a last record of it, with the connection that the first one names.
	r = run(t, append([]string{"io", p.addr, "--timeout", patience.String(), "--count", "1", "--format", "json"}, ioArgs("152", "0")[2:]...)...).want(t, 0)
	lines := r.lines(t)
	if len(lines) != 2 {
		t.Fatalf("%d records\n%s", len(lines), r.stdout)
	}
	first, last := lines[0], lines[1]
	serial := first["connection"].(map[string]any)["connection_serial"]
	r.errHas(t, fmt.Sprintf(", triad serial %v vendor 65535 originator ", serial))
	if !reflect.DeepEqual(first["connection"], last["connection"]) || last["close_error"] != "the target did not answer Forward_Close within "+patience.String() || last["seq"] != nil ||
		!strings.HasPrefix(fmt.Sprint(last["closes_it"]), fmt.Sprintf("forward-close --yes --connection-serial %v ", serial)) {
		t.Errorf("records\n%s", r.stdout)
	}
}

// Why the close had no success is said of the target: that it is gone, and not what the command had
// running at that moment.
func TestIOTellsThatTheTargetIsGone(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	listener := make(chan net.Listener, 1)
	p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
		if dir == "up" && len(b) > 40 && b[0] == 0x6F && b[40] == 0x4E {
			_ = (<-listener).Close() // nor does it take another session
			return nil, false
		}
		return b, true
	})
	listener <- p.l
	r := run(t, append([]string{"io", p.addr, "--timeout", patience.String(), "--count", "1", "--format", "json"}, ioArgs("152", "0")[2:]...)...).want(t, 0)
	lines := r.lines(t)
	if got := fmt.Sprint(lines[len(lines)-1]["close_error"]); got != "the connection to the target was lost before it answered Forward_Close, and the target cannot be reached (connection refused)" {
		t.Errorf("close_error %q", got)
	}
}

// The numbers that close the connection are on stderr before it is asked for, in every format: the
// process may end at any moment from there on.
func TestIOTellsItsTriadBeforeItOpens(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"text", "table", "json"} {
		var stderr syncBuffer
		said := make(chan string, 1)
		d := startFakeDevice(t, func(_ net.Conn, _ encapHeader, data []byte) bool {
			if service := routedService(data); service == 0x54 {
				body := data[16+2+2*int(data[17]):]
				said <- fmt.Sprintf("triad serial %d vendor %d originator %d\n%s", binary.LittleEndian.Uint16(body[10:]),
					binary.LittleEndian.Uint16(body[12:]), binary.LittleEndian.Uint32(body[14:]), stderr.String())
			}
			return false
		})
		code := Run(t.Context(), append([]string{"io", d.addr, "--timeout", "5s", "--format", format}, ioArgs("152", "0")[2:]...), io.Discard, &stderr)
		triad, before, _ := strings.Cut(<-said, "\n")
		if want := "opening an I/O connection to " + d.addr + ": " + triad + "\n"; before != want || code != 4 {
			t.Errorf("%s: exit %d, stderr before the connection %q, want %q", format, code, before, want)
		}
	}
}

// The close of io has --timeout for its answer, as every request.
func TestIOWaitsForTheAnswerToItsClose(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	var asked time.Time
	p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
		if dir == "up" && len(b) > 40 && b[0] == 0x6F && b[40] == 0x4E {
			asked = time.Now()
			time.Sleep(5500 * time.Millisecond) // more than the 5 s that the library has by itself
		}
		return b, true
	})
	r := run(t, append([]string{"io", p.addr, "--timeout", "25s", "--count", "1"}, ioArgs("152", "0", "--rpi", "100ms")[2:]...)...).want(t, 0)
	if strings.Contains(r.stderr, "may still be open") || asked.IsZero() {
		t.Errorf("%s", r.stderr)
	}
}

// A target that answers to the close that it has no such connection, because it timed out there,
// keeps none: nothing is said of one.
func TestAConnectionThatTheTargetEndedIsNotOpen(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
		if dir == "up" && len(b) > 40 && b[0] == 0x6F && b[40] == 0x4E {
			b = bytes.Clone(b)
			b[24+16+2+2*int(b[41])+2] ^= 1 // the serial number, of no connection
		}
		return b, true
	})
	r := run(t, append([]string{"io", p.addr, "--count", "1", "--format", "json"}, ioArgs("152", "0")[2:]...)...).want(t, 0)
	if strings.Contains(r.stderr, "open at the target") || len(r.lines(t)) != 1 {
		t.Errorf("io:\n%s%s", r.stdout, r.stderr)
	}
	run(t, append([]string{"forward-open", p.addr}, connArgs("152")...)...).want(t, 6).
		errHas(t, "the connection was opened, and the target does not have it any more: Forward_Close failed: ", "0x0107")
}

// structs is a tag server whose structures contradict what it says of them.
func contradicting(t *testing.T) *fixture {
	t.Helper()
	f := startFixture(t)
	dint := logix.NewAtomicType(cip.TypeDINT, 0, 0)
	for i, x := range []logix.Template{
		{Name: "Handle", Handle: 0xB001, Size: 4, Members: []logix.Member{{Name: "a", Type: dint}}},
		{Name: "Size", Handle: 0xB002, Size: 4, Members: []logix.Member{{Name: "a", Type: dint}}},
		{Name: "T" + odd, Handle: 0xB003, Size: 4, Members: []logix.Member{{Name: "a", Type: dint}}},
	} {
		x.ID = uint16(0x200 + i)
		must(t, f.tags.AddTemplate(x))
		must(t, f.tags.AddStructTag(fmt.Sprintf("S%d", i), x.ID))
	}
	return f
}

// Of a structure whose value and template do not go together nothing is decoded. That is no mistake
// of the command line: exit 6, and one line on stderr whatever the names are.
func TestDecodeOfAContradiction(t *testing.T) {
	f := contradicting(t)
	for name, c := range map[string]struct {
		tag    string
		change func(service byte, b []byte)
	}{
		// The definition of a template begins with its member: info, type and offset.
		"another handle":              {"S0", func(s byte, b []byte) { swapHandle(s, b, 0xB001) }},
		"a member beyond its size":    {"S1", func(s byte, b []byte) { moveMember(s, b) }},
		"another handle and odd name": {"S2", func(s byte, b []byte) { swapHandle(s, b, 0xB003) }},
	} {
		t.Run(name, func(t *testing.T) {
			p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
				if dir == "down" && len(b) > 44 && b[0] == 0x6F {
					c.change(b[40]&0x7F, b[44:])
				}
				return b, true
			})
			r := run(t, "tag", "decode", p.addr, c.tag, "--format", "json").want(t, 6)
			if kind, code := r.errorCode(t); kind != "protocol" || code != "protocol_violation" {
				t.Errorf("%s %s\n%s", kind, code, r.stdout)
			}
			r = run(t, "tag", "decode", p.addr, c.tag).want(t, 6)
			if strings.Count(r.stderr, "\n") != 1 || !strings.HasPrefix(r.stderr, "error: protocol error: ") || len(unprintable(r.stderr)) > 0 {
				t.Errorf("stderr %q", r.stderr)
			}
			if r = run(t, "tag", "decode", p.addr, c.tag, "--debug").want(t, 6); strings.Contains(r.stderr, "\nerror: x") || strings.Contains(r.stderr, "x\tb") {
				t.Errorf("stderr %q", r.stderr)
			}
		})
	}
}

// swapHandle changes the handle of a structure in the answer to Read_Tag.
func swapHandle(service byte, b []byte, handle uint16) {
	if service == 0x4C && len(b) >= 4 && b[0] == 0xA0 && b[1] == 0x02 && binary.LittleEndian.Uint16(b[2:]) == handle {
		b[2] ^= 0x40
	}
}

// moveMember moves the first member of a definition, a DINT, in the answer to Read_Template.
func moveMember(service byte, b []byte) {
	if service == 0x4C && len(b) >= 8 && binary.LittleEndian.Uint16(b[2:]) == 0x00C4 && binary.LittleEndian.Uint32(b[4:]) == 0 {
		b[4] = 2
	}
}

// The name of a type stands at every tag of it: one that is too long for that is its number there,
// and whole in `tag types`.
func TestTagListWithALongTypeName(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	long, edge := strings.Repeat("N", 60_000), strings.Repeat("E", 256)
	dint := []logix.Member{{Name: "a", Type: logix.NewAtomicType(cip.TypeDINT, 0, 0)}}
	must(t, f.tags.AddTemplate(logix.Template{ID: 0x200, Name: long, Handle: 0xB000, Size: 4, Members: dint}))
	must(t, f.tags.AddTemplate(logix.Template{ID: 0x201, Name: edge, Handle: 0xB001, Size: 4, Members: dint}))
	must(t, f.tags.AddStructTag("Edge", 0x201))
	for i := range 1000 {
		must(t, f.tags.AddStructTag(fmt.Sprintf("L%d", i), 0x200))
	}
	for _, fm := range []string{"text", "table", "json"} {
		r := f.run(t, "tag", "list", "ADDR", "--format", fm).want(t, 0).has(t, "struct 0x0200", edge)
		if len(r.stdout) > 1_000_000 {
			t.Errorf("%s: %d octets", fm, len(r.stdout))
		}
	}
	f.run(t, "tag", "types", "ADDR", "0x200").want(t, 0).has(t, long)
}

// The name of a member stands at each structure of its type, and in a table at each field in it: a
// long one is shortened in `tag decode`, in every format, and whole in `tag types`.
func testTagDecodeWithLongMemberNames(t *testing.T) {
	f := startFixture(t)
	long, edge := strings.Repeat("N", 60_000), strings.Repeat("E", 256)
	short := strings.Repeat("N", 256) + "... (60000 octets)"
	sint := logix.NewAtomicType(cip.TypeSINT, 0, 0)
	add := func(id uint16, size uint32, members ...logix.Member) logix.SymbolType {
		must(t, f.tags.AddTemplate(logix.Template{ID: id, Name: fmt.Sprintf("T%d", id), Handle: 0xB000 + id, Size: size, Members: members}))
		must(t, f.tags.AddStructTag(fmt.Sprintf("T%d", id), id))
		return logix.NewStructType(id, 0)
	}
	// In many structures, a type with one member; in one structure, a type with many.
	one := add(0x200, 1, logix.Member{Name: long, Type: sint})
	outer, inner := make([]logix.Member, 2000), make([]logix.Member, 2000)
	for i := range outer {
		outer[i] = logix.Member{Name: fmt.Sprintf("m%d", i), Type: one, Offset: uint32(i)}
		inner[i] = logix.Member{Name: fmt.Sprintf("m%d", i), Type: sint, Offset: uint32(i)}
	}
	add(0x201, 2000, outer...)
	many := add(0x202, 2000, inner...)
	add(0x203, 2000, logix.Member{Name: long, Type: many})
	// As deep as types go, each with a name that is just not too long.
	deep := many
	for id := uint16(0x204); id < 0x204+20; id++ {
		deep = add(id, 2000, logix.Member{Name: edge, Type: deep})
	}
	for _, fm := range []string{"text", "table", "json"} {
		for tag, want := range map[string]string{"T513": short, "T515": short, "T535": edge} {
			r := f.run(t, "tag", "decode", "ADDR", tag, "--connected", "--format", fm).want(t, 0)
			if n := len(r.stdout); n > 2_500_000 || !strings.Contains(r.stdout, want) || !strings.Contains(r.stdout, "m1999") {
				t.Errorf("%s of %s: %d octets: %.1000s", fm, tag, n, r.stdout)
			}
			if strings.Contains(r.stdout, short[:257]+"N") {
				t.Errorf("%s of %s has a name whole", fm, tag)
			}
		}
	}
	// The path of a row tells how long it is, and the name after it is whole.
	r := f.run(t, "tag", "decode", "ADDR", "T535", "--connected", "--format", "table").want(t, 0)
	if row := fmt.Sprintf("T535.%s.%s... (%d octets).m7 ", edge, edge[1:], 20*257-1); !strings.Contains(r.stdout, row) {
		t.Errorf("no row %s", row)
	}
	f.run(t, "tag", "types", "ADDR", "0x200").want(t, 0).has(t, long)
}

// Members of a template that stand over the same octets have these each, as far as they are not
// many times the value: then the structure is not decoded, and there is no part of a result.
func testTagDecodeOfMembersOverTheSameOctets(t *testing.T) {
	f := startFixture(t)
	arrays := func(id uint16, n int) {
		ms := make([]logix.Member, n)
		for i := range ms {
			ms[i] = logix.Member{Name: fmt.Sprintf("m%d", i), Type: logix.NewAtomicType(cip.TypeSINT, 1, 0), Info: 3900}
		}
		must(t, f.tags.AddTemplate(logix.Template{ID: id, Name: fmt.Sprintf("T%d", id), Handle: 0xB000 + id, Size: 3900, Members: ms}))
		must(t, f.tags.AddStructTag(fmt.Sprintf("N%d", n), id))
	}
	const most = (3900 + 1<<16) / 3900
	arrays(0x200, most)
	arrays(0x201, most+1)
	arrays(0x202, 3000)
	for _, fm := range []string{"text", "table", "json"} {
		f.run(t, "tag", "decode", "ADDR", fmt.Sprint("N", most), "--connected", "--format", fm).want(t, 0).has(t, fmt.Sprint("m", most-1))
		for _, n := range []int{most + 1, 3000} {
			r := f.run(t, "tag", "decode", "ADDR", fmt.Sprint("N", n), "--connected", "--format", fm).want(t, 6)
			if fm != "json" {
				if r.stdout != "" {
					t.Errorf("%s: stdout %.100q", fm, r.stdout)
				}
				r.errHas(t, "over the same octets")
			} else if kind, code := r.errorCode(t); kind != "protocol" || code != "protocol_violation" {
				t.Errorf("%s %s", kind, code)
			}
		}
	}
	f.run(t, "tag", "types", "ADDR", "0x202").want(t, 0).has(t, "m2999")
}

// The same for the type that a controller has, at each tag of it, in `project compare`.
func testProjectCompareWithALongTypeName(t *testing.T) {
	f := startFixture(t)
	dint := []logix.Member{{Name: "a", Type: logix.NewAtomicType(cip.TypeDINT, 0, 0)}}
	must(t, f.tags.AddTemplate(logix.Template{ID: 0x200, Name: strings.Repeat("N", 20_000), Handle: 0xB000, Size: 4, Members: dint}))
	var tags strings.Builder
	for i := range 200 {
		must(t, f.tags.AddStructTag(fmt.Sprintf("L%d", i), 0x200))
		fmt.Fprintf(&tags, `<Tag Name="L%d" TagType="Base" DataType="U" ExternalAccess="Read/Write"/>`, i)
	}
	file := filepath.Join(t.TempDir(), "p.L5X")
	must(t, os.WriteFile(file, []byte(`<RSLogix5000Content SchemaRevision="1.0" SoftwareRevision="35.00" TargetName="L" TargetType="Controller" ContainsContext="false"><Controller Use="Target" Name="L"><DataTypes><DataType Name="U" Family="NoFamily" Class="User"><Members><Member Name="a" DataType="DINT" Dimension="0" Radix="Decimal" Hidden="false" ExternalAccess="Read/Write"/></Members></DataType></DataTypes><Tags>`+tags.String()+`</Tags></Controller></RSLogix5000Content>`), 0o600))
	for _, fm := range []string{"text", "table", "json"} {
		r := f.run(t, "project", "compare", file, "--controller", "ADDR", "--connected", "--format", fm).want(t, 1).has(t, strings.Repeat("N", 256)+"... (20000 octets)")
		if len(r.stdout) > 500_000 {
			t.Errorf("%s: %d octets", fm, len(r.stdout))
		}
	}
}

// A port or an address that an environment variable gives is told of where it matters: for a command
// that changes a device, and for an adapter that others can reach.
func TestVariablesAreToldOf(t *testing.T) {
	f := startFixture(t)
	host, port, err := net.SplitHostPort(f.addr)
	must(t, err)
	write := []string{"tag", "write", host, "Count", "--type", "DINT", "--value", "1", "--yes"}
	note := "the port " + port + " is that of ETHERNETIPCTL_PORT\n"
	t.Setenv("ETHERNETIPCTL_PORT", port)
	if r := run(t, write...).want(t, 0); r.stderr != note {
		t.Errorf("stderr %q", r.stderr)
	}
	for name, args := range map[string][]string{
		"a command that reads": {"tag", "read", host, "Count"},
		"a port of its own":    slices.Replace(slices.Clone(write), 2, 3, f.addr),
		"--port":               append(slices.Clone(write), "--port", port),
	} {
		if r := run(t, args...).want(t, 0); r.stderr != "" {
			t.Errorf("%s: stderr %q", name, r.stderr)
		}
	}

	serve := []string{"adapter", "--io-address", "127.0.0.1:0", "--duration", "1ms"}
	for listen, told := range map[string]bool{"0.0.0.0:0": true, "127.0.0.1:0": false, "localhost:0": false} {
		t.Setenv("ETHERNETIPCTL_LISTEN", listen)
		r := run(t, serve...).want(t, 0)
		if got := r.stderr == "listening beyond this computer: the address "+listen+" is that of ETHERNETIPCTL_LISTEN\n"; got != told || !told && r.stderr != "" {
			t.Errorf("%s: stderr %q", listen, r.stderr)
		}
		if r := run(t, append(serve, "--listen", listen)...).want(t, 0); r.stderr != "" {
			t.Errorf("--listen %s: stderr %q", listen, r.stderr)
		}
	}
}
