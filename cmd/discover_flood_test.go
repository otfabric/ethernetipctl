// SPDX-License-Identifier: MIT

//go:build flood

// The tests of discover among datagrams without end. They fill the loopback of the host, where the
// system then drops datagrams of others, so they run by themselves: `make flood`.

package cmd

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/ethernetipctl/internal/eip"
)

// answerForever answers the first request that the address it returns gets, as one device more
// each time, until the function it returns is called. On Linux each has an address of its own (all
// of 127/8 is this host); elsewhere they are 200 ports of one address, which is one device.
// asked is closed when the request came.
func answerForever(t *testing.T, template []byte) (addr string, asked <-chan struct{}, end func()) {
	t.Helper()
	came := make(chan struct{})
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
		close(came)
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
	return dev.LocalAddr().String(), came, func() {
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
func TestFloodOfAnswers(t *testing.T) {
	f := startFixture(t)
	f.requireUDP(t)
	template := listIdentityReply(t, f)
	most := 1
	if runtime.GOOS == "linux" {
		most = eip.MaxDiscoverDevices
	}
	// The one request of the command may be lost: no answer can come then, and it is given again.
	// Once it arrived the answers do not stop, and the command has to end with them.
	once := func(more ...string) (r result, came bool) {
		t.Helper()
		addr, asked, end := answerForever(t, template)
		defer end() // or the datagrams of one crowd out those of the next
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		lost := time.AfterFunc(10*time.Second, func() {
			select {
			case <-asked:
			default:
				cancel()
			}
		})
		defer lost.Stop()
		r = runCtx(t, ctx, append([]string{"discover", "--address", addr, "--format", "json"}, more...)...)
		select {
		case <-asked:
			return r, true
		default:
			return r, false
		}
	}
	discover := func(more ...string) map[string]any {
		t.Helper()
		for end := time.Now().Add(answerWithin); time.Now().Before(end); {
			r, came := once(more...)
			if !came {
				continue
			}
			// On a busy host none may have arrived within a --wait of 250 ms.
			if m := r.want(t, 0).json(t); m["found"] != 0.0 {
				return m
			}
		}
		t.Fatalf("%v: no answer within %v", more, answerWithin)
		return nil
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

// A discover answered by a flood: garbage, replies to another request, and many devices.
// The result keeps to --max-devices, ends within --wait, and stays valid JSON.
func TestFloodOfGarbage(t *testing.T) {
	f := startFixture(t)
	f.requireUDP(t)
	template := listIdentityReply(t, f)
	dev, err := net.ListenPacket("udp4", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = dev.Close() })
	const responders = 40
	var socks []net.PacketConn
	// A device is an IP address. Only on Linux has this host more than one without being set up.
	address, want := "127.0.0.1:0", 1.0
	if runtime.GOOS == "linux" {
		address, want = "127.0.1.%d:0", 10
	}
	for i := range responders {
		s, err := net.ListenPacket("udp4", strings.Replace(address, "%d", fmt.Sprint(i+1), 1))
		must(t, err)
		socks = append(socks, s)
	}
	t.Cleanup(func() {
		for _, s := range socks {
			_ = s.Close()
		}
	})
	rnd := rand.New(rand.NewPCG(5, 6))
	done, stop, asked := make(chan struct{}), make(chan struct{}), make(chan struct{})
	stopDevices := sync.OnceFunc(func() { close(stop) })
	t.Cleanup(stopDevices)
	go func() {
		defer close(done)
		buf := make([]byte, 1500)
		n, from, err := dev.ReadFrom(buf)
		if err != nil || n < 24 {
			return
		}
		close(asked)
		ctx := buf[12:20]
		junk := make([]byte, 1400)
		for i := 0; i < 500; i++ {
			for j := range junk[:rnd.IntN(len(junk))] {
				junk[j] = byte(rnd.UintN(256))
			}
			_, _ = dev.WriteTo(junk[:rnd.IntN(len(junk))], from)
			if i%50 == 0 {
				// A reply to another request: wrong sender context.
				other := append([]byte(nil), template...)
				other[12] ^= 0xFF
				_, _ = dev.WriteTo(other, from)
				// A reply whose header promises more than the datagram holds.
				lie := append([]byte(nil), template...)
				binary.LittleEndian.PutUint16(lie[2:], 0xFFFF)
				copy(lie[12:20], ctx)
				_, _ = dev.WriteTo(lie, from)
			}
		}
		good := append([]byte(nil), template...)
		copy(good[12:20], ctx)
		// The flood can fill the command's receive buffer (Linux's default
		// is about 208 KiB): until the command has read the junk, the kernel
		// drops what follows, and a command scheduled late on a busy
		// machine missed every reply (ethernetipctl#26). The devices repeat
		// their replies, more duplicates, until the command is done.
		for {
			for _, s := range socks {
				for range 5 { // duplicates of each device
					_, _ = s.WriteTo(good, from)
				}
			}
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	var r result
	start := time.Now()
	for came, end := false, start.Add(answerWithin); !came; { // the one request of the command can be lost
		start = time.Now()
		r = run(t, "discover", "--address", dev.LocalAddr().String(), "--wait", "2s", "--max-devices", "10", "--format", "json").want(t, 0)
		select {
		case <-asked:
			came = true
		default:
			if time.Now().After(end) {
				t.Fatalf("no request arrived within %v", answerWithin)
			}
		}
	}
	stopDevices()
	m := r.json(t)
	if m["found"] != want {
		t.Errorf("found %v, want %v (--max-devices 10)", m["found"], want)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("discover took %v", d)
	}
	<-done

	// The largest --max-devices is taken.
	run(t, "discover", "--address", dev.LocalAddr().String(), "--wait", "300ms", "--max-devices", "65536").want(t, 0)
	// Without --max-devices the duplicates are counted once.
	dev2, err := net.ListenPacket("udp4", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = dev2.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := dev2.ReadFrom(buf)
			if err != nil || n < 24 {
				return
			}
			good := append([]byte(nil), template...)
			copy(good[12:20], buf[12:20])
			for range 200 {
				_, _ = dev2.WriteTo(good, from)
			}
		}
	}()
	m = discovered(t, "--address", dev2.LocalAddr().String(), "--wait", "300ms", "--format", "json").json(t)
	if m["found"] != 1.0 {
		t.Errorf("200 replies of one device: found %v", m["found"])
	}
}

// listIdentityReply captures the fixture's answer to ListIdentity over UDP: a real
// identity item to replay with another sender context.
func listIdentityReply(t *testing.T, f *fixture) []byte {
	t.Helper()
	c, err := net.Dial("udp4", f.srv.UDPAddr().String())
	must(t, err)
	defer func() { _ = c.Close() }()
	buf := make([]byte, 1500)
	for end := time.Now().Add(answerWithin); time.Now().Before(end); { // a datagram can be lost
		_, err = c.Write(encapHeader{command: cmdListIdentity}.encode(nil))
		must(t, err)
		must(t, c.SetReadDeadline(time.Now().Add(time.Second)))
		if n, err := c.Read(buf); err == nil {
			return append([]byte(nil), buf[:n]...)
		}
	}
	t.Fatalf("no answer within %v", answerWithin)
	return nil
}
