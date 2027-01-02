// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"encoding/binary"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// floodConn is the socket of a discovery that devices answer without end: each datagram is the
// reply of one device more, up to devices; then they start again.
type floodConn struct {
	net.PacketConn // of which nothing is used
	devices        int
	name           string
	at             func(n int) // called before each datagram, with the number of those read

	mu       sync.Mutex
	deadline time.Time
	reply    []byte
	read     int
	sent     int // requests
}

func (f *floodConn) ListenPacket(context.Context, string, string) (net.PacketConn, error) {
	return f, nil
}

func (f *floodConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	f.sent++
	item := []byte{1, 0, 0, 2, 0xAF, 0x12, 127, 0, 0, 1}      // protocol version, socket address
	item = append(item, make([]byte, 8)...)                   // and its padding
	item = append(item, 1, 0, 12, 0, 42, 0, 3, 7, 0, 0)       // vendor, type, product, revision, status
	item = binary.LittleEndian.AppendUint32(item, 0x12345678) // serial number
	item = append(append(item, byte(len(f.name))), f.name...) // product name
	item = append(item, 3)                                    // state
	data := []byte{1, 0, 0x0C, 0}                             // one item, an identity
	data = append(binary.LittleEndian.AppendUint16(data, uint16(len(item))), item...)
	f.reply = append([]byte(nil), b[:24]...)
	binary.LittleEndian.PutUint16(f.reply[2:], uint16(len(data)))
	f.reply = append(f.reply, data...)
	return len(b), nil
}

func (f *floodConn) ReadFrom(b []byte) (int, net.Addr, error) {
	f.mu.Lock()
	end := f.deadline
	f.mu.Unlock()
	if !end.IsZero() && !time.Now().Before(end) {
		return 0, nil, os.ErrDeadlineExceeded
	}
	if f.at != nil {
		f.at(f.read)
	}
	i := f.read % f.devices
	f.read++
	return copy(b, f.reply), &net.UDPAddr{IP: net.IPv4(10, byte(i>>16), byte(i>>8), byte(i)), Port: 44818}, nil
}

func (f *floodConn) SetReadDeadline(t time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deadline = t
	return nil
}

func (f *floodConn) Close() error { return nil }

// liveHeap is what is in use.
func liveHeap() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// flood is the result of a discovery that devices devices answer, with a limit of want, and what
// it holds of memory.
func flood(t *testing.T, devices, want int, name string) (r *types.DiscoverResult, held int64) {
	t.Helper()
	f := &floodConn{devices: devices, name: name}
	before := liveHeap()
	r, err := Env{Global: config.NewGlobal(), listener: f}.Discover(t.Context(), config.DiscoverConfig{Address: "10.255.255.255", Wait: 2 * time.Minute, MaxDevices: want})
	if err != nil {
		t.Fatal(err)
	}
	held = liveHeap() - before
	if r.Found != want || r.Devices.Len != want || f.read != want {
		t.Errorf("%d devices of %d answers, want %d", r.Found, f.read, want)
	}
	if f.sent != 1 {
		t.Errorf("%d requests, want one", f.sent)
	}
	return r, held
}

// A discovery keeps as many devices as --max-devices, each with a bounded amount of memory, up
// to the largest --max-devices and whatever the devices call themselves.
func TestDiscoverOfAFlood(t *testing.T) {
	const perDevice = 512
	for _, name := range []string{"a", strings.Repeat("\x01", 255)} {
		for _, devices := range []int{MaxDiscoverDevices - 1, MaxDiscoverDevices, 2 * MaxDiscoverDevices} {
			want := min(devices, MaxDiscoverDevices) // reached: what is not would be waited for
			r, held := flood(t, devices, want, name)
			if held > perDevice*int64(want) {
				t.Errorf("%d devices with names of %d: one holds %d octets, want at most %d", devices, len(name), held/int64(want), perDevice)
			}
			if last := r.Devices.At(want - 1); last.Identity.ProductName != name || last.Address == r.Devices.At(0).Address {
				t.Errorf("the last device is %+v", last)
			}
		}
	}
}

// The output of a discovery holds no more than a part of it beside the devices, also where a
// name needs six octets for one.
func TestDiscoverOutputOfAFlood(t *testing.T) {
	r, _ := flood(t, 4000, 4000, strings.Repeat("\x01", 255))
	before := liveHeap()
	for _, out := range []format.OutputFormat{"text", "table", "json"} {
		w := &heapWriter{}
		if err := format.Write(w, out, r); err != nil {
			t.Fatal(err)
		}
		if more := w.peak - before; w.n < 4<<20 || more > 1<<20 {
			t.Errorf("%s: the output of %d octets holds %d octets", out, w.n, more)
		}
	}
	runtime.KeepAlive(r)
}

// heapWriter takes the live heap every MiB.
type heapWriter struct {
	n    int
	peak int64
}

func (w *heapWriter) Write(b []byte) (int, error) {
	if w.n += len(b); w.n%(1<<20) < len(b) {
		w.peak = max(w.peak, liveHeap())
	}
	return len(b), nil
}

// Devices that answer without end do not hold up the command: it ends with --wait or with a
// shorter --timeout, with the devices that it has then, and at once when it is interrupted.
func TestDiscoverEndsInAFlood(t *testing.T) {
	const short = 50 * time.Millisecond
	for name, c := range map[string]struct{ wait, limit, want time.Duration }{
		"wait":            {short, 0, short},
		"shorter timeout": {10 * time.Second, short, short},
		"longer timeout":  {short, time.Hour, short},
		"no wait":         {0, short, short},
		"neither":         {0, 0, DefaultDiscoverWait},
	} {
		f := &floodConn{devices: 10, name: name}
		r, err := Env{Global: config.NewGlobal(), listener: f}.Discover(t.Context(), config.DiscoverConfig{Address: "10.255.255.255", Wait: c.wait, Limit: c.limit, MaxDevices: MaxDiscoverDevices})
		if err != nil {
			t.Fatal(err)
		}
		if f.sent != 1 {
			t.Errorf("%s: %d requests, want one", name, f.sent)
		}
		if r.Found != min(f.read, 10) || r.Found == 0 || r.WaitMs != ms(c.want) || r.DurationMs < ms(c.want) {
			t.Errorf("%s: %d devices, wait %v ms, took %v ms", name, r.Found, r.WaitMs, r.DurationMs)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	f := &floodConn{devices: 10, name: "x", at: func(n int) {
		if n == 100 {
			cancel()
		}
	}}
	if _, err := (Env{Global: config.NewGlobal(), listener: f}).Discover(ctx, config.DiscoverConfig{Address: "10.255.255.255", Wait: time.Hour, MaxDevices: MaxDiscoverDevices}); err == nil {
		t.Error("an interrupted discovery has no error")
	}
}
