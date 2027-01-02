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
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/server"
	"github.com/spf13/cobra"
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

// largeResults are command lines with a result of three parts or more.
func largeResults(t *testing.T) map[string][]string {
	before, after := manyValues(t, 6_000, 1), manyValues(t, 6_000, -1)
	less, than := manyValues(t, 3_000, 1), manyValues(t, 3_000, -1)
	project := largeProject(t, 700)
	f := startFixture(t)
	must(t, f.tags.AddTag("Large", cip.TypeDINT, 60_000))
	return map[string][]string{
		"compare text":    {"snapshot", "compare", before, after},
		"compare table":   {"snapshot", "compare", less, than, "--format", "table"},
		"compare json":    {"snapshot", "compare", less, than, "--format", "json"},
		"read json":       {"tag", "read", f.addr, "Large", "--count", "10000", "--format", "json"},
		"snapshot":        {"snapshot", "take", f.addr, "Large", "--output", "-", "--format", "json"},
		"project json":    {"project", "inspect", project, "--format", "json"},
		"generate go":     {"generate", "go", "--project", project, "--format", "json"},
		"project compare": {"project", "compare", largeProject(t, 1600), largeProject(t, 1600), "--format", "json"},
	}
}

// largeProject writes an L5X file with n tags.
func largeProject(t testing.TB, n int) string {
	t.Helper()
	var tags strings.Builder
	for i := range n {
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
	busy(t)
	last := 3
	if raceDetector {
		last = 2
	}
	for name, args := range largeResults(t) {
		whole := partsOut{on: func(int) error { return nil }}
		var stderr syncBuffer
		code := Run(t.Context(), args, &whole, &stderr)
		if whole.writes < 3 || code > 1 {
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
			if at == last {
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
		if got := Run(ctx, args, &stdout, &stderr); got != code || stdout.String() != whole.String() && times.ReplaceAllString(stdout.String(), "") != times.ReplaceAllString(whole.String(), "") {
			t.Errorf("%s: interrupted at the end: exit %d, want %d", name, got, code)
		}
		cancel()
	}
}

// An input that cannot be read to its end gives an error and no part of a result.
func TestInputEndsInTheMiddle(t *testing.T) {
	waits(t)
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

// asked is a context that is interrupted from the at-th time on that someone looks at it.
type asked struct {
	context.Context
	mu        sync.Mutex
	looks, at int
	done      chan struct{}
}

func askedAt(t *testing.T, at int) *asked {
	return &asked{Context: t.Context(), at: at, done: make(chan struct{})}
}

func (a *asked) Done() <-chan struct{} { return a.done }

func (a *asked) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch a.looks++; {
	case a.at == 0 || a.looks < a.at:
		return nil
	case a.looks == a.at:
		close(a.done)
	}
	return context.Canceled
}

func (a *asked) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.looks
}

// An interrupt is obeyed by commands that need no network too: before the work, while a file is
// read, and between the work and the output. There is no result then and no file, and exit 130.
func TestCommandsWithoutANetworkAreInterrupted(t *testing.T) {
	busy(t)
	n := 20_000
	if raceDetector {
		n = 5_000
	}
	before, after := manyValues(t, n, 1), manyValues(t, n, -1)
	project := largeProject(t, 700)
	const edsFile = "../testdata/otfabric_adapter.eds"
	out := filepath.Join(t.TempDir(), "out")
	for _, args := range [][]string{
		{"snapshot", "compare", before, after},
		{"snapshot", "inspect", before},
		{"project", "inspect", project},
		{"project", "validate", project},
		{"project", "compare", project, project},
		{"generate", "go", "--project", project},
		{"generate", "go", "--project", project, "--output", out},
		{"eds", "inspect", edsFile},
		{"eds", "validate", edsFile},
		{"eds", "codegen", edsFile},
		{"eds", "codegen", edsFile, "--output", out},
		{"eds", "generate", "--vendor-id", "1", "--product-name", "x", "--assembly", "100:8"},
		{"adapter", "--check", "--project", project, "--allow-any-client"},
	} {
		t.Run(strings.Join(args[:2], " "), func(t *testing.T) {
			whole := askedAt(t, 0)
			looks := 0 // before the first octet of the result, or before the file is there
			stdout := partsOut{}
			stdout.on = func(write int) error {
				if write == 1 {
					looks = whole.count()
				}
				return nil
			}
			var stderr syncBuffer
			if code := Run(whole, args, &stdout, &stderr); code > 1 || looks < 1 {
				t.Fatalf("exit %d, %d looks\n%s", code, looks, stderr.String())
			}
			writes := slices.Contains(args, "--output")
			if writes {
				must(t, os.Remove(out))
			}
			stopped := 0
			for _, at := range slices.Compact([]int{1, 2, 3, max(looks/2, 3), max(looks-1, 3), max(looks, 3)}) {
				if at > looks {
					break
				}
				ctx := askedAt(t, at)
				var stdout, stderr syncBuffer
				code := Run(ctx, args, &stdout, &stderr)
				_, err := os.Stat(out)
				if code == 130 && stdout.String() == "" && stderr.String() == "error: interrupted\n" && err != nil {
					stopped++
					continue
				}
				// A file that was written stays, and is told of.
				if !writes || err != nil || code != 0 || !strings.Contains(stdout.String(), out) {
					t.Errorf("look %d of %d: exit %d, %d octets, file %t, %s", at, looks, code, len(stdout.String()), err == nil, stderr.String())
				}
				if err == nil {
					must(t, os.Remove(out))
				}
			}
			if stopped < min(looks, 2) {
				t.Errorf("%d of them ended it", stopped)
			}
		})
	}
}

// An interrupt that came before is obeyed by every command, and a change was not sent then.
func TestInterruptedBefore(t *testing.T) {
	m := newClosings()
	f := startFixture(t, server.WithMetrics(m))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, args := range [][]string{
		{"discover", "--address", f.addr}, {"identify", f.addr}, {"status", f.addr}, {"read", f.addr, "1/1/1"}, {"objects", f.addr},
		{"tag", "list", f.addr}, {"tag", "read", f.addr, "Count"}, {"tag", "read-many", f.addr, "Count"}, {"session", f.addr}, {"diagnose", f.addr},
		{"snapshot", "take", f.addr, "Count", "--output", "-"}, {"snapshot", "take", f.addr, "Count", "--output", filepath.Join(t.TempDir(), "x")},
		append([]string{"forward-open", f.addr}, connArgs("152")...),
	} {
		r := runCtx(t, ctx, append(args, "--format", "json")...).want(t, 130)
		if kind, code := r.errorCode(t); kind != "interrupted" || code != "context_canceled" {
			t.Errorf("%v: %s %s", args, kind, code)
		}
	}
	for name, args := range unconfirmed(f.addr) {
		if r := runCtx(t, ctx, append(args, "--yes", "--format", "json")...); r.code != 130 && !strings.HasPrefix(name, "io") || r.code == 130 && r.outcome(t) != "not_sent" {
			t.Errorf("%s: exit %d\n%s", name, r.code, r.stdout)
		}
	}
	select {
	case <-m.gone:
		t.Error("a session was opened")
	default:
	}
}

// Text that is no result is output as well: when stdout does not take it the exit code is 10.
func TestHelpThatCannotBeWritten(t *testing.T) {
	var commands [][]string
	var walk func(c *cobra.Command, path []string)
	walk = func(c *cobra.Command, path []string) {
		commands = append(commands, append(slices.Clone(path), "--help"))
		for _, sub := range c.Commands() {
			walk(sub, append(slices.Clone(path), sub.Name()))
		}
	}
	walk(newRoot(), nil)
	commands = append(commands, []string{}, []string{"tag"}, []string{"help"}, []string{"help", "tag"}, []string{"version"}, []string{"version", "--json"}, []string{"completion", "zsh"})
	if len(commands) < 50 {
		t.Errorf("%d commands", len(commands))
	}
	for _, args := range commands {
		stdout := partsOut{on: func(int) error { return errors.New("broken pipe") }}
		var stderr syncBuffer
		if code := Run(t.Context(), args, &stdout, &stderr); code != 10 || stderr.String() != "error: broken pipe\n" {
			t.Errorf("%v: exit %d, %q", args, code, stderr.String())
		}
		run(t, args...).want(t, 0)
	}
}

// A snapshot above a limit is refused before the first octet of it is written, and before its file
// is begun: that no file can be made in this directory is never found out.
func TestSnapshotAboveALimitWritesNothing(t *testing.T) {
	busy(t)
	f := startFixture(t)
	v, err := logix.Strings(slices.Repeat([]string{strings.Repeat("\x01", 82)}, 17_000)...)
	must(t, err)
	var tags []string
	for i := range 8 { // each character has three octets in the file: more than 4 MB for each tag
		name := fmt.Sprintf("Texts%d", i)
		tags = append(tags, name)
		must(t, f.tags.AddStructTag(name, logix.StringTemplate().ID, 17_000))
		must(t, f.tags.Set(name, v))
	}
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0o500))
	for _, output := range []string{"-", filepath.Join(dir, "snapshot.json")} {
		var stdout, stderr syncBuffer
		code := Run(t.Context(), slices.Concat([]string{"snapshot", "take", f.addr}, tags, []string{"--connected", "--timeout", "1m", "--output", output}), &stdout, &stderr)
		r := result{stdout.String(), stderr.String(), code}
		if r.code != 3 || r.stdout != "" || !strings.Contains(r.stderr, "limit exceeded") {
			t.Errorf("%s: exit %d, %d octets, %s", output, r.code, len(r.stdout), r.stderr)
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) > 0 {
		t.Errorf("%v, %v", left, err)
	}
}

// returned is a context that is interrupted once the function call of the command has returned: at
// the first look after it. Only the command's own goroutine is heard.
type returned struct {
	context.Context
	call string
	mu   sync.Mutex
	seen bool
	done chan struct{}
	stop func()
}

func afterCall(t *testing.T, call string) *returned {
	r := &returned{Context: t.Context(), call: "internal/eip.Env." + call + "(", done: make(chan struct{})}
	r.stop = sync.OnceFunc(func() { close(r.done) })
	return r
}

func (r *returned) Done() <-chan struct{} {
	r.look()
	return r.done
}

func (r *returned) Deadline() (time.Time, bool) {
	r.look()
	return r.Context.Deadline()
}

func (r *returned) Err() error {
	r.look()
	select {
	case <-r.done:
		return context.Canceled
	default:
		return nil
	}
}

func (r *returned) look() {
	stack := string(debug.Stack())
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case !strings.Contains(stack, "ethernetipctl/cmd.Run("):
	case strings.Contains(stack, r.call):
		r.seen = true
	case r.seen:
		r.stop()
	}
}

// An interrupt that comes when the work is done does not hide what stays of it, or what was read
// of a device: the result is written, all of it, with the exit code that it has.
func TestInterruptedWhenItIsDone(t *testing.T) {
	waits(t)
	m := newClosings()
	f := startFixture(t, server.WithMetrics(m))
	must(t, f.tags.AddTag("Large", cip.TypeDINT, 20_000))
	out := filepath.Join(t.TempDir(), "snapshot.json")
	values := strings.TrimSuffix(strings.Repeat("7,", 20_000), ",")
	for _, c := range []struct {
		call string
		args []string
		has  []string
	}{
		{"ForwardOpen", append([]string{"forward-open", f.addr, "--keep", "--connection-serial", "77", "--originator-serial", "1234"}, connArgs("152")...), []string{`"connection_serial": 77`, `"originator_serial": 1234`}},
		{"SnapshotTakeFile", []string{"snapshot", "take", f.addr, "Count", "--output", out}, []string{out, `"sha256"`}},
		{"Session", []string{"session", f.addr}, []string{`"session"`}},
		{"TagReadMany", []string{"tag", "read-many", f.addr, "Count", "Flags"}, []string{`"Count"`, `"Flags"`}},
		{"TagWrite", []string{"tag", "write", f.addr, "Large", "--type", "DINT", "--value", values, "--yes"}, []string{`"count": 20000`}},
	} {
		ctx := afterCall(t, c.call)
		var stdout, stderr syncBuffer
		code := Run(ctx, append(c.args, "--format", "json"), &stdout, &stderr)
		r := result{stdout: stdout.String(), stderr: stderr.String(), code: code}
		if ctx.Err() == nil {
			t.Errorf("%s: there was no interrupt", c.call)
		}
		if r.code != 0 || r.stderr != "" || !json.Valid([]byte(r.stdout)) {
			t.Errorf("%s: exit %d, %d octets, stderr %q", c.call, r.code, len(r.stdout), r.stderr)
			continue
		}
		for _, s := range c.has {
			if !strings.Contains(r.stdout, s) {
				t.Errorf("%s: no %s in %.600s", c.call, s, r.stdout)
			}
		}
		if c.call == "TagWrite" && len(r.stdout) < 2*64<<10 {
			t.Errorf("%d octets are no result of several parts", len(r.stdout))
		}
	}
	if _, err := os.Stat(out); err != nil {
		t.Error(err)
	}

	// Before the file is there, an interrupt leaves none.
	must(t, os.Remove(out))
	ctx := afterCall(t, "takeSnapshot")
	var stdout, stderr syncBuffer
	code := Run(ctx, []string{"snapshot", "take", f.addr, "Count", "--output", out}, &stdout, &stderr)
	if _, err := os.Stat(out); code != 130 || stdout.String() != "" || stderr.String() != "error: interrupted\n" || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("exit %d, %v\n%s%s", code, err, stdout.String(), stderr.String())
	}
}
