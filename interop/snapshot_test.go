//go:build interop

// SPDX-License-Identifier: MIT

package interop

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/client"
	"github.com/otfabric/go-ethernetip/logix"
)

// released is the published image of v0.16.0, by the digest of its multi-arch index: the
// simulated controller that the snapshots are read from is not of this checkout, so what
// both would do wrong in the same new way shows.
const released = "ghcr.io/otfabric/ethernetipctl@sha256:9abcd7f99040b464a22a9b88908fde3766e4b00985676b7c34d3028e2b24d024"

// snapshots runs the snapshot and watch commands of the image under test, with the files of
// a directory.
type snapshots struct {
	c   *controller
	dir string
}

func newSnapshots(t *testing.T, c *controller) *snapshots {
	t.Helper()
	dir := t.TempDir()
	// The user of the container is another one than ours.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return &snapshots{c, dir}
}

// run returns stdout and the exit code of the tool, for which ADDR is the controller.
func (s *snapshots) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	a := []string{"run", "--rm", "--network", network, "--label", label, "-v", s.dir + ":/work:ro", image}
	for _, x := range args {
		if x == "ADDR" {
			x = s.c.ip
		}
		a = append(a, x)
	}
	var out, errb bytes.Buffer
	cmd := exec.Command("docker", a...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if x, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || x.ExitCode() >= 125) {
		t.Fatalf("%v: %v: %s", args, err, errb.String())
	}
	return out.String(), cmd.ProcessState.ExitCode()
}

// take saves tags in a file, through stdout: the directory is read only in the container.
func (s *snapshots) take(t *testing.T, name string, want int, tags ...string) string {
	t.Helper()
	out, code := s.run(t, append([]string{"snapshot", "take", "ADDR", "--output", "-"}, tags...)...)
	if code != want {
		t.Fatalf("snapshot take: exit %d, want %d\n%s", code, want, out)
	}
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	return out
}

type comparison struct {
	Outcome, Schema, Values, Identity string
	Tags                              []struct {
		Name, Outcome string
		Differences   []struct{ Code, Name, Before, After string }
	}
}

func (c *comparison) outcomes() string {
	var out []string
	for _, x := range c.Tags {
		o := x.Name + " " + x.Outcome
		for _, d := range x.Differences {
			o += " (" + d.Code + " " + d.Name + ": " + d.Before + " > " + d.After + ")"
		}
		out = append(out, o)
	}
	return strings.Join(out, ", ")
}

func (s *snapshots) compare(t *testing.T, want int, args ...string) comparison {
	t.Helper()
	out, code := s.run(t, append([]string{"snapshot", "compare", "--format", "json"}, args...)...)
	var c comparison
	if err := json.Unmarshal([]byte(out), &c); err != nil || code != want {
		t.Fatalf("snapshot compare %v: exit %d, want %d, %v\n%s", args, code, want, err, out)
	}
	return c
}

// A snapshot of the released simulated controller, a write by an independent client, and
// what the comparison and the watch then say.
func TestSnapshots(t *testing.T) {
	i := slices.IndexFunc(peers, func(p peer) bool { return p.noWrite == "" })
	if i < 0 {
		t.Skip("no client that writes was chosen")
	}
	p := peers[i]
	c := serve(t, released, "plant.L5X", nil, "--scenario", "scenario.yaml", "--allow-any-client")
	s := newSnapshots(t, c)
	tags := []string{"LineSpeed", "MaxSpeed", "Produced", "Pump1", "PumpSpeed", "Range", "Program:Main.Step"}
	s.take(t, "before.json", 0, tags...)
	if r := s.compare(t, 0, "before.json", "--controller", "ADDR"); r.Outcome != "equal" || r.Schema != "compatible" || r.Values != "equal" || r.Identity != "same" {
		t.Errorf("nothing changed: %+v", r)
	}

	if r := p.write(t, c, "PumpSpeed", "1300"); !r.done() {
		t.Fatalf("write by %s: %s", p.name, r.raw)
	}
	const changed = "LineSpeed equal, MaxSpeed equal, Produced equal, Program:Main.Step equal, " +
		"Pump1 changed (value Pump1.Speed: 1450 > 1300), PumpSpeed changed (value PumpSpeed: 1450 > 1300), Range equal"
	if r := s.compare(t, 1, "before.json", "--controller", "ADDR"); r.outcomes() != changed || r.Outcome != "different" || r.Schema != "compatible" {
		t.Errorf("after the write by %s: %s", p.name, r.outcomes())
	}
	s.compare(t, 0, "before.json", "--controller", "ADDR", "--schema-only")

	// A tag without external access is not told from one that is not there.
	s.take(t, "secret.json", 7, "LineSpeed", "Secret", "Never")
	if r := s.compare(t, 1, "secret.json", "secret.json"); r.Outcome != "indeterminate" {
		t.Errorf("tags that nobody can see: %s", r.outcomes())
	}

	// The same names in another project: another type, and tags that are not there.
	other := newSnapshots(t, serve(t, released, "values.L5X", nil, "--allow-any-client"))
	other.dir = s.dir
	r := other.compare(t, 1, "before.json", "--controller", "ADDR")
	if r.Outcome != "different" || r.Schema != "incompatible" || strings.Count(r.outcomes(), " missing") != len(tags) {
		t.Errorf("another project: %s", r.outcomes())
	}

	// The watch sees the next write, and reads only.
	out, code := s.run(t, "tag", "watch", "ADDR", "PumpSpeed", "Secret", "--interval", "100ms", "--count", "3", "--format", "json")
	if lines := strings.Split(strings.TrimSpace(out), "\n"); code != 7 || len(lines) != 3 || !strings.Contains(lines[2], `"round":3`) || !strings.Contains(lines[2], `"values":[1300]`) || !strings.Contains(lines[2], `"outcome":"refused"`) {
		t.Errorf("watch: exit %d\n%s", code, out)
	}
	if n := c.count(t, "tag-write"); n != 1 {
		t.Errorf("%d writes, want the one of %s", n, p.name)
	}
}

// Values that a careless format loses come back from the released simulated controller as
// they were set: the text of each is known.
func TestSnapshotValues(t *testing.T) {
	c := serve(t, released, "values.L5X", []string{"-p", "127.0.0.1::44818"}, "--allow-any-client")
	s := newSnapshots(t, c)
	port, err := docker("port", c.name, "44818/tcp")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cl, err := client.Dial(ctx, strings.TrimSpace(strings.Split(port, "\n")[0]))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cl.Close() }()
	lc, err := logix.New(cl)
	if err != nil {
		t.Fatal(err)
	}
	write := func(tag string, v logix.Value, err error) {
		t.Helper()
		if err == nil {
			err = lc.Write(ctx, tag, v)
		}
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
	}
	real32 := func(bits ...uint32) logix.Value {
		v := logix.Value{Type: cip.TypeREAL, Count: len(bits)}
		for _, b := range bits {
			v.Data = binary.LittleEndian.AppendUint32(v.Data, b)
		}
		return v
	}
	v, err := logix.Ints(cip.TypeLINT, math.MaxInt64)
	write("Big", v, err)
	write("Double", logix.Value{Type: cip.TypeLREAL, Count: 1, Data: binary.LittleEndian.AppendUint64(nil, 0x7FF8000000000001)}, nil)
	write("Reals", real32(0x3DCCCCCD, 0x80000000, 0x7F800000, 0xFF800000, 0x7FC00001, 1), nil)
	v, err = logix.Ints(cip.TypeDINT, 0, 1, 2, 10, 11, math.MinInt32)
	write("Grid", v, err)
	v, err = logix.Ints(cip.TypeDINT, 7, 8, 9)
	write("Pumps[1].Counts", v, err)
	write("Pumps[1].Limit.High", real32(0x7F7FFFFF), nil)
	v, err = logix.Strings("5$ \r\n")
	write("Text", v, err)

	tags := []string{"Big", "Double", "Reals", "Grid", "Bits", "Pumps", "Text"}
	out := s.take(t, "a.json", 0, tags...)
	for _, want := range []string{
		`"value": "9223372036854775807"`, `"value": "NaN:7FF8000000000001"`,
		`"value": ["0.1", "-0", "+Inf", "-Inf", "NaN:7FC00001", "1e-45"]`,
		`"value": [0, 1, 2, 10, 11, -2147483648]`, `"Counts": [7, 8, 9]`, `"High": "3.4028235e+38"`, `"value": "5$$ $0D$0A"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in the snapshot", want)
		}
	}
	if t.Failed() {
		t.Log(out)
	}
	if r := s.compare(t, 0, "a.json", "--controller", "ADDR"); r.Outcome != "equal" {
		t.Errorf("%s", r.outcomes())
	}
	// One bit of a NaN, and one less than the largest LINT: a float has the same value.
	write("Reals[4]", real32(0x7FC00000), nil)
	v, err = logix.Ints(cip.TypeLINT, math.MaxInt64-1)
	write("Big", v, err)
	r := s.compare(t, 1, "a.json", "--controller", "ADDR")
	if got := r.outcomes(); r.Schema != "compatible" || !strings.Contains(got, "Big changed (value Big: 9223372036854775807 > 9223372036854775806)") || !strings.Contains(got, "Reals changed (value Reals[4]: NaN:7FC00001 > NaN:7FC00000)") || strings.Count(got, " equal") != 5 {
		t.Errorf("%s", got)
	}
}
