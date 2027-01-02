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
	if maxOutputSize != 65529 || maxInputSize != 65533 || maxScannerSize != 65000 || maxWatchTags != 100 {
		t.Errorf("forward-open %d and %d, io %d, watch %d", maxOutputSize, maxInputSize, maxScannerSize, maxWatchTags)
	}
	if maxTypeName != 256 || maxIssueSection != 256 || maxFieldBits != 65536 {
		t.Errorf("type or member name %d, section %d, fields beyond the value %d", maxTypeName, maxIssueSection, maxFieldBits)
	}
}
