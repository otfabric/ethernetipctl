// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/logixsnapshot"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/format"
)

// randomSnapshots makes two snapshots of the same controller, which has changed a little between
// them: values, types, access, tags that are gone, and what could not be read.
type randomSnapshots struct{ *rand.Rand }

func (r randomSnapshots) chance(percent int) bool { return r.IntN(100) < percent }

func (r randomSnapshots) snapshot(t testing.TB, seed uint64) (string, string) {
	t.Helper()
	dir := t.TempDir()
	paths := [2]string{}
	for side := range paths {
		shape := randomSnapshots{rand.New(rand.NewPCG(seed, 1))} // of both
		own := randomSnapshots{rand.New(rand.NewPCG(seed, uint64(side)+2))}
		when := time.Date(2027, 1, 1, 0, 0, side, 0, time.UTC)
		s := &logixsnapshot.Snapshot{Started: when, Finished: when.Add(time.Second), ChangesTold: own.chance(50)}
		if own.chance(70) {
			s.Controller = &logixsnapshot.Controller{Vendor: 1, Serial: 7, Name: "PLC $0A"}
		}
		for i := range 3 {
			typ := logixsnapshot.Type{Name: fmt.Sprintf("Type%d", i)}
			for k := range 1 + shape.IntN(4) {
				m := logixsnapshot.Member{Name: fmt.Sprintf("M%d", k), Type: shape.typ(i)}
				if m.Type != "BOOL" && shape.chance(30) {
					m.Elements = 1 + shape.IntN(4)
				}
				if own.chance(5) {
					m.Type = "INT"
				}
				typ.Members = append(typ.Members, m)
			}
			s.Types = append(s.Types, typ)
		}
		for i := range 1 + shape.IntN(12) {
			tag := logixsnapshot.Tag{Name: fmt.Sprintf("Tag%02d", i), Type: shape.typ(3), Access: logix.AccessReadWrite, From: when, To: when}
			if tag.Type != "BOOL" && shape.chance(40) {
				tag.Dims = []int{1 + shape.IntN(3), 1 + shape.IntN(30)}
			}
			switch {
			case i > 0 && own.chance(5):
				continue
			case own.chance(5):
				tag.Access = logix.AccessReadOnly
			case own.chance(5):
				tag.Type, tag.Dims, tag.Access = "", nil, logix.AccessUnknown
				tag.Value.Unreadable = &logixsnapshot.Unreadable{Code: logixsnapshot.CodeNotListed}
				s.Tags = append(s.Tags, tag)
				continue
			}
			n := 0
			if tag.Dims != nil {
				n = tag.Dims[0] * tag.Dims[1]
			}
			tag.Value = own.value(s, tag.Type, n)
			s.Tags = append(s.Tags, tag)
		}
		used := map[string]bool{}
		for i := range s.Tags {
			use(s, used, s.Tags[i].Type)
		}
		types := s.Types
		s.Types = nil
		for _, typ := range types {
			if used[typ.Name] {
				s.Types = append(s.Types, typ)
			}
		}
		var b bytes.Buffer
		if err := s.Write(&b); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		paths[side] = filepath.Join(dir, fmt.Sprintf("%d.json", side))
		must(t, os.WriteFile(paths[side], b.Bytes(), 0o600))
	}
	return paths[0], paths[1]
}

func use(s *logixsnapshot.Snapshot, used map[string]bool, name string) {
	for _, t := range s.Types {
		if t.Name == name && !used[name] {
			used[name] = true
			for _, m := range t.Members {
				use(s, used, m.Type)
			}
		}
	}
}

// typ is a type, or one of the first n structures.
func (r randomSnapshots) typ(n int) string {
	if n > 0 && r.chance(40) {
		return fmt.Sprintf("Type%d", r.IntN(n))
	}
	return []string{"DINT", "BOOL", "REAL", "STRING"}[r.IntN(4)]
}

func (r randomSnapshots) value(s *logixsnapshot.Snapshot, typ string, n int) logixsnapshot.Value {
	if r.chance(4) {
		return logixsnapshot.Value{Unreadable: &logixsnapshot.Unreadable{Code: logixsnapshot.CodeRefused, Status: 0x0F, Extended: uint16(r.IntN(2))}}
	}
	v := logixsnapshot.Value{}
	if n > 0 {
		for range n {
			v.Parts = append(v.Parts, r.value(s, typ, 0))
		}
		return v
	}
	switch typ {
	case "DINT", "INT":
		v.Text = fmt.Sprint(r.IntN(3) - 1)
	case "BOOL":
		v.Text = fmt.Sprint(r.chance(50))
	case "REAL":
		v.Text = []string{"0", "0.1", "NaN", "-Inf"}[r.IntN(2)]
	case "STRING":
		v.Text = []string{"", "a b", "$0A<&>", "refused 0x0F"}[r.IntN(4)]
	default:
		for _, t := range s.Types {
			if t.Name == typ {
				for _, m := range t.Members {
					v.Parts = append(v.Parts, r.value(s, m.Type, m.Elements))
				}
			}
		}
	}
	return v
}

// inMemory is the output of v made as a whole: by encoding/json, and by text/tabwriter.
func inMemory(t testing.TB, f format.OutputFormat, v any) string {
	t.Helper()
	var b strings.Builder
	switch f {
	case format.FormatJSON:
		enc := json.NewEncoder(&b)
		enc.SetIndent("", "  ")
		must(t, enc.Encode(v))
	case format.FormatText:
		v.(format.TextMarshaler).WriteText(&b) //nolint:forcetypeassert // the test is for results
	default:
		table := v.(format.TableMarshaler) //nolint:forcetypeassert // the test is for results
		tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		row := func(cells ...string) { _, _ = fmt.Fprintln(tw, strings.Join(cells, "\t")) }
		row(table.TableHeaders()...)
		rule := make([]string, len(table.TableHeaders()))
		for i, h := range table.TableHeaders() {
			rule[i] = strings.Repeat("-", len(h))
		}
		row(rule...)
		table.TableRows(row)
		must(t, tw.Flush())
	}
	return b.String()
}

// A report of two snapshots is the same, octet by octet, written in parts and made in memory as
// a whole, and the same each time.
func TestRandomReports(t *testing.T) {
	t.Parallel()
	differences, omitted, seeds := 0, 0, uint64(60)
	if raceDetector {
		seeds = 12
	}
	for seed := range seeds {
		before, after := randomSnapshots{}.snapshot(t, seed)
		c, err := eip.Env{}.SnapshotCompare(t.Context(), []string{before, after}, config.SnapshotCompareConfig{})
		must(t, err)
		i, err := eip.SnapshotInspect(t.Context(), before)
		must(t, err)
		for _, x := range c.Tags.All() {
			differences += x.Differences.Len
			omitted += x.Omitted
		}
		for _, f := range []format.OutputFormat{format.FormatJSON, format.FormatText, format.FormatTable} {
			code := 1
			if c.Outcome == "equal" {
				code = 0
			}
			for range 2 {
				if got := run(t, "snapshot", "compare", before, after, "--format", string(f)).want(t, code).stdout; got != inMemory(t, f, c) {
					t.Fatalf("seed %d, compare %s:\n%s\nwant\n%s", seed, f, got, inMemory(t, f, c))
				}
				if got := run(t, "snapshot", "inspect", before, "--format", string(f)).want(t, 0).stdout; got != inMemory(t, f, i) {
					t.Fatalf("seed %d, inspect %s:\n%s\nwant\n%s", seed, f, got, inMemory(t, f, i))
				}
			}
		}
	}
	if differences < int(seeds)*1000/60 || omitted != 0 {
		t.Errorf("%d differences, %d omitted", differences, omitted)
	}
}
