// SPDX-License-Identifier: MIT

package adapter

import (
	"fmt"
	"os"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/leakcheck"
)

// TestMain fails the package when a goroutine of go-ethernetip or of the tool started by
// its tests is still running once they have all passed (TEST-006).
func TestMain(m *testing.M) {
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
