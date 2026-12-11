// SPDX-License-Identifier: MIT

// Package leakcheck finds goroutines of go-ethernetip or of the tool that outlive a test
// (TEST-006). It is used by tests only.
package leakcheck

import (
	"fmt"
	"runtime"
	"strings"
	"time"
)

// Wait is how long a check waits for goroutines that are still ending.
var Wait = 5 * time.Second

// owned marks the goroutines a check looks at: those running code of go-ethernetip or
// of the tool. Goroutines of the runtime and of the testing package are not leaks.
const owned = "github.com/otfabric/"

// Snapshot is the set of goroutines running when it was taken.
type Snapshot map[string]bool

// Take records the goroutines running now.
func Take() Snapshot {
	s := Snapshot{}
	for _, g := range stacks() {
		s[id(g)] = true
	}
	return s
}

// Leaked waits up to Wait for the goroutines started since s, that run code of
// go-ethernetip or of the tool, to end; it returns the stacks of those still running.
func (s Snapshot) Leaked() []string {
	deadline := time.Now().Add(Wait)
	for {
		var left []string
		for _, g := range stacks() {
			if !s[id(g)] && strings.Contains(g, owned) {
				left = append(left, g)
			}
		}
		if len(left) == 0 || time.Now().After(deadline) {
			return left
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TB is the part of testing.TB a check uses.
type TB interface {
	Helper()
	Cleanup(func())
	Errorf(format string, args ...any)
}

// Check fails the test when a goroutine of go-ethernetip or of the tool started during
// the test is still running after it, its cleanups included. Call it first in the test,
// so that it runs after every other cleanup.
func Check(t TB) {
	t.Helper()
	s := Take()
	t.Cleanup(func() {
		if left := s.Leaked(); len(left) > 0 {
			t.Errorf("%s", Report(left))
		}
	})
}

// Report describes leaked goroutines.
func Report(left []string) string {
	return fmt.Sprintf("%d goroutine(s) outlived the test:\n\n%s", len(left), strings.Join(left, "\n\n"))
}

// stacks returns the stack of every goroutine.
func stacks() []string {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			return strings.Split(strings.TrimSpace(string(buf[:n])), "\n\n")
		}
		buf = make([]byte, 2*len(buf))
	}
}

// id returns the "goroutine N" of a stack.
func id(stack string) string {
	if i := strings.Index(stack, " ["); i > 0 {
		return stack[:i]
	}
	return stack
}
