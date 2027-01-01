// SPDX-License-Identifier: MIT

package eip

import (
	"testing"
	"time"
)

// The bounds of what waits for a slow stdout and of what a snapshot report lists are those
// of LIMITATIONS.md and docs/json-output.md.
func TestBoundsAreTheDocumentedOnes(t *testing.T) {
	if maxQueuedSamples != 1024 || maxQueuedData != 4<<20 || maxListed != 32<<20 || writeGrace != time.Second {
		t.Errorf("samples %d, hex %d, listed %d, grace %v", maxQueuedSamples, maxQueuedData, maxListed, writeGrace)
	}
}
