// SPDX-License-Identifier: MIT

package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/otfabric/go-ethernetip/cip"
)

// manyValues writes a snapshot of n DINT, each with its index times factor.
func manyValues(t testing.TB, n, factor int) string {
	t.Helper()
	const when = "2026-01-02T03:04:05.000000Z"
	values := make([]string, n)
	for i := range values {
		values[i] = fmt.Sprint(i * factor)
	}
	p := filepath.Join(t.TempDir(), "snapshot.json")
	must(t, os.WriteFile(p, fmt.Appendf(nil, `{"format": "otfabric-logix-snapshot", "version": 1, "started": %q, "finished": %q, "changes": "none", "types": [],
 "tags": [{"name": "Many", "type": "DINT", "dims": [%d], "access": "read-write", "from": %q, "to": %q, "value": [%s]}]}`, when, when, n, when, when, strings.Join(values, ",")), 0o600))
	return p
}

// partsOut is a stdout that calls on before each write, which fails with what on returns.
type partsOut struct {
	syncBuffer
	writes int
	on     func(write int) error
}

func (w *partsOut) Write(p []byte) (int, error) {
	w.writes++
	if err := w.on(w.writes); err != nil {
		return 0, err
	}
	return w.syncBuffer.Write(p)
}

// largeResults are command lines with a result of several parts.
func largeResults(t *testing.T) map[string][]string {
	before, after := manyValues(t, 20_000, 1), manyValues(t, 20_000, -1)
	f := startFixture(t)
	must(t, f.tags.AddTag("Large", cip.TypeDINT, 60_000))
	return map[string][]string{
		"compare text":    {"snapshot", "compare", before, after},
		"compare table":   {"snapshot", "compare", before, after, "--format", "table"},
		"compare json":    {"snapshot", "compare", before, after, "--format", "json"},
		"read json":       {"tag", "read", f.addr, "Large", "--count", "20000", "--format", "json"},
		"snapshot":        {"snapshot", "take", f.addr, "Large", "--output", "-", "--format", "json"},
		"project json":    {"project", "inspect", largeProject(t), "--format", "json"},
		"generate go":     {"generate", "go", "--project", largeProject(t), "--format", "json"},
		"project compare": {"project", "compare", largeProject(t), largeProject(t), "--format", "json"},
	}
}

// largeProject writes an L5X file with many tags.
func largeProject(t testing.TB) string {
	t.Helper()
	var tags strings.Builder
	for i := range 2000 {
		_, _ = fmt.Fprintf(&tags, `<Tag Name="Tag%04d" TagType="Base" DataType="DINT" Radix="Decimal" Constant="false" ExternalAccess="Read/Write"/>`, i)
	}
	p := filepath.Join(t.TempDir(), "large.L5X")
	must(t, os.WriteFile(p, []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<RSLogix5000Content SchemaRevision="1.0" SoftwareRevision="33.00" TargetName="L" TargetType="Controller" ContainsContext="false">
<Controller Use="Target" Name="L" ProcessorType="1756-L83E" MajorRev="33" MinorRev="11"><DataTypes/><Modules/><AddOnInstructionDefinitions/><Tags>`+tags.String()+`</Tags><Programs/></Controller></RSLogix5000Content>`), 0o600))
	return p
}

// times are the parts of a result that no two runs have in common.
var times = regexp.MustCompile(`_ms": [0-9.]+|[0-9TZ:.-]{26,}`)

// An output that ends before its end is an error of the process, in every format, and what was
// written of it stays the beginning of the document: no error object follows it.
func TestOutputEndsInTheMiddle(t *testing.T) {
	for name, args := range largeResults(t) {
		whole := partsOut{on: func(int) error { return nil }}
		var stderr syncBuffer
		code := Run(t.Context(), args, &whole, &stderr)
		if whole.writes < 2 || code > 1 {
			t.Errorf("%s: %d writes, exit %d, %s", name, whole.writes, code, stderr.String())
			continue
		}
		for at := 2; at <= whole.writes; at++ {
			for _, interrupt := range []bool{true, false} {
				ctx, cancel := context.WithCancel(t.Context())
				stdout := partsOut{on: func(n int) error {
					switch {
					case n == at-1 && interrupt:
						cancel() // during this write, which is completed
					case n == at && !interrupt:
						return errors.New("broken pipe")
					}
					return nil
				}}
				var stderr syncBuffer
				r := result{code: Run(ctx, args, &stdout, &stderr), stderr: stderr.String()}
				cancel()
				want, text, writes := 130, "error: interrupted: the output is not complete\n", at-1
				if !interrupt {
					want, text, writes = 10, "broken pipe\n", at
				}
				got, all := stdout.String(), whole.String()
				begins := len(got) < len(all) && strings.HasPrefix(all, got)
				if name == "snapshot" { // each has its own times
					begins = len(got) < len(all) && !strings.Contains(got, "error")
				}
				if r.code != want || stdout.writes != writes || !begins ||
					!strings.HasSuffix(r.stderr, text) || strings.Count(r.stderr, "error:") != 1 {
					t.Errorf("%s, write %d of %d, interrupt %t: exit %d, %d writes, stderr %q", name, at, whole.writes, interrupt, r.code, stdout.writes, r.stderr)
				}
			}
			if at == 4 {
				break
			}
		}
		// An interrupt during the last write comes too late to matter.
		ctx, cancel := context.WithCancel(t.Context())
		stdout := partsOut{on: func(n int) error {
			if n == whole.writes {
				cancel()
			}
			return nil
		}}
		if got := Run(ctx, args, &stdout, &stderr); got != code || times.ReplaceAllString(stdout.String(), "") != times.ReplaceAllString(whole.String(), "") {
			t.Errorf("%s: interrupted at the end: exit %d, want %d", name, got, code)
		}
		cancel()
	}
}

// An input that cannot be read to its end gives an error and no part of a result.
func TestInputEndsInTheMiddle(t *testing.T) {
	good := manyValues(t, 20_000, 1)
	b, err := os.ReadFile(good)
	must(t, err)
	cut := writeFile(t, t.TempDir(), "cut.json", b[:len(b)/2])
	for _, f := range []string{"text", "table", "json"} {
		for _, args := range [][]string{{"snapshot", "compare", good, cut}, {"snapshot", "compare", cut, good}, {"snapshot", "inspect", cut}, {"snapshot", "compare", good, t.TempDir()}} {
			r := run(t, append(args, "--format", f)...).want(t, 3)
			if f != "json" {
				if r.stdout != "" || !strings.HasPrefix(r.stderr, "error: ") {
					t.Errorf("%v: stdout %.100q, stderr %q", args, r.stdout, r.stderr)
				}
				continue
			}
			var doc struct{ Error struct{ Code string } }
			if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil || doc.Error.Code != "invalid_snapshot" && doc.Error.Code != "input_file_open_failed" {
				t.Errorf("%v: %v, %.100s", args, err, r.stdout)
			}
		}
	}
}
