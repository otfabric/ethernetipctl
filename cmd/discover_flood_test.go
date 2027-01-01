// SPDX-License-Identifier: MIT

package cmd

import (
	"fmt"
	"net"
	"runtime"
	"sync"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/eip"
)

// answerForever answers the first request that the address it returns gets, as one device more
// each time, until the function it returns is called. On Linux each has an address of its own (all
// of 127/8 is this host); elsewhere they are 200 ports of one address, which is one device.
func answerForever(t *testing.T, template []byte) (addr string, end func()) {
	t.Helper()
	dev, err := net.ListenPacket("udp4", "127.0.0.1:0")
	must(t, err)
	stop := make(chan struct{})
	sockets := make([]net.PacketConn, 200)
	sender := func(i int) (net.PacketConn, error) {
		i %= len(sockets)
		if sockets[i] == nil {
			s, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				return nil, err
			}
			sockets[i] = s
		}
		return sockets[i], nil
	}
	if runtime.GOOS == "linux" {
		sender = func(i int) (net.PacketConn, error) {
			if last := sockets[0]; last != nil {
				_ = last.Close()
			}
			s, err := net.ListenPacket("udp4", fmt.Sprintf("127.%d.%d.%d:0", 1+i>>16%100, i>>8&0xFF, i&0xFF))
			if err != nil {
				return nil, err
			}
			sockets[0] = s
			return s, nil
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		buf := make([]byte, 1500)
		n, from, err := dev.ReadFrom(buf)
		if err != nil || n < 24 {
			return
		}
		good := append([]byte(nil), template...)
		copy(good[12:20], buf[12:20])
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if s, err := sender(i); err == nil {
				_, _ = s.WriteTo(good, from)
			}
		}
	})
	return dev.LocalAddr().String(), func() {
		close(stop)
		_ = dev.Close()
		wg.Wait()
		for _, s := range sockets {
			if s != nil {
				_ = s.Close()
			}
		}
	}
}

// More devices than --max-devices answer, and do not stop: the command ends with as many as it
// may have, and before that with --wait or a shorter --timeout.
func TestDiscoverAmongEndlessAnswers(t *testing.T) {
	f := startFixture(t)
	f.requireUDP(t)
	template := listIdentityReply(t, f)
	most := 1
	if runtime.GOOS == "linux" {
		most = eip.MaxDiscoverDevices
	}
	discover := func(more ...string) map[string]any {
		t.Helper()
		addr, end := answerForever(t, template)
		defer end() // or the datagrams of one crowd out those of the next
		args := append([]string{"discover", "--address", addr, "--format", "json"}, more...)
		return run(t, args...).want(t, 0).json(t)
	}
	m := discover("--wait", "10m", "--max-devices", fmt.Sprint(most))
	addresses := map[any]bool{}
	for _, d := range m["devices"].([]any) {
		addresses[d.(map[string]any)["address"]] = true
	}
	if m["found"] != float64(most) || len(addresses) != most {
		t.Errorf("found %v, %d addresses, want %d", m["found"], len(addresses), most)
	}
	for _, more := range [][]string{{"--wait", "250ms"}, {"--wait", "30s", "--timeout", "250ms"}, {"--wait", "250ms", "--timeout", "30s"}} {
		more = append(more, "--max-devices", fmt.Sprint(eip.MaxDiscoverDevices))
		m := discover(more...)
		for range 50 { // in 250 ms a busy machine may not get an answer across
			if m["found"] != 0.0 {
				break
			}
			m = discover(more...)
		}
		if m["wait_ms"] != 250.0 || m["found"].(float64) < 1 || m["found"] != float64(len(m["devices"].([]any))) {
			t.Errorf("%v: found %v in %v ms", more, m["found"], m["wait_ms"])
		}
	}
	// What the environment has is for requests.
	t.Setenv("ETHERNETIPCTL_TIMEOUT", "10ms")
	if m := discover("--wait", "250ms"); m["wait_ms"] != 250.0 {
		t.Errorf("with a timeout of the environment: %v ms", m["wait_ms"])
	}
}
