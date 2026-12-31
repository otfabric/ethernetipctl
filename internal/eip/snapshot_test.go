// SPDX-License-Identifier: MIT

package eip

import (
	"fmt"
	"path/filepath"
	"testing"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
)

// A controller that changed is told as that, also when the change showed as a refusal.
func TestSnapshotErrChanged(t *testing.T) {
	err := fmt.Errorf("logixsnapshot: %w: %w", logix.ErrChanged, &ethernetip.CIPError{Status: cip.StatusPathDestinationUnknown})
	e, ok := errs.As(snapshotErr("", err))
	if !ok || e.Code != errs.CodeControllerChanged || e.Kind != errs.KindProtocol {
		t.Errorf("%+v", e)
	}
}

// A report lists names and values up to a bound, counts the rest, and has the outcomes of
// all.
func TestSnapshotReportIsBounded(t *testing.T) {
	defer func(n int) { maxListed = n }(maxListed)
	before, after := filepath.Join("..", "..", "testdata", "snapshot.json"), filepath.Join("..", "..", "testdata", "snapshot-after.json")
	all, err := Env{}.SnapshotCompare(t.Context(), []string{before, after}, config.SnapshotCompareConfig{})
	if err != nil {
		t.Fatal(err)
	}
	whole, err := SnapshotInspect(before)
	if err != nil {
		t.Fatal(err)
	}
	maxListed = 1
	r, err := Env{}.SnapshotCompare(t.Context(), []string{before, after}, config.SnapshotCompareConfig{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range all.Tags {
		n += len(x.Differences)
	}
	for _, x := range all.Types {
		n += len(x.Differences)
	}
	if all.Omitted != 0 || n == 0 || r.Omitted != n || r.Outcome != all.Outcome || fmt.Sprint(r.Summary) != fmt.Sprint(all.Summary) || len(r.Tags) != len(all.Tags) {
		t.Errorf("%d of %d omitted: %+v", r.Omitted, n, r)
	}
	i, err := SnapshotInspect(before)
	if err != nil {
		t.Fatal(err)
	}
	if whole.Omitted != 0 || whole.Failed == 0 || i.Omitted == 0 || i.Failed != whole.Failed {
		t.Errorf("%d omitted, %d failed", i.Omitted, i.Failed)
	}
}
