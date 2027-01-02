// SPDX-License-Identifier: MIT

package eip

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/client"
	"github.com/otfabric/go-ethernetip/server"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/leakcheck"
)

// The samples waiting for the output are bounded in number and in data: the oldest are
// dropped and counted, the latest is kept.
func TestSamplerQueueIsBounded(t *testing.T) {
	s := &sampler{notify: make(chan struct{}, 1)}
	for i := range maxQueuedSamples + 10 {
		s.input([]byte{byte(i)}, true, 0)
	}
	q := s.take()
	if len(q) != maxQueuedSamples || q[0].Seq != 11 || q[len(q)-1].Seq != uint64(maxQueuedSamples+10) || s.droppedSamples() != 10 {
		t.Fatalf("%d queued, seq %d to %d, %d dropped", len(q), q[0].Seq, q[len(q)-1].Seq, s.droppedSamples())
	}

	big := bytes.Repeat([]byte{0xAB}, maxScannerSize) // 130000 octets of hex each
	for range 40 {
		s.input(big, true, 0)
	}
	if q := s.take(); len(q) != maxQueuedData/(2*maxScannerSize) || s.droppedSamples() != 10+40-uint64(len(q)) {
		t.Errorf("%d samples of %d octets queued, %d dropped", len(q), len(big), s.droppedSamples())
	}

	// A sample larger than the data bound is still written: the latest is always kept.
	old := maxQueuedData
	t.Cleanup(func() { maxQueuedData = old })
	maxQueuedData = 10
	for range 3 {
		s.input([]byte{1, 2, 3, 4, 5, 6, 7, 8}, true, 0)
	}
	if q := s.take(); len(q) != 1 || q[0].Data != "0102030405060708" {
		t.Errorf("queue %+v", q)
	}
}

// startIOServer starts a go-ethernetip adapter on loopback with input assembly 100 and the
// input-only heartbeat point 152.
func startIOServer(t *testing.T, opts ...server.Option) (string, *server.Assembly) {
	t.Helper()
	srv, err := server.New(append(opts, server.WithIOAddress("127.0.0.1:0"))...)
	if err != nil {
		t.Fatal(err)
	}
	in, err := srv.AddAssembly(100, server.AssemblyInput, 32)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.AddAssembly(152, server.AssemblyInputOnly, 0); err != nil {
		t.Fatal(err)
	}
	return serve(t, srv), in
}

// serve runs srv on loopback until the test ends, and returns its address.
func serve(t *testing.T, srv *server.Server) string {
	t.Helper()
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve() }()
	t.Cleanup(func() {
		_ = srv.Close()
		if err := <-done; !errors.Is(err, ethernetip.ErrClosed) {
			t.Errorf("Serve returned %v", err)
		}
	})
	return srv.Addr().String()
}

// While the output takes no samples the queue stays within its bound, and an interrupt
// ends the stream with the samples already waiting and the count of those dropped.
func TestIOWithAStalledOutput(t *testing.T) {
	leakcheck.Check(t)
	addr, in := startIOServer(t)
	// The input changes every millisecond: every packet the target sends is a new sample.
	stopInput := make(chan struct{})
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		data := make([]byte, 32)
		for {
			select {
			case <-stopInput:
				return
			case <-tick.C:
				data[0]++
				_ = in.SetData(data)
			}
		}
	}()
	defer func() { close(stopInput); <-inputDone }()
	oldMax, oldHook := maxQueuedSamples, sampleQueued
	t.Cleanup(func() { maxQueuedSamples, sampleQueued = oldMax, oldHook })
	maxQueuedSamples = 8
	const pushes = 40
	var longest, n atomic.Int64
	full := make(chan struct{})
	var once sync.Once
	sampleQueued = func(l int) { // called by one goroutine at a time, under the sampler's lock
		if int64(l) > longest.Load() {
			longest.Store(int64(l))
		}
		if n.Add(1) == pushes {
			once.Do(func() { close(full) })
		}
	}

	release := make(chan struct{})
	var writes atomic.Int64
	write := func(any) error {
		if writes.Add(1) > 1 {
			<-release // the output stalls after the first sample
		}
		return nil
	}
	g := config.NewGlobal()
	g.Timeout = 5 * time.Second
	var stderr bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := config.IOConfig{IOAddress: "127.0.0.1:0", IOConnConfig: config.IOConnConfig{
		ConnectionPathConfig: config.ConnectionPathConfig{Output: 152, Input: 100}, InputSize: 32, RPI: 2 * time.Millisecond,
		TimeoutMultiplier: 7}} // a timeout of about a second: a loaded machine keeps the connection
	type result struct {
		code int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		code, err := Env{Global: g, Stderr: &stderr}.IO(ctx, addr, cfg, write, &stderr)
		done <- result{code, err}
	}()

	select {
	case <-full:
	case <-time.After(10 * time.Second):
		cancel()
		close(release)
		<-done
		t.Fatalf("%d samples in 10 s, %d written: %s", n.Load(), writes.Load(), stderr.String())
	}
	cancel()
	close(release)
	select {
	case r := <-done:
		if r.err != nil || r.code != 0 {
			t.Fatalf("exit %d: %v", r.code, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("io did not stop after the interrupt")
	}
	if l := longest.Load(); l > int64(maxQueuedSamples) {
		t.Errorf("%d samples queued, at most %d", l, maxQueuedSamples)
	}
	if w := writes.Load(); w > int64(1+3*maxQueuedSamples) {
		t.Errorf("%d samples written after %d arrived with a stalled output", w, pushes)
	}
	if !bytes.Contains(stderr.Bytes(), []byte("sample(s) not written: the output did not keep up\n")) {
		t.Errorf("summary: %s", stderr.String())
	}
}

// TestScannerConfigStartsWithOutputAndIdle: the output data and the idle
// state go into the scanner's configuration, so the first datagram carries
// them; without output, no Output is set.
func TestScannerConfigStartsWithOutputAndIdle(t *testing.T) {
	out := []byte{1, 2, 3, 4}
	for _, idle := range []bool{true, false} {
		sc := scannerConfig(config.IOConfig{IOConnConfig: config.IOConnConfig{OutputSize: 4}, Idle: idle}, out, nil, nil)
		if !bytes.Equal(sc.Output, out) || sc.Idle != idle {
			t.Errorf("idle %v: Output %x, Idle %v", idle, sc.Output, sc.Idle)
		}
	}
	if sc := scannerConfig(config.IOConfig{}, []byte{}, nil, nil); sc.Output != nil {
		t.Errorf("no output: Output %x", sc.Output)
	}
}

// TestMulticastInterfaceResolves: --multicast-interface by name and by an IPv4 address of
// the interface give the same interface; nothing is joined, so it runs everywhere.
func TestMulticastInterfaceResolves(t *testing.T) {
	ifs, _ := net.Interfaces()
	for i := range ifs {
		addrs, _ := ifs[i].Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			for _, name := range []string{ifs[i].Name, n.IP.String()} {
				got, err := multicastInterface(config.IOConfig{IOConnConfig: config.IOConnConfig{Multicast: true}, MulticastInterface: " " + name + " "})
				if err != nil || got == nil || got.Index != ifs[i].Index {
					t.Errorf("%s: %+v, %v", name, got, err)
				}
			}
			return
		}
	}
	t.Skip("no interface with an IPv4 address")
}

// TestCheckIOKeyAndPathSize: the key counts in the 255 words of the connection path.
func TestCheckIOKeyAndPathSize(t *testing.T) {
	c := config.IOConnConfig{ConnectionPathConfig: config.ConnectionPathConfig{Output: 150, Input: 100}, RPI: time.Millisecond}
	// The path of the points (5 words plus the data segment's 1) and 248 words of data: 254.
	c.ConfigData = strings.Repeat("00", 2*248)
	if _, err := checkIO(c); err != nil {
		t.Fatalf("without a key: %v", err)
	}
	c.Key = "1/12/42/3.7"
	if _, err := checkIO(c); err == nil || !strings.Contains(err.Error(), "with --key") {
		t.Fatalf("with a key: %v", err)
	}
}

// The data of OnInput is the scanner's, valid only during the call (SAFE-R02). The
// scanner reuses it once the callback returns: neither the queued sample nor the value
// --changes compares with may change with it.
func TestSamplerDoesNotKeepTheBorrowedData(t *testing.T) {
	s := &sampler{changes: true, notify: make(chan struct{}, 1)}
	buf := []byte{1, 2, 3, 4}
	s.input(buf, true, 0)
	copy(buf, []byte{0xEE, 0xEE, 0xEE, 0xEE}) // the scanner reuses its buffer

	// The same data again is no change: the sampler compares with its own copy.
	s.input([]byte{1, 2, 3, 4}, true, 0)
	// Data equal to what the reused buffer now holds is a change.
	s.input([]byte{0xEE, 0xEE, 0xEE, 0xEE}, true, 0)

	q := s.take()
	if len(q) != 2 || q[0].Data != "01020304" || q[1].Data != "eeeeeeee" {
		t.Fatalf("samples %+v", q)
	}
}

// onClosed closes its channel when the target closed a connection.
type onClosed struct {
	ethernetip.NopMetrics
	c chan struct{}
}

var _ ethernetip.ServerMetrics = onClosed{}

func (o onClosed) OnHandled(net.Addr, cip.Service, cip.GeneralStatus, time.Duration) {
}
func (o onClosed) OnConnectionOpened(net.Addr, ethernetip.ConnectionInfo)        {}
func (o onClosed) OnConnectionClosed(net.Addr, ethernetip.ConnectionInfo, error) { close(o.c) }

// The connection is closed when the stream ends, and not when its last records are written: they
// have their time after it, and the stream is complete.
func TestIOClosesBeforeItsLastRecords(t *testing.T) {
	old := writeGrace
	t.Cleanup(func() { writeGrace = old })
	writeGrace = time.Minute
	closed := onClosed{c: make(chan struct{})}
	addr, _ := startIOServer(t, server.WithMetrics(closed))
	g := config.NewGlobal()
	g.Timeout = 5 * time.Second
	var stderr bytes.Buffer
	cfg := config.IOConfig{IOAddress: "127.0.0.1:0", Duration: 100 * time.Millisecond, IOConnConfig: config.IOConnConfig{
		ConnectionPathConfig: config.ConnectionPathConfig{Output: 152, Input: 100}, InputSize: 32, RPI: 5 * time.Millisecond, TimeoutMultiplier: 7}}
	wrote := 0
	code, err := Env{Global: g, Stderr: &stderr}.IO(t.Context(), addr, cfg, func(any) error {
		select {
		case <-closed.c:
			wrote++
			return nil
		case <-time.After(30 * time.Second):
			return errors.New("the connection is still open")
		}
	}, &stderr)
	if code != 0 || err != nil || wrote == 0 || !strings.Contains(stderr.String(), fmt.Sprintf("%d sample(s) written; ", wrote)) || !strings.Contains(stderr.String(), "; state connected\n") {
		t.Errorf("exit %d, %v, %d records\n%s", code, err, wrote, stderr.String())
	}
}

// nextTriad says what the next connection gets, at the end of the count too: 1 comes after 65535,
// for 0 is no number of a connection.
func TestNextTriad(t *testing.T) {
	c, err := client.New("127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	// nextTriad takes a number itself, and another when that is the last of the count.
	for last, want := range map[uint16]uint16{1: 3, math.MaxUint16 - 3: math.MaxUint16 - 1, math.MaxUint16 - 2: math.MaxUint16, math.MaxUint16 - 1: 2, math.MaxUint16: 2} {
		for range math.MaxUint16 + 1 {
			if c.NewTriad().Serial == last {
				break
			}
		}
		said := nextTriad(c)
		if got := c.NewTriad(); said.Serial != want || got != said {
			t.Errorf("after %d: said %v, the connection has %v, want the number %d", last, said, got, want)
		}
	}
}
