package adapter

import (
	"context"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/encap"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/leakcheck"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// gateLogger blocks its first entry until release is closed, after closing entered.
type gateLogger struct {
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (l *gateLogger) entry() {
	l.once.Do(func() {
		close(l.entered)
		<-l.release
	})
}

func (l *gateLogger) Debugf(string, ...any) { l.entry() }
func (l *gateLogger) Infof(string, ...any)  { l.entry() }
func (l *gateLogger) Warnf(string, ...any)  { l.entry() }
func (l *gateLogger) Errorf(string, ...any) { l.entry() }

// TestLogDroppedEvent: when the server leaves out entries of the logger (more than 256
// wait while it blocks), a "log-dropped" event after "stopping" gives their number.
func TestLogDroppedEvent(t *testing.T) {
	leakcheck.Check(t)
	logger := &gateLogger{entered: make(chan struct{}), release: make(chan struct{})}
	released := sync.OnceFunc(func() { close(logger.release) })
	t.Cleanup(released)
	var mu sync.Mutex
	var events []types.AdapterEvent
	listening := make(chan string, 1)
	collect := func(ev types.AdapterEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		if ev.Event == "listening" {
			listening <- ev.Address
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	cfg := &config.AdapterConfig{Listen: "127.0.0.1:0", IOAddress: "127.0.0.1:0"}
	go func() { done <- Run(ctx, cfg, config.NewGlobal(), logger, collect) }()
	var addr string
	select {
	case addr = <-listening:
	case <-time.After(10 * time.Second):
		t.Fatal("the adapter is not listening")
	}
	select {
	case <-logger.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the server wrote no log entry")
	}
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	// 300 packets with options: each is discarded with a debug entry, while the
	// logger holds the first entry.
	discarded, err := encap.Packet{Header: encap.Header{Command: encap.CommandListServices, Options: 1}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	listServices, err := encap.Packet{Header: encap.Header{Command: encap.CommandListServices}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(append(append([]byte(nil), []byte(strings.Repeat(string(discarded), 300))...), listServices...)); err != nil {
		t.Fatal(err)
	}
	// The answer to the last packet: the session handled every one before it.
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, _, err := encap.ReadPacket(c, nil, 0); err != nil {
		t.Fatalf("no answer to ListServices: %v", err)
	}
	released()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not return")
	}
	mu.Lock()
	defer mu.Unlock()
	stopping := -1
	for i, ev := range events {
		switch ev.Event {
		case "stopping":
			stopping = i
		case "log-dropped":
			if stopping < 0 || i < stopping {
				t.Fatalf("log-dropped before stopping: %+v", events)
			}
			n, err := strconv.Atoi(strings.Fields(ev.Detail)[0])
			if err != nil || n < 300-256 {
				t.Fatalf("log-dropped %q, want at least %d entries", ev.Detail, 300-256)
			}
			return
		}
	}
	t.Fatalf("no log-dropped event in %+v", events)
}

// TestNoLogDroppedEventWithoutLogger: the adapter without --debug has no log, and reports
// no log-dropped event.
func TestNoLogDroppedEventWithoutLogger(t *testing.T) {
	leakcheck.Check(t)
	var mu sync.Mutex
	var names []string
	cfg := &config.AdapterConfig{Listen: "127.0.0.1:0", IOAddress: "127.0.0.1:0", Duration: 100 * time.Millisecond}
	if err := Run(context.Background(), cfg, config.NewGlobal(), ethernetip.NopLogger(), func(ev types.AdapterEvent) {
		mu.Lock()
		names = append(names, ev.Event)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, n := range names {
		if n == "log-dropped" {
			t.Fatalf("log-dropped without a logger: %v", names)
		}
	}
}
