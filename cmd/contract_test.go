// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/server"
)

// An output that nobody reads does not keep an I/O connection open: at a signal, at the end
// of --duration and at the end of the connection the outputs are let go, and that samples
// are missing is told. With stderr on the same pipe the connection is closed all the same.
func TestIOStuckOutput(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"signal", "duration", "one pipe", "connection"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := startFixture(t)
			stopInput := make(chan struct{})
			inputDone := make(chan struct{})
			go func() { // a new sample all the time
				defer close(inputDone)
				for b := byte(0); ; b++ {
					select {
					case <-stopInput:
						return
					case <-time.After(5 * time.Millisecond):
						_ = f.in.SetData([]byte{b, 31: 0})
					}
				}
			}()
			defer func() { close(stopInput); <-inputDone }()
			out := &stuck{entered: make(chan struct{}), release: make(chan struct{})}
			out.takes.Store(1)
			defer close(out.release)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			args := ioArgs("150", "32", "--yes", "--format", "json", "--timeout", "2s")
			args[1] = f.addr
			switch name {
			case "duration":
				args = append(args, "--duration", "1s")
			case "connection":
				args = append(args, "--timeout-multiplier", "5") // 1.28 s after the last sample
			}
			var stderr syncBuffer
			errOut := io.MultiWriter(&stderr, writerFunc(func(p []byte) (int, error) {
				if strings.Contains(string(p), "did not take") {
					if n := len(f.srv.Connections()); n != 0 {
						t.Errorf("%d connections are open while the message is written", n)
					}
					if name == "one pipe" {
						<-out.release
					}
				}
				return len(p), nil
			}))
			done := make(chan int, 1)
			go func() { done <- Run(ctx, args, out, errOut) }()
			select {
			case <-out.entered:
			case code := <-done:
				t.Fatalf("ended before the second sample: exit %d: %s", code, stderr.String())
			case <-time.After(20 * time.Second):
				t.Fatal("no second sample")
			}
			switch name {
			case "signal", "one pipe":
				cancel()
			case "connection":
				_ = f.srv.Close()
			}
			select {
			case code := <-done:
				if code != 10 || !strings.Contains(stderr.String(), "did not take a record") || !strings.Contains(stderr.String(), "1 sample(s) written") {
					t.Errorf("exit %d: %s", code, stderr.String())
				}
			case <-time.After(20 * time.Second):
				t.Fatal("io waits for its output")
			}
			if n := len(f.srv.Connections()); n != 0 {
				t.Errorf("%d connections are open", n)
			}
		})
	}
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

// STRING without --value is no order to empty the string: only --value "" is.
func TestWriteStringNeedsTheValue(t *testing.T) {
	f := startFixture(t)
	for _, args := range [][]string{
		{"tag", "write", "ADDR", "Name", "--type", "STRING", "--yes"},
		{"write", "ADDR", "@0xF5/1/6", "--type", "STRING", "--yes"},
		{"write", "ADDR", "@0xF5/1/6", "--type", "SHORT_STRING", "--yes"},
	} {
		f.run(t, args...).want(t, 3)
	}
	f.run(t, "tag", "read", "ADDR", "Name").want(t, 0).has(t, `"line 1"`)
	if n := f.metrics.sets.Load(); n != 0 {
		t.Errorf("%d writes", n)
	}
	f.run(t, "tag", "write", "ADDR", "Name", "--type", "STRING", "--value", "", "--yes").want(t, 0)
	f.run(t, "tag", "read", "ADDR", "Name").want(t, 0).has(t, `""`)
	// The fixture's host name is not settable: the refusal shows that the write was sent.
	f.run(t, "write", "ADDR", "@0xF5/1/6", "--type", "STRING", "--value=", "--yes").want(t, 6)
	f.run(t, "tag", "write-many", "ADDR", "Name=STRING:", "--yes").want(t, 0)
}

// identify that got no answer to its second request has no result: a device that does not
// answer is exit 5, an interrupt 130. A device that refuses the Identity object has one.
func TestIdentifyWithoutAnswer(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	device := startFakeDevice(t, func(c net.Conn, h encapHeader, _ []byte) bool {
		if h.command == cmdListIdentity {
			_, _ = c.Write(reply(h, listIdentityData()))
			return true
		}
		asked.Add(1)
		return true // silence
	})
	r := run(t, "identify", device.addr, "--timeout", patience.String(), "--format", "json").want(t, 5)
	if kind, code := r.errorCode(t); kind != "timeout" || code != "request_timeout" {
		t.Errorf("%s %s", kind, code)
	}
	asked.Store(0)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for asked.Load() == 0 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	runCtx(t, ctx, "identify", device.addr, "--timeout", "20s").want(t, 130)

	refusing := startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
		d := listIdentityData()
		if h.command == cmdSendRRData {
			d = rrData(cipReplyTo(data, 0x08, nil))
		}
		_, _ = c.Write(reply(h, d))
		return true
	})
	m := run(t, "identify", refusing.addr, "--timeout", "5s", "--format", "json").want(t, 0).json(t)
	if e := m["identity_error"].(map[string]any); e["code"] != "service_not_supported" || m["identity"] != nil {
		t.Errorf("%v", m)
	}
}

// listIdentityData is the data of a ListIdentity reply of one identity item.
func listIdentityData() []byte {
	it := binary.LittleEndian.AppendUint16(nil, 1)
	it = append(it, 0, 2, 0xAF, 0x12, 127, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0)
	it = append(it, 1, 0, 12, 0, 42, 0, 3, 7, 0, 0, 1, 0, 0, 0, 1, 'x', 3)
	d := binary.LittleEndian.AppendUint16(nil, 1)
	d = binary.LittleEndian.AppendUint16(d, 0x000C)
	d = binary.LittleEndian.AppendUint16(d, uint16(len(it)))
	return append(d, it...)
}

// The route and the way of the requests are in the results of identify and connections.
func TestIdentifyAndConnectionsNameTheRoute(t *testing.T) {
	f := startFixture(t)
	for _, c := range []string{"identify", "connections"} {
		m := f.run(t, c, "ADDR", "--route", "1/0", "--connected", "--format", "json").want(t, 0).json(t)
		if m["target"] != f.addr || m["route"] != "1/0" || m["connected"] != true {
			t.Errorf("%s: %v %v %v", c, m["target"], m["route"], m["connected"])
		}
		f.run(t, c, "ADDR", "--route", "1/0").want(t, 0).has(t, "route 1/0")
	}
}

// What cannot be decoded, or is not read by itself, is refused before a connection.
func TestTagReadRefusedBeforeConnecting(t *testing.T) {
	f := startFixture(t)
	for _, c := range []struct {
		args []string
		code string
	}{
		{[]string{"tag", "read", "ADDR", "Motors", "--count", "2", "--decode"}, "invalid_flag_combination"},
		{[]string{"tag", "read", "ADDR", "Flags.5"}, "invalid_path"},
		{[]string{"tag", "read-many", "ADDR", "Count", "Flags.5"}, "invalid_path"},
		{[]string{"tag", "watch", "ADDR", "Flags.5"}, "invalid_path"},
	} {
		r := f.run(t, append(c.args, "--format", "json")...).want(t, 3)
		if _, code := r.errorCode(t); code != c.code || strings.Contains(r.stdout, "WriteBit") || strings.Contains(r.stdout, "with tag read") {
			t.Errorf("%v: %s", c.args, r.stdout)
		}
	}
	if n := f.metrics.connects.Load(); n != 0 {
		t.Errorf("%d connections", n)
	}
	f.run(t, "tag", "read", "ADDR", "Motors[1]", "--decode").want(t, 0).has(t, "Speed")
}

// A malformed environment variable is an error in the format that the invocation asks for,
// though no command was built that could read its flags.
func TestMalformedEnvironmentHonoursFormat(t *testing.T) {
	t.Setenv("ETHERNETIPCTL_TIMEOUT", "soon")
	r := run(t, "identify", "192.0.2.1", "--format", "json").want(t, 3)
	if kind, code := r.errorCode(t); kind != "invalid_input" || code != "invalid_input" || r.stderr != "" {
		t.Errorf("%s %s %q", kind, code, r.stderr)
	}
	if r := run(t, "identify", "192.0.2.1").want(t, 3).errHas(t, "ETHERNETIPCTL_TIMEOUT"); r.stdout != "" {
		t.Errorf("text: stdout %q", r.stdout)
	}
	t.Setenv("ETHERNETIPCTL_OUTPUT_FORMAT", "json") // the older name
	run(t, "identify", "192.0.2.1").want(t, 3).errorCode(t)
	if r := run(t, "identify", "192.0.2.1", "--format", "text").want(t, 3); r.stdout != "" {
		t.Errorf("--format text: stdout %q", r.stdout)
	}
}

// diagnose classifies a connection that cannot be made as every other command does, carries
// the CIP status of a refusal, and has no report when the user ends it.
func TestDiagnoseErrors(t *testing.T) {
	t.Parallel()
	refused := refusedAddr(t)
	_, code := run(t, "identify", refused, "--format", "json").want(t, 4).errorCode(t)
	m := run(t, "diagnose", refused, "--format", "json").want(t, 1).json(t)
	if e := m["checks"].([]any)[0].(map[string]any)["error"].(map[string]any); e["kind"] != "transport" || e["code"] != code {
		t.Errorf("diagnose %v, identify %s", e, code)
	}

	f := startFixture(t)
	f.srv.RegisterObject(server.NewObject(cip.ClassConnectionManager, 1))
	m = f.run(t, "diagnose", "ADDR", "--format", "json").want(t, 1).json(t)
	checks := m["checks"].([]any)
	last := checks[len(checks)-1].(map[string]any)
	if e := last["error"].(map[string]any); last["name"] != "connection-manager" || e["kind"] != "refused" || e["cip_status"] == nil {
		t.Errorf("%v", last)
	}

	for name, h := range map[string]string{"registering": silentListener(t), "asking": startFakeDevice(t, func(net.Conn, encapHeader, []byte) bool { return true }).addr} {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(300*time.Millisecond, cancel)
		r := runCtx(t, ctx, "diagnose", h, "--timeout", "20s", "--format", "json").want(t, 130)
		if kind, _ := r.errorCode(t); kind != "interrupted" {
			t.Errorf("%s: %s", name, r.stdout)
		}
		cancel()
	}
}

// forward-open that cannot close its connection says that it is there and how to close it.
func TestForwardOpenLeftOpen(t *testing.T) {
	f := startFixture(t)
	p := startProxy(t, f.addr, func(dir string, b []byte, _ int) ([]byte, bool) {
		return refuseForwardClose(dir, b), true
	})
	args := []string{"forward-open", p.addr, "--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7",
		"--connection-serial", "77", "--originator-serial", "1234", "--timeout", "5s", "--format", "json"}
	// The configuration data was taken with the connection: that is the change of this command.
	for outcome, more := range map[string][]string{"": nil, "written": {"--config-data", "a1a2a3a4a5a6a7a8a9aa", "--yes"}} {
		r := run(t, slices.Concat(args, more)...).want(t, 6)
		r.has(t, "the connection was opened", "Forward_Close failed: the target answered with an error: ", "(forward-close --yes --connection-serial 77 --originator-vendor 65535 --originator-serial 1234", `"cip_status": 1`)
		if kind, code := r.errorCode(t); kind != "refused" || code != "connection_failure" {
			t.Errorf("%s %s", kind, code)
		}
		if got := r.outcome(t); got != outcome {
			t.Errorf("%v: outcome %q, want %q", more, got, outcome)
		}
	}
}

// The command line that forward-open --keep prints closes the connection, with the flags of the
// path, which it names.
func TestForwardOpenKeepSaysHowToClose(t *testing.T) {
	f := startFixture(t)
	path := []string{"--config", "151", "--output", "152", "--input", "100"}
	r := f.run(t, slices.Concat([]string{"forward-open", "ADDR", "--keep", "--input-size", "32", "--rpi", "1s", "--timeout-multiplier", "4"}, path)...).want(t, 0)
	line := regexp.MustCompile(`close it with (forward-close .*) and the same --route and path flags`).FindStringSubmatch(r.stdout)
	if line == nil {
		t.Fatal(r.stdout)
	}
	run(t, append(strings.Fields(line[1]), path...)...).want(t, 0).has(t, "accepted")
}

// refuseForwardClose turns a successful reply to Forward_Close (0x4E) from the device into
// a refusal with general status 0x01, and returns any other packet as it is. It matches the
// unconnected SendRRData reply field by field: the encapsulation header (24 bytes), the
// interface handle and timeout (6), the common packet format with a null address item and
// an unconnected data item (10), then the CIP reply at offset 40. It never searches the
// packet: the session handle, which the fixture picks at random, can hold the same bytes.
func refuseForwardClose(dir string, b []byte) []byte {
	const reply = 40
	le := binary.LittleEndian
	if dir != "down" || len(b) < reply+4 ||
		le.Uint16(b[0:]) != 0x6F || // SendRRData
		le.Uint16(b[30:]) != 2 || // item count
		le.Uint16(b[32:]) != 0x0000 || le.Uint16(b[34:]) != 0 || // null address item
		le.Uint16(b[36:]) != 0x00B2 || // unconnected data item
		string(b[reply:reply+4]) != "\xCE\x00\x00\x00" { // Forward_Close reply, success, no additional status
		return b
	}
	b = bytes.Clone(b)
	b[reply+2] = 0x01
	return b
}

// sendRRDataReply is a well-formed SendRRData reply that carries the CIP reply in reply.
func sendRRDataReply(handle uint32, reply []byte) []byte {
	le := binary.LittleEndian
	pkt := make([]byte, 40, 40+len(reply))
	le.PutUint16(pkt[0:], 0x6F)                  // SendRRData
	le.PutUint16(pkt[2:], uint16(16+len(reply))) // length after the header
	le.PutUint32(pkt[4:], handle)                // session handle
	le.PutUint16(pkt[30:], 2)                    // item count; null address item at 32 is zero
	le.PutUint16(pkt[36:], 0x00B2)               // unconnected data item
	le.PutUint16(pkt[38:], uint16(len(reply)))   // its length
	return append(pkt, reply...)
}

// The refusal does not depend on the session handle, which the fixture picks at random: a
// handle whose last byte is 0xCE, followed by the zero status, holds the same bytes as the
// reply's header. Only a Forward_Close reply from the device is changed, and never in place.
func TestRefuseForwardClose(t *testing.T) {
	ok := []byte{0xCE, 0, 0, 0, 1, 2, 3, 4}
	for _, handle := range []uint32{0x12345678, 0xCE000000, 0xCECECECE} {
		pkt := sendRRDataReply(handle, ok)
		got := refuseForwardClose("down", pkt)
		want := bytes.Clone(pkt)
		want[42] = 0x01
		if !bytes.Equal(got, want) {
			t.Errorf("handle %#x: % x", handle, got)
		}
		if pkt[42] != 0 {
			t.Errorf("handle %#x: the packet read was changed", handle)
		}
	}

	unitData := sendRRDataReply(0xCE000000, ok)
	binary.LittleEndian.PutUint16(unitData[0:], 0x70) // SendUnitData
	connected := sendRRDataReply(1, ok)
	binary.LittleEndian.PutUint16(connected[36:], 0x00B1) // connected data item
	threeItems := sendRRDataReply(1, ok)
	binary.LittleEndian.PutUint16(threeItems[30:], 3) // item count
	addressed := sendRRDataReply(1, ok)
	binary.LittleEndian.PutUint16(addressed[32:], 0x00A1) // connected address item in place of the null item
	nullWithData := sendRRDataReply(1, ok)
	binary.LittleEndian.PutUint16(nullWithData[34:], 4) // null address item with a length
	for name, tc := range map[string]struct {
		dir string
		pkt []byte
	}{
		"request":       {"up", sendRRDataReply(1, ok)},
		"other service": {"down", sendRRDataReply(1, []byte{0xCC, 0, 0, 0})},
		"refused":       {"down", sendRRDataReply(1, []byte{0xCE, 0, 0x01, 0})},
		"SendUnitData":  {"down", unitData},
		"connected":     {"down", connected},
		"three items":   {"down", threeItems},
		"address item":  {"down", addressed},
		"null length":   {"down", nullWithData},
		"short":         {"down", sendRRDataReply(1, ok)[:43]},
	} {
		if got := refuseForwardClose(tc.dir, tc.pkt); !bytes.Equal(got, tc.pkt) {
			t.Errorf("%s: % x", name, got)
		}
	}
}

// changing are the commands that change a device or end somebody's connection, with arguments
// that the fixture takes.
func changing() [][]string {
	ioFlags := []string{"--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7"}
	return [][]string{
		{"write", "ADDR", "@0xF5/1/8", "--type", "USINT", "--value", "5", "--yes"},
		{"reset", "ADDR", "--yes"},
		{"assembly", "write", "ADDR", "150", "--data", strings.Repeat("07", 32), "--yes"},
		{"tag", "write", "ADDR", "Count", "--type", "DINT", "--value", "7", "--yes"},
		{"tag", "write-many", "ADDR", "Count=DINT:7", "--yes"},
		append([]string{"forward-open", "ADDR"}, ioFlags...),
		{"forward-close", "ADDR", "--yes", "--connection-serial", "1", "--originator-serial", "1", "--config", "151", "--output", "152", "--input", "100"},
		append([]string{"io", "ADDR", "--io-address", "127.0.0.1:0", "--count", "1"}, ioFlags...),
	}
}

// With ETHERNETIPCTL_ROUTE set, a command that changes a device asks for a choice before a
// connection: the change goes neither to the device of the variable nor, in its place, to
// the host itself. The reading commands go on using the variable.
func TestChangesNeedARouteChoice(t *testing.T) {
	f := startFixture(t)
	data := f.out.Data()
	before := f.metrics.connects.Load()
	for _, args := range changing() {
		name := args[0]
		if args[1] != "ADDR" {
			name += " " + args[1]
		}
		for _, v := range []string{"1/2", "1/0", "x"} {
			t.Setenv("ETHERNETIPCTL_ROUTE", v)
			r := f.run(t, append(args, "--format", "json")...).want(t, 3).has(t,
				"ETHERNETIPCTL_ROUTE="+v+" is set", name+" takes its route only from --route", "--route "+v, "--route= for the host itself")
			if kind, code := r.errorCode(t); kind != "invalid_input" || code != "invalid_flag_combination" {
				t.Errorf("%s %s: %s %s", name, v, kind, code)
			}
		}
		help := run(t, append(strings.Fields(name), "--help")...).want(t, 0).has(t, "a change does not take ETHERNETIPCTL_ROUTE")
		if strings.Contains(help.stdout, "[env: ETHERNETIPCTL_ROUTE]") || strings.Contains(help.stdout, `(default "1/0")`) {
			t.Errorf("%s --help:\n%s", name, help.stdout)
		}
	}
	if n := f.metrics.connects.Load() - before; n != 0 || f.resets.Load() != 0 || !bytes.Equal(f.out.Data(), data) {
		t.Errorf("%d connections, %d resets, output %x", n, f.resets.Load(), f.out.Data())
	}

	// The choice: the host itself, a route that the fixture takes, and one that it refuses
	// (it has no port 2). The variable changes none of them.
	t.Setenv("ETHERNETIPCTL_ROUTE", "1/2")
	for _, args := range changing() {
		ok, routed := 0, 0
		if args[0] == "forward-close" {
			ok, routed = 6, 6 // there is no such connection
		}
		if r := f.run(t, append(args, "--route=")...).want(t, ok); strings.Contains(r.stdout+r.stderr, "ROUTE") || strings.Contains(r.stdout, "route") {
			t.Errorf("%v --route=: stdout %q, stderr %q", args, r.stdout, r.stderr)
		}
		f.run(t, append(args, "--route", "1/0")...).want(t, routed)
		if args[0] == "tag" && args[1] == "write-many" {
			f.run(t, append(args, "--route", "1/2")...).want(t, 7)
			continue
		}
		f.run(t, append(args, "--route", "1/2")...).want(t, 6)
	}
	t.Setenv("ETHERNETIPCTL_ROUTE", " ") // not set
	f.run(t, changing()[0]...).want(t, 0)
}

// Every command that has --route either takes the variable, and says so, or is one of those
// that need a choice: a new command that changes a device cannot be forgotten unseen.
func TestWhichCommandsTakeTheRouteOfTheEnvironment(t *testing.T) {
	want := map[string]bool{}
	for _, args := range changing() {
		n := args[0]
		if args[1] != "ADDR" {
			n += " " + args[1]
		}
		want[n] = true
	}
	got := map[string]bool{}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		name := strings.TrimPrefix(c.CommandPath(), c.Root().Name()+" ")
		if r := c.Flags().Lookup("route"); r != nil && !strings.Contains(r.Usage, "[env: ETHERNETIPCTL_ROUTE]") {
			got[name] = true
		}
		if c.Flags().Lookup("yes") != nil && c.Flags().Lookup("route") != nil && !want[name] {
			t.Errorf("%s needs --yes and takes the route of the environment", name)
		}
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(NewRootCmd())
	if !maps.Equal(got, want) {
		t.Errorf("only from the flag: %v, want %v", got, want)
	}
}

// A flag that would do nothing is refused, and a route that nothing took is not reported.
func TestFlagsWithoutEffect(t *testing.T) {
	f := startFixture(t)
	for _, extra := range [][]string{{"--route", "1/0"}, {"--large"}, {"--size", "100"}} {
		r := f.run(t, append([]string{"session", "ADDR", "--format", "json"}, extra...)...).want(t, 3)
		if _, code := r.errorCode(t); code != "invalid_flag_combination" {
			t.Errorf("session %v: %s", extra, code)
		}
	}
	for _, extra := range [][]string{{"--vendor-id", "1"}, {"--device-type", "12"}, {"--product-code", "1"}, {"--revision", "1.1"}, {"--product-name", "x"}} {
		r := f.run(t, append([]string{"eds", "generate", "--from-device", "ADDR", "--format", "json"}, extra...)...).want(t, 3)
		if _, code := r.errorCode(t); code != "invalid_flag_combination" {
			t.Errorf("eds generate %v: %s", extra, code)
		}
	}
	if n := f.metrics.connects.Load(); n != 0 {
		t.Errorf("%d connections", n)
	}
	f.run(t, "eds", "generate", "--from-device", "ADDR", "--vendor-name", "V", "--description", "d").want(t, 0).has(t, `VendName = "V";`)
	t.Setenv("ETHERNETIPCTL_ROUTE", "1/0")
	if m := f.run(t, "session", "ADDR", "--format", "json").want(t, 0).json(t); m["route"] != nil {
		t.Errorf("a session alone reports the route %v", m["route"])
	}
	if m := f.run(t, "session", "ADDR", "--connected", "--format", "json").want(t, 0).json(t); m["route"] != "1/0" {
		t.Errorf("route %v", m["route"])
	}
}

// The text of an EDS file reaches a terminal escaped, whatever is in it.
func TestEDSTextsArePrintable(t *testing.T) {
	src, err := os.ReadFile(adapterEDS)
	must(t, err)
	text := string(src)
	esc := "\x1b]0;x\x07"
	for _, old := range []string{"e2e adapter", "OT Fabric", "OTF-EIP-1", "Speed setpoint", "Configuration", "Exclusive owner", "rpm"} {
		if !strings.Contains(text, old) {
			t.Fatalf("%q is not in the EDS", old)
		}
		text = strings.ReplaceAll(text, old, old+esc)
	}
	p := writeFile(t, t.TempDir(), "odd.eds", []byte(text))
	bad := writeFile(t, t.TempDir(), "bad.eds", []byte(strings.Replace(text, "[Device]", "[Dev"+esc+"ice]", 1)))
	for _, f := range []string{"text", "table"} {
		for _, args := range [][]string{{"eds", "inspect", p}, {"eds", "validate", p}, {"eds", "validate", bad}} {
			r := run(t, append(args, "--format", f)...)
			if odd := unprintable(r.stdout + r.stderr); len(odd) > 0 {
				t.Errorf("%v %s: %v\n%s", args, f, odd, strconv.Quote(r.stdout+r.stderr))
			}
		}
	}
	run(t, "eds", "inspect", p).want(t, 0).has(t, `x1b`)
}

// An output that fails is exit 10 for completion and version too, and an unknown format is
// refused by version as by every command.
func TestCompletionAndVersionOutput(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"version", "--json"}, {"completion", "bash"}, {"completion", "zsh"}, {"completion", "fish"}, {"completion", "powershell"}} {
		var stderr syncBuffer
		if code := Run(t.Context(), args, failingWriter{}, &stderr); code != 10 || !strings.Contains(stderr.String(), "pipe closed") {
			t.Errorf("%v: exit %d: %s", args, code, stderr.String())
		}
	}
	run(t, "version", "--format", "xml").want(t, 3).errHas(t, "invalid output format")
}

// A file of the adapter holds one document: what follows it is not left out in silence.
func TestAdapterFilesHoldOneDocument(t *testing.T) {
	dir := t.TempDir()
	id := `identity: {vendor_id: 1, product_code: 1, revision: "1.1", serial_number: 1, product_name: x}` + "\n"
	js := `{"identity": {"vendor_id": 1, "product_code": 1, "revision": "1.1", "serial_number": 1, "product_name": "x"}}`
	for name, content := range map[string]string{
		"two.yaml": id + "---\nassemblies: [{instance: 1, kind: input, size: 1}]\n", "two.json": js + js, "tail.json": js + " x"} {
		p := writeFile(t, dir, name, []byte(content))
		run(t, "adapter", "--config", p, "--listen", "127.0.0.1:0", "--io-address", "127.0.0.1:0", "--duration", "1ms").want(t, 3).errHas(t, "holds one")
	}
	for name, content := range map[string]string{"one.yaml": "---\n" + id + "...\n", "one.json": js + "\n"} {
		p := writeFile(t, dir, name, []byte(content))
		run(t, "adapter", "--config", p, "--listen", "127.0.0.1:0", "--io-address", "127.0.0.1:0", "--duration", "1ms").want(t, 0)
	}
	s := writeFile(t, dir, "s.yaml", []byte("steps: []\n---\nsteps: []\n"))
	run(t, "adapter", "--project", lineL5X, "--allow-any-client", "--check", "--scenario", s).want(t, 3).errHas(t, "holds one")
}

// The addresses to listen on are checked before a connection, and by --check.
func TestListenAddressesAreChecked(t *testing.T) {
	f := startFixture(t)
	for _, a := range []string{"foo", "127.0.0.1", "127.0.0.1:99999", "[::1]:2222", ":", "10.0.0.0/8:2222"} {
		args := ioArgs("152", "0", "--format", "json")
		args = append(args, "--io-address", a)
		r := f.run(t, args...).want(t, 3)
		if _, code := r.errorCode(t); code != "invalid_address" {
			t.Errorf("io --io-address %q: %s", a, code)
		}
		run(t, "adapter", "--project", adapterL5X, "--allow-any-client", "--check", "--io-address", a).want(t, 3).errHas(t, "--io-address")
	}
	if n := f.metrics.connects.Load(); n != 0 {
		t.Errorf("%d connections", n)
	}
	run(t, "adapter", "--project", adapterL5X, "--allow-any-client", "--check", "--listen", "a b").want(t, 3).errHas(t, "--listen")
	run(t, "adapter", "--project", adapterL5X, "--allow-any-client", "--check", "--io-address", ":0", "--listen", "0.0.0.0").want(t, 0)
}

// eds codegen takes no package name that Go refuses, and does not replace its own input.
func TestEDSCodegenRefuses(t *testing.T) {
	for _, p := range []string{"_", "type", "func", "9a", "", "a-b"} {
		for _, args := range [][]string{{"eds", "codegen", adapterEDS}, {"generate", "go", "--project", lineL5X}} {
			r := run(t, append(args, "--package", p, "--format", "json")...).want(t, 3)
			if _, code := r.errorCode(t); code != "invalid_value" {
				t.Errorf("%s --package %q: %s", args[0], p, code)
			}
		}
	}
	src, err := os.ReadFile(adapterEDS)
	must(t, err)
	dir := t.TempDir()
	p := writeFile(t, dir, "self.eds", src)
	link := filepath.Join(dir, "link.eds")
	outs := []string{p}
	if os.Symlink(p, link) == nil {
		outs = append(outs, link)
	}
	for _, o := range outs {
		run(t, "eds", "codegen", p, "--output", o, "--force").want(t, 3).errHas(t, "is the EDS file itself")
	}
	if b, _ := os.ReadFile(p); string(b) != string(src) {
		t.Error("the EDS file changed")
	}
}
