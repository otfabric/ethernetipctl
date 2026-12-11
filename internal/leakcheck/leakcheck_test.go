// SPDX-License-Identifier: MIT

package leakcheck

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type recorder struct {
	cleanups []func()
	errors   []string
}

func (r *recorder) Helper()                   {}
func (r *recorder) Cleanup(f func())          { r.cleanups = append(r.cleanups, f) }
func (r *recorder) Errorf(f string, a ...any) { r.errors = append(r.errors, fmt.Sprintf(f, a...)) }

func (r *recorder) end() {
	for i := len(r.cleanups) - 1; i >= 0; i-- {
		r.cleanups[i]()
	}
}

// park runs in a goroutine of this module until stop is closed.
func park(stop chan struct{}, done chan struct{}) {
	defer close(done)
	<-stop
}

// A goroutine of the module that outlives the test fails it, with its stack; one that
// ends within Wait does not.
func TestCheck(t *testing.T) {
	old := Wait
	t.Cleanup(func() { Wait = old })
	Wait = 100 * time.Millisecond

	r := &recorder{}
	Check(r)
	stop, done := make(chan struct{}), make(chan struct{})
	go park(stop, done)
	r.end()
	if len(r.errors) != 1 {
		t.Fatalf("errors %q, want one", r.errors)
	}
	close(stop)
	<-done

	r = &recorder{}
	Check(r)
	stop, done = make(chan struct{}), make(chan struct{})
	go park(stop, done)
	go func() { time.Sleep(20 * time.Millisecond); close(stop) }()
	r.end()
	<-done
	if len(r.errors) != 0 {
		t.Fatalf("errors %q for a goroutine that ended within Wait", r.errors)
	}

	if s := Report([]string{"goroutine 7 [chan receive]:\nx"}); !strings.Contains(s, "1 goroutine(s)") || !strings.Contains(s, "goroutine 7") {
		t.Errorf("report %q", s)
	}
	if got := id("goroutine 12 [running]:\nmain.f()"); got != "goroutine 12" {
		t.Errorf("id %q", got)
	}
}

// TestIDWithoutState: a stack whose first line has no " [state]" is its own id,
// so an unexpected runtime format still names the goroutine rather than
// dropping it.
func TestIDWithoutState(t *testing.T) {
	for _, s := range []string{"goroutine 12", "", "[running]: no id"} {
		if got := id(s); got != s {
			t.Errorf("id(%q) = %q, want it unchanged", s, got)
		}
	}
}

// TestStacksGrowsItsBuffer: with more goroutines than fit in the first 64 KiB
// buffer, stacks retries with a larger one and still returns every goroutine.
func TestStacksGrowsItsBuffer(t *testing.T) {
	const n = 1000 // a parked goroutine's stack is well over 64 octets
	stop := make(chan struct{})
	var started, ended sync.WaitGroup
	started.Add(n)
	ended.Add(n)
	for range n {
		go func() {
			defer ended.Done()
			started.Done()
			<-stop
		}()
	}
	started.Wait()
	defer func() { close(stop); ended.Wait() }()

	all := stacks()
	if len(all) < n {
		t.Fatalf("stacks returned %d goroutines, want at least %d", len(all), n)
	}
	if size := len(strings.Join(all, "\n\n")); size <= 1<<16 {
		t.Fatalf("the stacks take %d octets, not more than the first buffer: the test does not exercise the growth", size)
	}
}
