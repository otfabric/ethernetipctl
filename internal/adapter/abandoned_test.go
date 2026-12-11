// SPDX-License-Identifier: MIT

package adapter

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/leakcheck"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// TestAbandonedEvent: when the server's Close stops waiting for a goroutine still in the
// tool's code (here a --debug log that does not return), an "abandoned" event after
// "stopping" gives their number, and Run still returns within the close bound. Once the
// log returns, nothing is left running.
func TestAbandonedEvent(t *testing.T) {
	leakcheck.Check(t)
	old := closeTimeout
	t.Cleanup(func() { closeTimeout = old })
	closeTimeout = 200 * time.Millisecond

	logger := &gateLogger{entered: make(chan struct{}), release: make(chan struct{})}
	released := sync.OnceFunc(func() { close(logger.release) })
	t.Cleanup(released)
	var mu sync.Mutex
	var events []types.AdapterEvent
	collect := func(ev types.AdapterEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	cfg := &config.AdapterConfig{Listen: "127.0.0.1:0", IOAddress: "127.0.0.1:0"}
	go func() { done <- Run(ctx, cfg, config.NewGlobal(), logger, collect) }()
	select {
	case <-logger.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the server wrote no log entry")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return while the log blocks")
	}
	released()

	mu.Lock()
	defer mu.Unlock()
	stopping := -1
	for i, ev := range events {
		switch ev.Event {
		case "stopping":
			stopping = i
		case "abandoned":
			if stopping < 0 {
				t.Fatalf("abandoned before stopping: %+v", events)
			}
			if !strings.HasPrefix(ev.Detail, "1 server goroutine(s)") {
				t.Fatalf("abandoned %q, want 1 goroutine", ev.Detail)
			}
			return
		}
	}
	t.Fatalf("no abandoned event in %+v", events)
}

// The ordinary adapter abandons nothing, and reports nothing.
func TestNoAbandonedEvent(t *testing.T) {
	leakcheck.Check(t)
	var mu sync.Mutex
	var events []types.AdapterEvent
	cfg := &config.AdapterConfig{Listen: "127.0.0.1:0", IOAddress: "127.0.0.1:0", Duration: 100 * time.Millisecond}
	if err := Run(context.Background(), cfg, config.NewGlobal(), nil, func(ev types.AdapterEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, ev := range events {
		if ev.Event == "abandoned" {
			t.Fatalf("abandoned event %+v", ev)
		}
	}
}
