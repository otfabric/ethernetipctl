// SPDX-License-Identifier: MIT

package cmd

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"
)

const beforeJSON = "../testdata/snapshot.json" // of the simulated adapter with --logix

// set gives a tag of the fixture integer values.
func (f *fixture) set(t testing.TB, tag string, typ cip.DataType, v ...int64) {
	t.Helper()
	x, err := logix.Ints(typ, v...)
	must(t, err)
	must(t, f.tags.Set(tag, x))
}

func TestSnapshotTakeAndCompare(t *testing.T) {
	f := startFixture(t)
	big, err := logix.Uints(cip.TypeULINT, math.MaxUint64)
	must(t, err)
	must(t, f.tags.Set("Big", big))
	nan := logix.Value{Type: cip.TypeREAL, Count: 1, Data: binary.LittleEndian.AppendUint32(nil, 0x7FC00001)}
	must(t, f.tags.Set("Speed", nan))
	dir := t.TempDir()
	before, after := filepath.Join(dir, "before.json"), filepath.Join(dir, "after.json")
	tags := []string{"Count", "Big", "Speed", "Values", "Motors", "Name", "Program:Main.Local"}
	take := append([]string{"snapshot", "take", "ADDR"}, tags...)

	m := f.run(t, append(take, "--output", before, "--format", "json", "--route", "1/0", "--connected")...).want(t, 0).json(t)
	if m["kind"] != "snapshot" || m["output"] != before || m["count"] != 7.0 || m["failed"] != 0.0 || m["route"] != "1/0" || m["connected"] != true || m["changes"] != "none" {
		t.Errorf("%v", m)
	}
	if x := object(t, m, "tags", "Motors"); x["type"] != "Motor" || x["state"] != "read" || x["access"] != "read-write" || len(x["dims"].([]any)) != 1 {
		t.Errorf("Motors: %v", x)
	}
	if st, err := os.Stat(before); err != nil || float64(st.Size()) != m["bytes"] {
		t.Errorf("%v %v, reported %v", st, err, m["bytes"])
	}
	f.run(t, "snapshot", "inspect", before).want(t, 0).has(t, "a snapshot, version 1, 7 of 7 tags read in full", "Motor[2]", "test adapter")

	// The same values, NaN and the largest ULINT with them, are equal.
	f.run(t, append(take, "--output", after)...).want(t, 0).has(t, "7 of 7 tags read in full", "wrote "+after)
	f.run(t, "snapshot", "compare", before, after).want(t, 0).has(t, "Outcome  equal: types compatible, values equal", "device identity same")
	f.run(t, "snapshot", "compare", before, "--controller", "ADDR").want(t, 0)

	// One value and one bit pattern of a NaN differ.
	f.set(t, "Values", cip.TypeINT, 0, 0, 0, -5, 0, 0, 0, 0, 0, 0)
	nan.Data = binary.LittleEndian.AppendUint32(nil, 0x7FC00002)
	must(t, f.tags.Set("Speed", nan))
	r := f.run(t, "snapshot", "compare", before, "--controller", "ADDR", "--format", "json").want(t, 1)
	m = r.json(t)
	if m["outcome"] != "different" || m["schema"] != "compatible" || m["values"] != "changed" || m["identity"] != "same" || m["project"] != "unknown" {
		t.Errorf("%v", m)
	}
	if s := m["summary"].(map[string]any); s["changed"] != 2.0 || s["equal"] != 5.0 || s["missing"] != 0.0 || len(s) != 7 {
		t.Errorf("summary %v", s)
	}
	d := object(t, m, "tags", "Values")["differences"].([]any)
	if x := d[0].(map[string]any); len(d) != 1 || x["code"] != "value" || x["name"] != "Values[3]" || x["before"] != "0" || x["after"] != "-5" {
		t.Errorf("Values: %v", d)
	}
	// The exit code for the types alone; the report is the same.
	f.run(t, "snapshot", "compare", before, "--controller", "ADDR", "--schema-only").want(t, 0).has(t, "values changed", "Values[3]: 0 -> -5")
	f.run(t, "snapshot", "compare", before, "--controller", "ADDR", "--format", "table").want(t, 1).has(t, "DIFFERENCE", "Values[3]")
	if n := f.metrics.sets.Load(); n != 0 {
		t.Errorf("%d writes", n)
	}
}

// Nothing of the snapshot commands writes to a tag.
func TestSnapshotAndWatchOnlyRead(t *testing.T) {
	f := startFixture(t)
	f.tags.OnWrite(func(tag string) { t.Errorf("%s was written", tag) })
	out := filepath.Join(t.TempDir(), "a.json")
	f.run(t, "snapshot", "take", "ADDR", "Count", "Motors", "--output", out).want(t, 0)
	f.run(t, "snapshot", "compare", out, "--controller", "ADDR").want(t, 0)
	f.run(t, "tag", "watch", "ADDR", "Count", "--interval", "100ms", "--count", "2").want(t, 0)
}

func TestSnapshotUnreadableTag(t *testing.T) {
	f := startFixture(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "a.json")
	m := f.run(t, "snapshot", "take", "ADDR", "Count", "Nope", "--output", out, "--format", "json").want(t, 7).json(t)
	if x := object(t, m, "tags", "Nope"); m["failed"] != 1.0 || x["state"] != "not-listed" || x["type"] != "" {
		t.Errorf("%v", m)
	}
	f.run(t, "snapshot", "inspect", out).want(t, 0).has(t, "1 of 2 tags read in full", "not-listed")
	// What was not read is not equal, though both sides are alike.
	f.run(t, "snapshot", "compare", out, out).want(t, 1).has(t, "Outcome  indeterminate")

	// It is a tag of one of the two: missing or added.
	must(t, f.tags.AddTag("Nope", cip.TypeDINT))
	f.run(t, "snapshot", "compare", out, "--controller", "ADDR").want(t, 1).has(t, "Nope                     added")
}

// --output - writes the file itself, whatever --format says, and nothing else.
func TestSnapshotToStdout(t *testing.T) {
	f := startFixture(t)
	r := f.run(t, "snapshot", "take", "ADDR", "Count", "--output", "-", "--format", "table").want(t, 0)
	p := filepath.Join(t.TempDir(), "a.json")
	must(t, os.WriteFile(p, []byte(r.stdout), 0o600))
	f.run(t, "snapshot", "inspect", p).want(t, 0)
	f.run(t, "snapshot", "take", "ADDR", "Count", "Nope", "--output", "-").want(t, 7)
	f.run(t, "snapshot", "take", "ADDR", "Bad Name", "--output", "-").want(t, 3)
	run(t, "snapshot", "take", f.addr, "Count", "--output", "-", "--timeout", "-1s").want(t, 3)
	run(t, "snapshot", "take", closedPort(t), "Count", "--output", "-").want(t, 4)
	if r := run(t, "snapshot", "take", "h", "Count", "--output", "-", "--format", "xml"); r.code == 0 || r.stdout != "" {
		t.Errorf("--format xml: exit %d, %q", r.code, r.stdout)
	}
}

// closedPort is an address that nothing listens on.
func closedPort(t testing.TB) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func TestSnapshotOutputFile(t *testing.T) {
	f := startFixture(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "a.json")
	must(t, os.WriteFile(out, []byte("mine"), 0o600))
	take := func(args ...string) result {
		return f.run(t, append([]string{"snapshot", "take", "ADDR", "Count", "--format", "json"}, args...)...)
	}
	keeps := func(what string) {
		t.Helper()
		if b, err := os.ReadFile(out); err != nil || string(b) != "mine" {
			t.Errorf("%s: %q %v", what, b, err)
		}
		if es, _ := os.ReadDir(dir); len(es) != 1 {
			t.Errorf("%s: left files %v", what, es)
		}
	}
	// An existing file is refused before the controller is asked for anything.
	n := f.metrics.connects.Load()
	if kind, code := take("--output", out).want(t, 3).errorCode(t); kind != "invalid_input" || code != "output_file_create_failed" {
		t.Errorf("%s %s", kind, code)
	}
	if f.metrics.connects.Load() != n {
		t.Error("connected before it refused the output")
	}
	keeps("without --force")
	// One that fails keeps the file, with --force too.
	run(t, "snapshot", "take", closedPort(t), "Count", "--output", out, "--force").want(t, 4)
	keeps("no controller")
	take("--output", out, "--force").want(t, 0)
	f.run(t, "snapshot", "inspect", out).want(t, 0)

	// The project is not replaced.
	if _, code := take("--output", adapterL5X, "--project", adapterL5X, "--force").want(t, 3).errorCode(t); code != "invalid_flag_combination" {
		t.Error(code)
	}
	take("--output", "").want(t, 3)
	take().want(t, 2)
	// An output that cannot be is refused before the controller is asked, too.
	n = f.metrics.connects.Load()
	take("--output", filepath.Join(dir, "no", "dir.json")).want(t, 10)
	take("--output", filepath.Join(out, "x.json")).want(t, 10)
	take("--output", dir, "--force").want(t, 10)
	if f.metrics.connects.Load() != n {
		t.Error("connected before it refused the output")
	}
}

func TestSnapshotProject(t *testing.T) {
	f := startFixture(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")
	m := f.run(t, "snapshot", "take", "ADDR", "Count", "--output", a, "--project", adapterL5X, "--format", "json").want(t, 0).json(t)
	p := m["project"].(map[string]any)
	if x := object(t, m, "tags", "Count")["project"].(map[string]any); !strings.HasPrefix(p["fingerprint"].(string), "l5x1:") || x["outcome"] == "" {
		t.Errorf("%v %v", p, x)
	}
	f.run(t, "snapshot", "inspect", a).want(t, 0).has(t, "Project  l5x1:", ", project: ")
	f.run(t, "snapshot", "take", "ADDR", "Count", "--output", b, "--project", lineL5X).want(t, 0)
	// Another project beside the same values changes no outcome.
	f.run(t, "snapshot", "compare", a, b).want(t, 0).has(t, "Outcome  equal", "project fingerprint different")
	f.run(t, "snapshot", "take", "ADDR", "Count", "--output", b, "--project", adapterEDS, "--force").want(t, 3)
	f.run(t, "snapshot", "take", "ADDR", "Count", "--output", b, "--project", "nope.L5X", "--force").want(t, 3)
}

func TestSnapshotCompareUsage(t *testing.T) {
	f := startFixture(t)
	n := f.metrics.connects.Load()
	f.run(t, "snapshot", "compare", beforeJSON).want(t, 2).errHas(t, "nothing to compare with")
	f.run(t, "snapshot", "compare", beforeJSON, beforeJSON, "--controller", "ADDR").want(t, 3)
	f.run(t, "snapshot", "compare", beforeJSON, beforeJSON, "--route", "1/0").want(t, 3).errHas(t, "need --controller")
	f.run(t, "snapshot", "compare", beforeJSON, beforeJSON, "--connected").want(t, 3)
	f.run(t, "snapshot", "compare").want(t, 2)
	f.run(t, "snapshot", "inspect").want(t, 2)
	f.run(t, "snapshot", "compare", beforeJSON, "nope.json").want(t, 3)
	f.run(t, "snapshot", "compare", "nope.json", "--controller", "ADDR").want(t, 3)
	if f.metrics.connects.Load() != n {
		t.Error("an invocation that is not valid connected")
	}
	run(t, "snapshot", "compare", beforeJSON, "--controller", closedPort(t)).want(t, 4)
	run(t, "snapshot").want(t, 0).has(t, "take", "compare", "inspect")
	run(t, "snapshot", "restore").want(t, 2)
}

// A file that is not a snapshot in its one form is refused with a code of its own.
func TestSnapshotInvalidFile(t *testing.T) {
	good, err := os.ReadFile(beforeJSON)
	must(t, err)
	for name, tc := range map[string]struct{ from, to, code string }{
		"no JSON":        {"{", "", "invalid_snapshot"},
		"another field":  {`"changes"`, `"change"`, "invalid_snapshot"},
		"another format": {`"version": 1`, `"version": 2`, "unsupported_snapshot"},
	} {
		p := filepath.Join(t.TempDir(), "x.json")
		if !strings.Contains(string(good), tc.from) {
			t.Fatalf("%s: %q is not in the file", name, tc.from)
		}
		must(t, os.WriteFile(p, []byte(strings.Replace(string(good), tc.from, tc.to, 1)), 0o600))
		kind, code := run(t, "snapshot", "inspect", p, "--format", "json").want(t, 3).errorCode(t)
		if kind != "invalid_input" || code != tc.code {
			t.Errorf("%s: %s %s, want %s", name, kind, code, tc.code)
		}
	}
	if _, code := run(t, "snapshot", "inspect", t.TempDir(), "--format", "json").want(t, 3).errorCode(t); code != "input_file_open_failed" {
		t.Errorf("a directory: %s", code)
	}
}

func TestTagWatch(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	r := f.run(t, "tag", "watch", "ADDR", "Count", " Name ", "--interval", "100ms", "--count", "3", "--format", "json", "--route", "1/0").want(t, 0)
	ls := r.lines(t)
	if len(ls) != 3 {
		t.Fatalf("%d records", len(ls))
	}
	leftOut := 0.0 // a slow machine takes longer than the interval
	for _, l := range ls {
		leftOut += l["missed"].(float64)
	}
	r.errHas(t, fmt.Sprintf("3 round(s), %v left out, 0 read(s) without a value", leftOut))
	for i, l := range ls {
		if l["round"] != float64(i+1) || l["failed"] != 0.0 || l["controller_changed"] != false || outcomes(t, l) != "read read" || l["started_at"] == "" {
			t.Errorf("record %d: %v", i, l)
		}
	}
	// A tag without a value has its reason in every round and ends nothing.
	r = f.run(t, "tag", "watch", "ADDR", "Nope", "Count", "--interval", "100ms", "--count", "2").want(t, 7)
	r.has(t, "round 2", "refused", "DINT     42")
	f.run(t, "tag", "watch", "ADDR", "Count", "--interval", "100ms", "--count", "1", "--format", "table").want(t, 0).has(t, "STARTED_AT", "42")
	// --duration keeps rounds from beginning: 4 of them begin in 400 ms, or fewer on a slow
	// machine, and the watch does not go on.
	began := time.Now()
	r = f.run(t, "tag", "watch", "ADDR", "Count", "--interval", "100ms", "--duration", "400ms", "--format", "json").want(t, 0)
	if ls, took := r.lines(t), time.Since(began); len(ls) == 0 || len(ls) > 4 || took > 10*time.Second {
		t.Errorf("%d rounds in %v", len(ls), took)
	}
	if n := len(f.run(t, "tag", "watch", "ADDR", "Count", "--interval", "1h", "--duration", "150ms", "--format", "json").want(t, 0).lines(t)); n != 1 {
		t.Errorf("%d rounds", n)
	}

	many := []string{"tag", "watch", "ADDR"}
	for i := range 101 {
		many = append(many, "T"+strings.Repeat("x", i%30)+string(rune('a'+i%26))+strings.Repeat("y", i/30))
	}
	n := f.metrics.connects.Load()
	f.run(t, many...).want(t, 3).errHas(t, "at most 100")
	for _, args := range [][]string{{"Count", "--interval", "99ms"}, {"Count", "--duration", "-1s"}, {"Bad Name"}, {"Count", "--route", "x"}, {"Flags.5"}} {
		f.run(t, append([]string{"tag", "watch", "ADDR"}, args...)...).want(t, 3)
	}
	f.run(t, "tag", "watch", "ADDR").want(t, 2)
	f.run(t, "tag", "watch", "ADDR", "Count", "--interval", "soon").want(t, 2)
	if f.metrics.connects.Load() != n {
		t.Error("an invocation that is not valid connected")
	}
}

// runBackground runs a stream until its context ends, and gives its output as it grows.
func runBackground(ctx context.Context, args ...string) (stdout *syncBuffer, done chan result) {
	var stderr syncBuffer
	stdout, done = &syncBuffer{}, make(chan result, 1)
	go func() {
		code := Run(ctx, args, stdout, &stderr)
		done <- result{stdout.String(), stderr.String(), code}
	}()
	return stdout, done
}

// --changes writes what changed only; a change of the controller's tags is noted, and an
// interrupt ends the stream as a success.
func TestTagWatchChanges(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, done := runBackground(ctx, "tag", "watch", f.addr, "Count", "Speed", "--interval", "100ms", "--changes", "--format", "json", "--timeout", "5s")
	records := func(n int) func() bool {
		return func() bool { return strings.Count(out.String(), "\n") >= n }
	}
	eventually(t, "the first round", records(1))
	f.set(t, "Count", cip.TypeDINT, 43)
	eventually(t, "the change", records(2))
	must(t, f.tags.AddTag("Another", cip.TypeDINT))
	eventually(t, "the change of the controller", records(3))
	cancel()
	r := <-done
	ls := r.want(t, 0).lines(t)
	if len(ls) != 3 || outcomes(t, ls[0]) != "read read" {
		t.Fatalf("%v", ls)
	}
	if x := ls[1]["tags"].([]any); len(x) != 1 || x[0].(map[string]any)["tag"] != "Count" || x[0].(map[string]any)["values"].([]any)[0] != 43.0 {
		t.Errorf("the change: %v", ls[1])
	}
	if ls[2]["controller_changed"] != true || len(ls[2]["tags"].([]any)) != 0 {
		t.Errorf("the change of the controller: %v", ls[2])
	}
}

// A connection that is lost ends the watch with a last record and that error. It is not
// opened again.
func TestTagWatchLostConnection(t *testing.T) {
	f := startFixture(t)
	n := f.metrics.connects.Load()
	out, done := runBackground(context.Background(), "tag", "watch", f.addr, "Count", "--interval", "100ms", "--format", "json", "--timeout", patience.String())
	eventually(t, "the first round", func() bool { return strings.Contains(out.String(), "\n") })
	must(t, f.srv.Close())
	select {
	case r := <-done:
		if r.code != 4 {
			t.Errorf("exit %d\n%s\n%s", r.code, r.stdout, r.stderr)
		}
		ls := r.lines(t)
		last := ls[len(ls)-1]
		if e, _ := last["error"].(map[string]any); e["code"] != "connection_lost" {
			t.Errorf("last line: %v", last)
		}
		if e, _ := ls[len(ls)-2]["exchange_error"].(map[string]any); e["code"] != "connection_lost" {
			t.Errorf("last record: %v", ls[len(ls)-2])
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the watch goes on without a connection")
	}
	if got := f.metrics.connects.Load() - n; got != 1 {
		t.Errorf("%d connections", got)
	}
}

// faulty is a simulated controller of testdata/line.L5X with the faults given.
func faulty(t *testing.T, faults string) string {
	t.Helper()
	return startAdapter(t, "--project", lineL5X, "--allow-client", "127.0.0.1", "--scenario", scenarioFile(t, "faults: ["+faults+"]")).addr
}

// A controller that stops to answer is an error with --duration too, and never the end of
// the time: a script would take it for a watch in which all was well.
func TestTagWatchNoAnswer(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		skip    string
		records int
	}{"never": {"0", 1}, "after three": {"3", 4}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // the time is over, and then the timeout of the round that began in it
			addr := faulty(t, "{kind: lost-answer, tag: LineSpeed, reads: true, skip: "+tc.skip+"}")
			ls := run(t, "tag", "watch", addr, "LineSpeed", "--interval", "100ms", "--duration", "2s", "--format", "json", "--timeout", patience.String()).want(t, 5).lines(t)
			if len(ls) < 2 || len(ls) > tc.records+1 {
				t.Fatalf("%d lines: %v", len(ls), ls)
			}
			if e, _ := ls[len(ls)-1]["error"].(map[string]any); e["kind"] != "timeout" {
				t.Errorf("last line: %v", ls[len(ls)-1])
			}
			if e, _ := ls[len(ls)-2]["exchange_error"].(map[string]any); e["kind"] != "timeout" {
				t.Errorf("last record: %v", ls[len(ls)-2])
			}
		})
	}
}

// A round that takes longer than the interval leaves out others, which are counted, and
// --duration does not cut it short.
func TestTagWatchSlowController(t *testing.T) {
	t.Parallel()
	addr := faulty(t, "{kind: late-answer, tag: LineSpeed, reads: true, delay: 350ms}")
	r := run(t, "tag", "watch", addr, "LineSpeed", "--interval", "100ms", "--count", "2", "--format", "json").want(t, 0)
	ls := r.lines(t)
	if len(ls) != 2 || ls[0]["missed"] != 0.0 || ls[1]["missed"].(float64) < 3 {
		t.Errorf("%v", ls)
	}
	if strings.Contains(r.stderr, " 0 left out") || !strings.Contains(r.stderr, "2 round(s), ") {
		t.Errorf("%s", r.stderr)
	}
	ls = run(t, "tag", "watch", addr, "LineSpeed", "--interval", "100ms", "--duration", "200ms", "--format", "json").want(t, 0).lines(t)
	if len(ls) != 1 || outcomes(t, ls[0]) != "read" {
		t.Errorf("a round longer than --duration: %v", ls)
	}
}

// --changes writes another reason for no value as a change, and the same one once.
func TestTagWatchChangedReason(t *testing.T) {
	t.Parallel()
	addr := faulty(t, "{kind: refuse, tag: LineSpeed, reads: true, status: 0x02, times: 3}, {kind: refuse, tag: LineSpeed, reads: true, status: 0x10, times: 3}")
	ls := run(t, "tag", "watch", addr, "LineSpeed", "--interval", "100ms", "--count", "6", "--changes", "--format", "json").want(t, 7).lines(t)
	if len(ls) != 2 || ls[0]["round"] != 1.0 || ls[1]["round"] != 4.0 {
		t.Errorf("%v", ls)
	}
}

// stuck is an output that takes a number of writes and then none until it is released.
type stuck struct {
	syncBuffer
	takes   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (s *stuck) Write(p []byte) (int, error) {
	if s.takes.Add(-1) == -1 {
		close(s.entered)
	}
	if s.takes.Load() < 0 {
		<-s.release
	}
	return s.syncBuffer.Write(p)
}

// An output that nobody reads does not keep a watch from its end: neither a signal nor
// --duration waits for it, and that a record is missing is told.
func TestTagWatchStuckOutput(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	for name, args := range map[string][]string{"signal": nil, "duration": {"--duration", "3s"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // the second record comes within the duration on a slow machine too
			out := &stuck{entered: make(chan struct{}), release: make(chan struct{})}
			out.takes.Store(1)
			defer close(out.release)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var stderr syncBuffer
			done := make(chan int, 1)
			go func() {
				done <- Run(ctx, append([]string{"tag", "watch", f.addr, "Count", "--interval", "100ms", "--format", "json"}, args...), out, &stderr)
			}()
			select {
			case <-out.entered:
			case <-time.After(20 * time.Second):
				t.Fatal("no second record")
			}
			if args == nil {
				cancel()
			}
			select {
			case code := <-done:
				if code != 10 || !strings.Contains(stderr.String(), "did not take a record") {
					t.Errorf("exit %d: %s", code, stderr.String())
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the watch waits for its output")
			}
		})
	}
}

// Tags that are named twice, in any spelling, and names that no tag has are refused before
// there is a connection.
func TestSnapshotTakeNames(t *testing.T) {
	for _, tags := range [][]string{{"Big", "BIG"}, {"A[1]", " a[01]"}, {strings.Repeat("A.", 600) + "B"}} {
		r := run(t, append(append([]string{"snapshot", "take", closedPort(t)}, tags...), "--output", filepath.Join(t.TempDir(), "x.json"), "--format", "json")...)
		if kind, code := r.want(t, 3).errorCode(t); kind != "invalid_input" || code != "invalid_input" || strings.Contains(r.stdout, "logixsnapshot") {
			t.Errorf("%.40q: %s", tags, r.stdout)
		}
	}
}

// What a difference has in place of a value is told: a STRING can have the text of a reason.
func TestSnapshotReasonOrValue(t *testing.T) {
	f := startFixture(t)
	s, err := logix.Strings("no-member")
	must(t, err)
	must(t, f.tags.Set("Name", s))
	p := filepath.Join(t.TempDir(), "a.json")
	f.run(t, "snapshot", "take", "ADDR", "Name", "--output", p).want(t, 0)
	b, err := os.ReadFile(p)
	must(t, err)
	q := filepath.Join(t.TempDir(), "b.json")
	must(t, os.WriteFile(q, []byte(strings.Replace(string(b), `"value": "no-member"`, `"value": {"$unreadable": "size"}`, 1)), 0o600))
	d := object(t, run(t, "snapshot", "compare", p, q, "--format", "json").want(t, 1).json(t), "tags", "Name")["differences"].([]any)
	x := d[0].(map[string]any)
	if u, _ := x["unreadable"].([]any); len(d) != 1 || x["before"] != "no-member" || x["after"] != "size" || len(u) != 1 || u[0] != "after" {
		t.Errorf("%v", d)
	}
	run(t, "snapshot", "compare", q, p).want(t, 1).has(t, "unreadable  Name: not read (size) -> no-member")
	// The access is told in the words of the other fields.
	must(t, os.WriteFile(q, []byte(strings.Replace(string(b), `"access": "read-write"`, `"access": "read-only"`, 1)), 0o600))
	x = object(t, run(t, "snapshot", "compare", p, q, "--format", "json").want(t, 1).json(t), "tags", "Name")["differences"].([]any)[0].(map[string]any)
	if _, has := x["unreadable"]; has || x["code"] != "access" || x["before"] != "read-write" || x["after"] != "read-only" {
		t.Errorf("%v", x)
	}
}
