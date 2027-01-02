// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/otfabric/go-ethernetip/logixproject"
	"github.com/otfabric/go-ethernetip/logixsnapshot"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
)

// memoryOf returns how many octets f allocates in all, and how many of them what it returns holds.
func memoryOf(t *testing.T, f func() (any, error)) (made, held int64) {
	t.Helper()
	var before, done, after runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&before)
	v, err := f()
	runtime.ReadMemStats(&done)
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(v)
	return int64(done.TotalAlloc - before.TotalAlloc), int64(after.HeapAlloc) - int64(before.HeapAlloc)
}

// numbers writes a snapshot of an array of n values.
func numbers(t *testing.T, n int, value func(i int) string) string {
	t.Helper()
	const when = "2026-01-02T03:04:05.000000Z"
	values := make([]string, n)
	for i := range values {
		values[i] = value(i)
	}
	p := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(p, fmt.Appendf(nil, `{"format": "otfabric-logix-snapshot", "version": 1, "started": %[1]q, "finished": %[1]q, "changes": "none", "types": [],
 "tags": [{"name": "Many", "type": "DINT", "dims": [%[2]d], "access": "read-write", "from": %[1]q, "to": %[1]q, "value": [%[3]s]}]}`, when, n, strings.Join(values, ",")), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// The result of a comparison holds what the library compared, and no row of its own for a
// difference: a row is made when it is written. At the limits the rows would be 50 MB. What is made
// counts beside what is held: a result with rows of its own could let go of the snapshots.
func TestSnapshotCompareKeepsNoRows(t *testing.T) {
	const n = 100_000
	number := func(i int) string { return fmt.Sprint(i) }
	refused := func(int) string { return `{"$unreadable": "refused", "status": "0x0F"}` }
	for name, files := range map[string][]string{
		"changed":    {numbers(t, n, number), numbers(t, n, func(i int) string { return fmt.Sprint(-1 - i) })},
		"unreadable": {numbers(t, n, number), numbers(t, n, refused)},
	} {
		made, held := memoryOf(t, func() (any, error) {
			var s [2]*logixsnapshot.Snapshot
			for i, f := range files {
				var err error
				if s[i], _, err = ReadSnapshot(t.Context(), f); err != nil {
					return nil, err
				}
			}
			r, err := logixsnapshot.Compare(s[0], s[1])
			return []any{s, r}, err
		})
		resultMade, resultHeld := memoryOf(t, func() (any, error) {
			r, err := Env{}.SnapshotCompare(t.Context(), files, config.SnapshotCompareConfig{})
			if err == nil && r.Tags.At(0).Differences.Len != n {
				t.Errorf("%d differences", r.Tags.At(0).Differences.Len)
			}
			return r, err
		})
		// A row, {code, name, before, after, unreadable}, has 88 octets beside its texts. To look up
		// a value that was not read takes 49, at once free again.
		if more := resultMade - made; more > 72*n {
			t.Errorf("%s: the result makes %d octets more than the library, %d for each difference", name, more, more/n)
		}
		if more := resultHeld - held; more > 16*n {
			t.Errorf("%s: the result holds %d octets more than the library, %d for each difference", name, more, more/n)
		}
	}
}

// The result of an inspection has the values that were not read, and holds none that was.
func TestSnapshotInspectKeepsNoValues(t *testing.T) {
	const n = 100_000
	inspect := func(file string, unread int) (made, held int64) {
		return memoryOf(t, func() (any, error) {
			r, err := SnapshotInspect(t.Context(), file)
			if err == nil && r.Tags.At(0).Unreadable.Len != unread {
				t.Errorf("%d not read", r.Tags.At(0).Unreadable.Len)
			}
			return r, err
		})
	}
	if _, held := inspect(numbers(t, n, func(i int) string { return fmt.Sprint(i) }), 0); held > 4*n {
		t.Errorf("%d octets for %d values that were read", held, n)
	}
	file := numbers(t, n, func(int) string { return `{"$unreadable": "refused", "status": "0x0F"}` })
	made, held := memoryOf(t, func() (any, error) {
		s, _, err := ReadSnapshot(t.Context(), file)
		if err != nil {
			return nil, err
		}
		r, err := logixsnapshot.Compare(s, s)
		for i := range s.Tags {
			s.Tags[i].Value = logixsnapshot.Value{}
		}
		return []any{s, r}, err
	})
	resultMade, resultHeld := inspect(file, n)
	if resultMade-made > 16*n || resultHeld-held > 16*n {
		t.Errorf("for %d values that were not read: %d octets made and %d held more than by the library", n, resultMade-made, resultHeld-held)
	}
}

// What the library left out of the differences of a type is counted in the type and in all.
func TestSnapshotOmittedOfTypesByTheLibrary(t *testing.T) {
	defer func(n int) { maxListed = n }(maxListed)
	maxListed = 1 << 30
	// The names of the tags that come first fill the report; the type of the last one differs.
	with := func(file, member string) string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		const when = "2026-01-02T03:04:05.000000Z"
		s := strings.Replace(string(b), `"types": []`, fmt.Sprintf(`"types": [{"name": "Motor", "members": [{"name": "A", "type": %[1]q}, {"name": "B", "type": %[1]q}]}]`, member), 1)
		s = strings.TrimSuffix(s, "]}") + fmt.Sprintf(`, {"name": "Z", "type": "Motor", "access": "read-write", "from": %[1]q, "to": %[1]q, "value": {"A": 1, "B": 2}}]}`, when)
		p := filepath.Join(t.TempDir(), "with.json")
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	r, err := Env{}.SnapshotCompare(t.Context(), []string{with(longNames(t, 15000, "1"), "DINT"), with(longNames(t, 15000, "2"), "INT")}, config.SnapshotCompareConfig{})
	if err != nil {
		t.Fatal(err)
	}
	all := 0
	for _, x := range r.Tags.All() {
		all += x.Omitted
	}
	if r.Types.Len != 1 || r.Types.At(0).Omitted != 2 || r.Types.At(0).Differences.Len != 0 || all == 0 || r.Omitted != all+2 {
		t.Errorf("%d types, %d omitted in all, %d in the tags", r.Types.Len, r.Omitted, all)
	}
}

// On a file system without hard links the content is written twice: size and checksum are those of
// the file.
func TestChecksumOfAFileWrittenTwice(t *testing.T) {
	link = func(string, string) error { return errors.ErrUnsupported }
	t.Cleanup(func() { link = os.Link })
	path, calls := filepath.Join(t.TempDir(), "out"), 0
	r, err := WriteOutput(path, "go", func(w io.Writer) error {
		calls++
		_, err := io.WriteString(w, "content\n")
		return err
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if calls != 2 || string(b) != "content\n" || r.Bytes != len(b) || r.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("%d calls, %+v, %q", calls, r, b)
	}
}

// Every tag of a project is listed once, with its program, whichever programs have none.
func TestProjectInspectOfSeveralPrograms(t *testing.T) {
	rnd := rand.New(rand.NewPCG(3, 4))
	tags := func(b *strings.Builder, n int, prefix string) {
		for i := range n {
			_, _ = fmt.Fprintf(b, `<Tag Name="%s%d" TagType="Base" DataType="DINT" Constant="false" ExternalAccess="Read/Write"/>`, prefix, i)
		}
	}
	for round := range 40 {
		var b strings.Builder
		var want []string
		add := func(program, prefix string, n int) {
			for i := range n {
				want = append(want, fmt.Sprintf("%s%s%d %s", program, prefix, i, strings.TrimSuffix(strings.TrimPrefix(program, "Program:"), ".")))
			}
			tags(&b, n, prefix)
		}
		b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" SoftwareRevision="33.00" TargetName="L" TargetType="Controller" ContainsContext="false">
<Controller Use="Target" Name="L" ProcessorType="1756-L83E" MajorRev="33" MinorRev="11"><DataTypes/><Modules/><AddOnInstructionDefinitions/><Tags>`)
		add("", "C", rnd.IntN(3))
		b.WriteString(`</Tags><Programs>`)
		for p := range rnd.IntN(6) {
			_, _ = fmt.Fprintf(&b, `<Program Name="P%d"><Tags>`, p)
			add(fmt.Sprintf("Program:P%d.", p), fmt.Sprintf("T%d_", p), rnd.IntN(4))
			b.WriteString(`</Tags></Program>`)
		}
		b.WriteString(`</Programs></Controller></RSLogix5000Content>`)
		file := filepath.Join(t.TempDir(), "p.L5X")
		if err := os.WriteFile(file, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := ProjectInspect(t.Context(), file)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, x := range r.Tags.All() {
			got = append(got, x.Name+" "+x.Program)
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("round %d: %q, want %q", round, got, want)
		}
	}
}

// third is a context that is interrupted when it is asked for the third time.
type third struct {
	context.Context
	asked int
}

func (c *third) Err() error {
	if c.asked++; c.asked < 3 {
		return nil
	}
	return context.Canceled
}

// An interrupt ends the reading of a large file in the middle: it is asked for at each part.
func TestReadingAFileIsInterrupted(t *testing.T) {
	large := func(name, head, tail string) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(head+strings.Repeat(" \n", 1<<20)+tail), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	l5xFile, err := os.ReadFile("../../testdata/line.L5X")
	if err != nil {
		t.Fatal(err)
	}
	edsFile, err := os.ReadFile("../../testdata/otfabric_adapter.eds")
	if err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]func(ctx context.Context) error{
		"project": func(ctx context.Context) error {
			_, err := ReadProject(ctx, large("p.L5X", string(l5xFile), ""))
			return err
		},
		"eds": func(ctx context.Context) error {
			_, err := ReadEDS(ctx, large("p.eds", string(edsFile), ""))
			return err
		},
		"snapshot": func(ctx context.Context) error {
			_, _, err := ReadSnapshot(ctx, numbers(t, 200_000, func(i int) string { return fmt.Sprint(i) }))
			return err
		},
	} {
		ctx := &third{Context: t.Context()}
		if e, ok := errors.AsType[*errs.Error](read(ctx)); !ok || e.Kind != errs.KindInterrupted {
			t.Errorf("%s: %v after %d parts", name, e, ctx.asked)
		}
		if err := read(t.Context()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A project for which the generator would write too much is at its limit, and no defect of the tool.
func TestSourceAboveTheLimit(t *testing.T) {
	err := selectionErr("plant.L5X", logixproject.ErrTooLarge)
	if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != errs.KindInvalidInput || e.Code != errs.CodeL5XLimit ||
		e.Message != "plant.L5X: more than 64 MiB of generated source: name the tags that you need with --tag" {
		t.Errorf("%v", err)
	}
}
