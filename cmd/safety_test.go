// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/server"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// unconfirmed are the changes of a device, each with all it needs but --yes.
func unconfirmed(addr string) map[string][]string {
	data := strings.Repeat("07", 32)
	heartbeat := []string{"--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7"}
	return map[string][]string{
		"write":                      {"write", addr, "@0xF5/1/8", "--type", "USINT", "--value", "5"},
		"reset":                      {"reset", addr},
		"reset to factory defaults":  {"reset", addr, "--type", "1"},
		"assembly write":             {"assembly", "write", addr, "150", "--data", data},
		"tag write":                  {"tag", "write", addr, "Count", "--type", "DINT", "--value", "7"},
		"tag write of a bit":         {"tag", "write", addr, "Flags.3", "--type", "DINT", "--value", "1"},
		"tag write-many":             {"tag", "write-many", addr, "Count=DINT:7", "Flags=DINT:1"},
		"forward-open --config-data": append([]string{"forward-open", addr, "--config-data", "0102"}, heartbeat...),
		"forward-close":              {"forward-close", addr, "--connection-serial", "1", "--originator-serial", "1", "--config", "151", "--output", "152", "--input", "100"},
		"io --config-data":           append([]string{"io", addr, "--config-data", "0102", "--io-address", "127.0.0.1:0"}, heartbeat...),
		"io with output data": {"io", addr, "--config", "151", "--output", "150", "--input", "100", "--output-size", "32", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7",
			"--output-data", data, "--io-address", "127.0.0.1:0"},
		"io with zeros": {"io", addr, "--config", "151", "--output", "150", "--input", "100", "--output-size", "32", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7",
			"--io-address", "127.0.0.1:0"},
	}
}

// Without --yes a change is refused before a connection to the device, whatever the
// environment has. The first connection that the listener gets is the one this test makes.
func TestNoChangeWithoutYesOpensAConnection(t *testing.T) {
	for _, v := range []string{"YES", "CONFIRM", "FORCE", "WRITE_YES", "RESET_YES", "TAG_YES", "TAG_WRITE_YES", "ASSEMBLY_YES", "IO_YES", "FORWARD_OPEN_YES", "FORWARD_CLOSE_YES"} {
		t.Setenv("ETHERNETIPCTL_"+v, "true")
	}
	t.Setenv("ETHERNETIPCTL_CONNECTED", "true") // a default of the reading commands
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { _ = l.Close() }()
	changes := unconfirmed(l.Addr().String())
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		for _, more := range [][]string{nil, {"--route="}, {"--route", "1/0"}, {"--yes=false"}} {
			args := slices.Concat(changes[name], more, []string{"--timeout", "2s", "--format", "json"})
			r := run(t, args...)
			if r.code != 2 {
				t.Errorf("%s %v: exit %d\n%s", name, more, r.code, r.stdout)
				continue
			}
			if kind, code := r.errorCode(t); kind != "usage" || code != "confirmation_required" || !strings.Contains(r.stdout, "nothing was sent") || r.outcome(t) != "not_sent" {
				t.Errorf("%s %v: %s", name, more, r.stdout)
			}
		}
	}
	mine, err := net.Dial("tcp", l.Addr().String())
	must(t, err)
	defer func() { _ = mine.Close() }()
	must(t, l.(*net.TCPListener).SetDeadline(time.Now().Add(10*time.Second)))
	first, err := l.Accept()
	must(t, err)
	defer func() { _ = first.Close() }()
	if first.RemoteAddr().String() != mine.LocalAddr().String() {
		t.Errorf("a command connected, from %v", first.RemoteAddr())
	}
}

// The flags that confirm, replace a file, let clients in or carry what is written take
// nothing from the environment: a new variable has to be added to this list on purpose.
func TestWhichFlagsTakeTheEnvironment(t *testing.T) {
	want := []string{"address", "config", "connected", "format", "io-address", "listen", "port", "project", "route", "scenario", "timeout", "type"}
	env := regexp.MustCompile(`\[env: (ETHERNETIPCTL_[A-Z_]+)\]`)
	got := map[string]bool{}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if env.MatchString(f.Usage) {
				got[f.Name] = true
			}
		})
		c.PersistentFlags().VisitAll(func(f *pflag.Flag) {
			if env.MatchString(f.Usage) {
				got[f.Name] = true
			}
		})
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(NewRootCmd())
	if names := slices.Sorted(maps.Keys(got)); !slices.Equal(names, want) {
		t.Errorf("flags with a variable: %v\nwant %v", names, want)
	}
	// The commands that change a device take the type of a value from --type alone.
	t.Setenv("ETHERNETIPCTL_TYPE", "SINT")
	run(t, "write", "h", "@1/1/1", "--value", "5", "--format", "json").want(t, 3)
	run(t, "tag", "write", "h", "Count", "--value", "5", "--format", "json").want(t, 3)
}

// A change that the device does not answer is sent once, is not repeated over another
// connection, and ends with a code that leaves its outcome open: 4 when the connection is
// lost, 5 when nothing comes. io closes what it may have opened, and sends nothing else. tag write-many has the outcome "unknown" in its result.
func TestAnUnansweredChangeIsSentOnce(t *testing.T) {
	t.Parallel()
	for _, silent := range []bool{false, true} {
		for name := range unconfirmed("") {
			t.Run(fmt.Sprintf("%s, silent %v", name, silent), func(t *testing.T) {
				t.Parallel()
				var mu sync.Mutex
				var requests [][]byte
				d := startFakeDevice(t, func(_ net.Conn, _ encapHeader, data []byte) bool {
					mu.Lock()
					defer mu.Unlock()
					requests = append(requests, data[16:]) // the CIP request
					return silent
				})
				code, want, timeout := 4, "connection_lost", "5s"
				if silent {
					code, want, timeout = 5, "request_timeout", "2s" // in which a slow machine has sent it
				}
				r := run(t, append(unconfirmed(d.addr)[name], "--timeout", timeout, "--format", "json", "--yes")...)
				if name == "tag write-many" {
					m := r.want(t, 7).json(t)
					if e, _ := m["exchange_error"].(map[string]any); outcomes(t, m) != "unknown unknown" || e["code"] != want {
						t.Errorf("%s", r.stdout)
					}
				} else {
					if _, c := r.want(t, code).errorCode(t); c != want || r.outcome(t) != "unknown" {
						t.Errorf("want code %s and the outcome unknown:\n%s", want, r.stdout)
					}
				}
				mu.Lock()
				defer mu.Unlock()
				if len(requests) == 0 {
					t.Fatal("no request")
				}
				// What follows is nothing, and for io the Forward_Close of the connection that it asked for.
				body := func(b []byte) []byte { return b[2+2*int(b[1]):] }
				for i, b := range requests[1:] {
					first := requests[0]
					if !strings.HasPrefix(name, "io ") || first[0] != 0x54 || !toConnectionManager(slices.Concat(make([]byte, 16), b)) ||
						b[0] != 0x4E || !bytes.Equal(body(b)[2:10], body(first)[10:18]) {
						t.Errorf("request %d after % X: % X", i+2, first, b)
					}
				}
			})
		}
	}
}

// The commands that are not said to change a device, those of projects and snapshots among
// them, send services that read and nothing else, over a connection too. The authorizer
// sees each service, also those in a Multiple_Service_Packet.
func TestReadingCommandsSendOnlyReads(t *testing.T) {
	t.Parallel()
	// From 0x4B on, what a code means depends on the class: 0x4E closes a connection, or writes
	// bits of a tag. A name of a tag is of the class Symbol.
	const template = cip.Class(0x6C)
	type of struct {
		class   cip.Class
		service cip.Service
	}
	common := map[cip.Service]bool{
		0x01: true, // Get_Attributes_All
		0x03: true, // Get_Attribute_List
		0x0A: true, // Multiple_Service_Packet
		0x0E: true, // Get_Attribute_Single
	}
	reads := map[of]bool{
		{cip.ClassSymbol, 0x4C}: true, // Read_Tag
		{template, 0x4C}:        true, // Read_Template
		{cip.ClassSymbol, 0x52}: true, // Read_Tag_Fragmented
		{cip.ClassSymbol, 0x55}: true, // Get_Instance_Attribute_List
	}
	var mu sync.Mutex
	seen := map[string]int{}
	f := startFixture(t, server.WithAuthorizer(func(_ context.Context, op server.Operation) error {
		if op.Kind == server.OpRequest {
			mu.Lock()
			defer mu.Unlock()
			seen[op.Request.Service.String()]++
			if class, _ := op.Request.Path.Class(); !common[op.Request.Service] && !reads[of{class, op.Request.Service}] {
				t.Errorf("service %v of %v", op.Request.Service, op.Request.Path)
			}
		}
		return nil
	}))
	dir := t.TempDir()
	file := filepath.Join(dir, "a.json")
	for _, c := range []struct {
		code int
		args []string
	}{
		{0, []string{"snapshot", "take", "ADDR", "Count", "Motors", "--project", adapterL5X, "--output", file, "--force"}},
		{0, []string{"snapshot", "compare", file, "--controller", "ADDR"}},
		{1, []string{"project", "compare", adapterL5X, "--controller", "ADDR"}},
		{0, []string{"identify", "ADDR"}},
		{0, []string{"status", "ADDR"}},
		{0, []string{"services", "ADDR"}},
		{0, []string{"interfaces", "ADDR"}},
		{0, []string{"objects", "ADDR"}},
		{0, []string{"object", "ADDR", "assembly"}},
		{0, []string{"connections", "ADDR"}},
		{0, []string{"diagnose", "ADDR"}},
		{0, []string{"session", "ADDR"}},
		{0, []string{"read", "ADDR", "@1/1/7"}},
		{0, []string{"read", "ADDR", "@1/1", "--all"}},
		{0, []string{"assembly", "read", "ADDR", "150"}},
		{0, []string{"tag", "list", "ADDR"}},
		{0, []string{"tag", "read", "ADDR", "Values"}},
		{0, []string{"tag", "read-many", "ADDR", "Count", "Speed"}},
		{0, []string{"tag", "decode", "ADDR", "Motors[0]"}},
		{0, []string{"tag", "types", "ADDR", "0x123"}},
		{0, []string{"tag", "watch", "ADDR", "Count", "--interval", "100ms", "--count", "2"}},
		{0, []string{"eds", "generate", "--from-device", "ADDR", "--output", filepath.Join(dir, "a.eds")}},
	} {
		f.run(t, c.args...).want(t, c.code)
		cmd, _, err := NewRootCmd().Find(c.args)
		must(t, err)
		if cmd.Flags().Lookup("connected") != nil {
			f.run(t, append(c.args, "--connected")...).want(t, c.code)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 5 {
		t.Errorf("the authorizer saw only %v", seen)
	}
}
