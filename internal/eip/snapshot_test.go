// SPDX-License-Identifier: MIT

package eip

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/logixsnapshot"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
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
	whole, err := SnapshotInspect(t.Context(), before)
	if err != nil {
		t.Fatal(err)
	}
	maxListed = 1
	r, err := Env{}.SnapshotCompare(t.Context(), []string{before, after}, config.SnapshotCompareConfig{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range all.Tags.All() {
		n += x.Differences.Len
	}
	for _, x := range all.Types.All() {
		n += x.Differences.Len
	}
	for i, x := range all.Tags.All() {
		if got := r.Tags.At(i); x.Omitted != 0 || got.Omitted != x.Differences.Len || got.Name != x.Name {
			t.Errorf("%s: %d omitted of %d", got.Name, got.Omitted, x.Differences.Len)
		}
	}
	if all.Omitted != 0 || n == 0 || r.Omitted != n || r.Outcome != all.Outcome || fmt.Sprint(r.Summary) != fmt.Sprint(all.Summary) || r.Tags.Len != all.Tags.Len {
		t.Errorf("%d of %d omitted: %+v", r.Omitted, n, r)
	}
	i, err := SnapshotInspect(t.Context(), before)
	if err != nil {
		t.Fatal(err)
	}
	if whole.Omitted != 0 || whole.Failed == 0 || i.Omitted == 0 || i.Failed != whole.Failed {
		t.Errorf("%d omitted, %d failed", i.Omitted, i.Failed)
	}
}

// longNames writes a snapshot of four tags with very long names and values elements each, whose
// names together are above the bound of the library.
func longNames(t *testing.T, values int, element string) string {
	t.Helper()
	const when = "2026-01-02T03:04:05.000000Z"
	long := strings.TrimSuffix(strings.Repeat(strings.Repeat("n", 40)+".", 24), ".")
	tags := make([]string, 4)
	for i := range tags {
		elements := strings.TrimSuffix(strings.Repeat(element+",", values), ",")
		tags[i] = fmt.Sprintf(`{"name": "T%d.%s", "type": "DINT", "dims": [%d], "access": "read-write", "from": %q, "to": %q, "value": [%s]}`, i, long, values, when, when, elements)
	}
	p := filepath.Join(t.TempDir(), "snapshot.json")
	text := fmt.Sprintf(`{"format": "otfabric-logix-snapshot", "version": 1, "started": %q, "finished": %q, "changes": "none", "types": [], "tags": [%s]}`, when, when, strings.Join(tags, ","))
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// What the library compares and does not list is counted as well, in its tag and in all, and the
// side that could not read a value is told of every one that is listed.
func TestSnapshotOmittedByTheLibrary(t *testing.T) {
	defer func(n int) { maxListed = n }(maxListed)
	const values = 15000
	unread, read := longNames(t, values, `{"$unreadable": "refused", "status": "0x0F"}`), longNames(t, values, "1")
	for _, bound := range []int{maxListed, 1 << 30} { // with the bound of this package, and without
		maxListed = bound
		r, err := Env{}.SnapshotCompare(t.Context(), []string{unread, read}, config.SnapshotCompareConfig{})
		if err != nil {
			t.Fatal(err)
		}
		omitted := 0
		for _, x := range r.Tags.All() {
			if x.Differences.Len+x.Omitted != values || x.Outcome != "unreadable" {
				t.Errorf("%s: %d listed, %d omitted, %s", x.Name[:2], x.Differences.Len, x.Omitted, x.Outcome)
			}
			for _, d := range x.Differences.All() {
				if len(d.Unreadable) != 1 || d.Unreadable[0] != "before" {
					t.Fatalf("%s...: unreadable %v", x.Name[:2], d.Unreadable)
				}
			}
			omitted += x.Omitted
		}
		if omitted == 0 || r.Omitted != omitted || r.Tags.At(3).Omitted != values {
			t.Errorf("%d omitted in all, %d in the tags", r.Omitted, omitted)
		}
		i, err := SnapshotInspect(t.Context(), unread)
		if err != nil {
			t.Fatal(err)
		}
		listed := 0
		for _, x := range i.Tags.All() {
			listed += x.Unreadable.Len
		}
		if i.Omitted == 0 || listed+i.Omitted != 4*values || i.Failed != 4 {
			t.Errorf("inspect: %d listed, %d omitted, %d failed", listed, i.Omitted, i.Failed)
		}
	}
}

// The differences of a type that are left out are counted in the type and in all.
func TestSnapshotOmittedOfTypes(t *testing.T) {
	defer func(n int) { maxListed = n }(maxListed)
	snapshot := func(member string) string {
		const when = "2026-01-02T03:04:05.000000Z"
		p := filepath.Join(t.TempDir(), "snapshot.json")
		if err := os.WriteFile(p, fmt.Appendf(nil, `{"format": "otfabric-logix-snapshot", "version": 1, "started": %[1]q, "finished": %[1]q, "changes": "none",
			"types": [{"name": "Motor", "members": [{"name": "A", "type": %[2]q}, {"name": "B", "type": %[2]q}, {"name": "C", "type": %[2]q}]}],
			"tags": [{"name": "M", "type": "Motor", "access": "read-write", "from": %[1]q, "to": %[1]q, "value": {"A": 1, "B": 2, "C": 3}}]}`, when, member), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	before, after := snapshot("DINT"), snapshot("INT")
	for bound, want := range map[int]int{1 << 20: 3, 1: 0} {
		maxListed = bound
		r, err := Env{}.SnapshotCompare(t.Context(), []string{before, after}, config.SnapshotCompareConfig{})
		if err != nil {
			t.Fatal(err)
		}
		x := r.Types.At(0)
		if r.Types.Len != 1 || x.Differences.Len != want || x.Omitted != 3-want {
			t.Errorf("bound %d: %d types, %d listed, %d omitted", bound, r.Types.Len, x.Differences.Len, x.Omitted)
		}
		if all := x.Omitted + r.Tags.At(0).Omitted; r.Omitted != all {
			t.Errorf("bound %d: %d omitted in all, want %d", bound, r.Omitted, all)
		}
		var text strings.Builder
		if err := format.Write(&text, "text", r); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(text.String(), "and 3 more differences, not listed"); got != (want == 0) {
			t.Errorf("bound %d:\n%s", bound, text.String())
		}
	}
}

// Which side could not read a value is told by its place, in structures and arrays and in any
// spelling.
func TestUnread(t *testing.T) {
	no := logixsnapshot.Value{Unreadable: &logixsnapshot.Unreadable{Code: logixsnapshot.CodeRefused}}
	yes := logixsnapshot.Value{Text: "1"}
	point := logixsnapshot.Value{Parts: []logixsnapshot.Value{yes, {Parts: []logixsnapshot.Value{yes, no}}}}
	u := newUnread(&logixsnapshot.Snapshot{
		Types: []logixsnapshot.Type{{Name: "Point", Members: []logixsnapshot.Member{{Name: "X", Type: "DINT"}, {Name: "Ys", Type: "DINT", Elements: 2}}}},
		Tags: []logixsnapshot.Tag{
			{Name: "Program:Main.Grid", Type: "Point", Dims: []int{2, 3}, Value: logixsnapshot.Value{Parts: []logixsnapshot.Value{yes, yes, yes, yes, point, no}}},
			{Name: "Gone", Value: no},
		},
	})
	for path, want := range map[string]bool{
		"[1,2]": true, "[1,1]": false, "[1,1].YS[1]": true, "[1,1].Ys[0]": false, "[1,1].X": false, "[1,1].Ys": false,
		"[1,1].Z": false, "[1]": false, "[9,9]": false, "[1,x]": false, ".X": false, "[1,1].X.Y": false, "": false,
	} {
		if got := u.has("program:main.GRID", "Program:Main.Grid"+path); got != want {
			t.Errorf("%q: %v", path, got)
		}
	}
	if !u.has("gone", "Gone") || u.has("Nope", "Nope") || u.has("", "") {
		t.Error("a tag as a whole")
	}
}
