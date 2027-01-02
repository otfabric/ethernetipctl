// SPDX-License-Identifier: MIT

package cmd

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/leakcheck"
)

// The parallel tests are of two kinds, and never run beside the other kind: what a test that waits
// for an answer allows for it is short, and would end while others have the processors.
var kinds = struct {
	*sync.Cond
	waiting, busy int // the tests that run
}{Cond: sync.NewCond(new(sync.Mutex))}

// waits is for a parallel test that waits for a timeout, an answer or a duration most of its time.
func waits(t *testing.T) {
	t.Helper()
	t.Parallel()
	begin(t, &kinds.waiting, func() bool { return kinds.busy == 0 })
}

// busy is for a parallel test that works on much data all the time: no more of them at once than
// processors.
func busy(t *testing.T) {
	t.Helper()
	t.Parallel()
	begin(t, &kinds.busy, func() bool { return kinds.waiting == 0 && kinds.busy < runtime.GOMAXPROCS(0) })
}

// begin counts the test in n from the moment that it may run to its end.
func begin(t *testing.T, n *int, may func() bool) {
	add := func(d int) {
		*n += d
		kinds.Broadcast()
	}
	kinds.L.Lock()
	defer kinds.L.Unlock()
	for !may() {
		kinds.Wait()
	}
	add(1)
	t.Cleanup(func() {
		kinds.L.Lock()
		defer kinds.L.Unlock()
		add(-1)
	})
}

// TestMain fails the package when a goroutine of go-ethernetip or of the tool started by
// its tests is still running once they have all passed (TEST-006).
func TestMain(m *testing.M) {
	flag.Parse()
	// Most of the parallel tests wait, and need no processor meanwhile (waits and busy).
	if p := flag.Lookup("test.parallel"); p.Value.String() == p.DefValue {
		if err := p.Value.Set(strconv.Itoa(max(runtime.GOMAXPROCS(0), 32))); err != nil {
			panic(err)
		}
	}
	before := leakcheck.Take()
	code := m.Run()
	if code == 0 {
		if left := before.Leaked(); len(left) > 0 {
			fmt.Fprintln(os.Stderr, leakcheck.Report(left))
			code = 1
		}
	}
	os.Exit(code)
}
