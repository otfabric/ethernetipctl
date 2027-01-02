// SPDX-License-Identifier: MIT

package adapter

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/logixsim"
	"github.com/otfabric/go-ethernetip/server"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/types"
)

func TestAdmitted(t *testing.T) {
	clients, err := parseClients([]string{"192.0.2.7", "10.1.0.0/16", "::ffff:198.51.100.9"})
	if err != nil {
		t.Fatal(err)
	}
	s := &simulation{clients: clients}
	tcp := func(a string) net.Addr {
		return net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(a), 5000))
	}
	for a, want := range map[string]bool{
		"192.0.2.7": true, "::ffff:192.0.2.7": true, "192.0.2.8": false, "10.1.255.1": true, "10.2.0.1": false,
		"2001:db8::5": false, "::1": false, "::": false, "::ffff:10.1.2.3": true, "::ffff:10.2.0.1": false, "fe80::1%eth0": false, "127.0.0.1": false, "198.51.100.9": true,
	} {
		udp := net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(a), 5000))
		if s.admitted(tcp(a)) != want || s.admitted(udp) != want {
			t.Errorf("%s: want %v", a, want)
		}
	}
	if s.admitted(nil) || s.admitted(&net.UnixAddr{Name: "x"}) || (&simulation{clients: []netip.Prefix{}}).admitted(tcp("127.0.0.1")) {
		t.Error("an address that is not named was let in")
	}
	if !(&simulation{}).admitted(tcp("127.0.0.1")) {
		t.Error("everyone is let in without a list")
	}
}

// The authorizer refuses connections and ListIdentity over UDP; only the first is an
// event, which nobody can cause with forged datagrams.
func TestAuthorizer(t *testing.T) {
	var got []types.AdapterEvent
	e := newEmitter(func(ev types.AdapterEvent) { got = append(got, ev) })
	s := &simulation{clients: []netip.Prefix{netip.MustParsePrefix("192.0.2.7/32")}}
	ask := s.authorizer(e)
	stranger, named := server.Peer{Remote: &net.UDPAddr{IP: net.IPv4(192, 0, 2, 8)}}, server.Peer{Remote: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 7)}}
	for _, x := range []struct {
		op      server.Operation
		refused bool
	}{
		{server.Operation{Kind: server.OpDiscovery, Peer: stranger}, true},
		{server.Operation{Kind: server.OpConnection, Peer: stranger}, true},
		{server.Operation{Kind: server.OpConnection, Peer: named}, false},
		{server.Operation{Kind: server.OpDiscovery, Peer: named}, false},
		{server.Operation{Kind: server.OpRequest, Peer: named}, false},
	} {
		if err := ask(context.Background(), x.op); errors.Is(err, errNotNamed) != x.refused {
			t.Errorf("%v of %v: %v", x.op.Kind, x.op.Peer.Remote, err)
		}
	}
	e.close(time.Second)
	if len(got) != 1 || got[0].Event != "client-refused" || got[0].Remote != "192.0.2.8:0" {
		t.Errorf("events %+v", got)
	}
}

func TestFaultKinds(t *testing.T) {
	for i, name := range FaultKinds() {
		f, err := (&Fault{Kind: name, Delay: "5ms"}).fault()
		if err != nil || f.Kind != logixsim.FaultKind(i+1) || f.Kind.String() != name || f.Delay != 5*time.Millisecond {
			t.Errorf("%s: %+v %v", name, f, err)
		}
	}
}

// FuzzScenario feeds scenario files: none panics, and one that is accepted plays.
func FuzzScenario(f *testing.F) {
	const project = "../../testdata/line.L5X"
	sample, err := os.ReadFile("../../testdata/scenario.yaml")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(sample, false)
	f.Add([]byte(`{"repeat": "1s", "steps": [{"at": "0s", "set": [{"tag": "Pump1.Speed", "type": "DINT", "value": "1"}]}]}`), true)
	f.Add([]byte("faults: [{kind: refuse, status: 2, skip: 1, times: 2}, {kind: delay, delay: 1ms}]"), false)
	f.Add([]byte("steps: [{at: 9223372036s, set: [{tag: LineSpeed, type: DINT, value: 1}]}]"), false)
	f.Add([]byte("a: &a [1]\nb: [*a, *a]\n"), false)
	f.Fuzz(func(t *testing.T, data []byte, asJSON bool) {
		name := "scenario.yaml"
		if asJSON {
			name = "scenario.json"
		}
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := Prepare(t.Context(), &config.AdapterConfig{Project: project, Scenario: path, AllowAnyClient: true})
		if err != nil {
			return
		}
		if p.sim.player != nil && p.sim.scenario.Repeat == "" {
			if err := p.sim.player.Advance(1 << 62); err != nil {
				t.Fatalf("an accepted scenario does not play: %v", err)
			}
		}
	})
}
