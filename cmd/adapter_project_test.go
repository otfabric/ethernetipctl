// SPDX-License-Identifier: MIT

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const scenarioYAML = "../testdata/scenario.yaml"

// scenarioFile writes a scenario file.
func scenarioFile(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "scenario.yaml")
	must(t, os.WriteFile(p, []byte(text), 0o600))
	return p
}

// detail returns the details of the events of one kind.
func (a *adapterRun) detail(t *testing.T, event string) []string {
	t.Helper()
	var out []string
	for _, ev := range jsonLines(t, a.stdout.String()) {
		if ev["event"] == event {
			d, _ := ev["detail"].(string)
			out = append(out, d)
		}
	}
	return out
}

// The project as a controller, by the commands of the tool: its tags, their access, what a
// scenario sets, and a write whose answer is lost and which was done all the same.
func TestAdapterProject(t *testing.T) {
	t.Parallel()
	a := startAdapter(t, "--project", lineL5X, "--allow-client", "127.0.0.1", "--scenario", scenarioFile(t, `
steps:
  - {at: 0s, set: [{tag: LineSpeed, type: DINT, value: "600"}, {tag: Pump1.Speed, type: DINT, value: "1450"}]}
faults:
  - {kind: lost-answer, tag: LineSpeed, writes: true, times: 1}
  - {kind: refuse, tag: Produced, reads: true, status: 0x02}
`))
	// The step at 0 is done before the adapter listens.
	run(t, "tag", "read", a.addr, "LineSpeed").want(t, 0).has(t, "600")
	eventually(t, "the end of the scenario", func() bool { return a.events(t)["scenario-ended"] == 1 })
	run(t, "identify", a.addr).want(t, 0).has(t, "Simulated Logix controller")
	run(t, "tag", "read", a.addr, "LineSpeed").want(t, 0).has(t, "600")
	run(t, "tag", "read", a.addr, "PumpSpeed").want(t, 0).has(t, "1450")
	if kind, code := run(t, "tag", "read", a.addr, "Produced", "--format", "json").want(t, 6).errorCode(t); kind != "refused" || code != "resource_unavailable" {
		t.Errorf("a refused read: %s %s", kind, code)
	}
	run(t, "tag", "write", a.addr, "LineSpeed", "--type", "DINT", "--value", "7", "--yes", "--timeout", patience.String()).want(t, 5)
	run(t, "tag", "read", a.addr, "LineSpeed").want(t, 0).has(t, " 7")
	run(t, "tag", "write", a.addr, "LineSpeed", "--type", "DINT", "--value", "8", "--yes").want(t, 0)
	// What the project does not permit.
	run(t, "tag", "write", a.addr, "MaxSpeed", "--type", "DINT", "--value", "8", "--yes").want(t, 6)
	run(t, "tag", "read", a.addr, "Secret").want(t, 6)
	if code := a.stop(t); code != 0 {
		t.Errorf("exit %d: %s", code, a.stderr.String())
	}
	if got := strings.Join(a.detail(t, "fault"), "\n"); got != "fault 0, lost-answer: applied to 1 request(s)\nfault 1, refuse: applied to 1 request(s)" {
		t.Errorf("faults:\n%s", got)
	}
	if d := a.detail(t, "project"); len(d) != 1 || !strings.Contains(d[0], "12 tag(s) served, 3 left out (2 safety)") || !strings.Contains(d[0], "clients 127.0.0.1") {
		t.Errorf("project: %q", d)
	}
}

// With a project, a client that is not named gets nothing: no session, no answer.
func TestAdapterProjectAdmission(t *testing.T) {
	a := startAdapter(t, "--project", adapterL5X, "--allow-client", "192.0.2.7", "--allow-client", "198.51.100.0/24", "--requests")
	for _, args := range [][]string{{"identify", a.addr}, {"tag", "read", a.addr, "Count"}, {"tag", "write", a.addr, "Count", "--type", "DINT", "--value", "1", "--yes"}} {
		if r := run(t, append(args, "--timeout", patience.String())...); r.code == 0 {
			t.Errorf("%v was served: %s", args, r.stdout)
		}
	}
	eventually(t, "the refusals", func() bool { return a.events(t)["client-refused"] == 3 })
	if ev := a.events(t); ev["request"] != 0 || ev["tag-write"] != 0 {
		t.Errorf("events %v", ev)
	}

	// Named, by its network, or not asked for.
	for _, args := range [][]string{{"--allow-client", "192.0.2.7", "--allow-client", "127.0.0.0/8"}, {"--allow-any-client"}} {
		a := startAdapter(t, append([]string{"--project", adapterL5X}, args...)...)
		run(t, "tag", "read", a.addr, "Count").want(t, 0)
		if n := a.events(t)["client-refused"]; n != 0 {
			t.Errorf("%v: %d refused", args, n)
		}
	}
}

func TestAdapterCheck(t *testing.T) {
	run(t, "adapter", "--project", adapterL5X, "--allow-client", "127.0.0.1", "--check").want(t, 0).has(t, "whole project, ready: 7 tag(s) served, 0 left out", "lets in 127.0.0.1;")
	run(t, "adapter", "--project", lineL5X, "--scenario", scenarioYAML, "--allow-any-client", "--check").want(t, 1).
		has(t, "incomplete: 12 tag(s) served, 3 left out (2 safety)", "lets in every client; 2 step(s), 2 fault(s)", "left-out line 34", "Local:1:I.Data.0")
	run(t, "adapter", "--project", lineL5X, "--allow-any-client", "--check", "--format", "table").want(t, 1).has(t, "LEVEL", "left-out")
}

// What is left out because it is safety is listed and counted by itself, in each format and
// by the adapter that runs, although the check is clean. A tag of a class that is not
// known is no safety part: the check is not clean.
func TestAdapterCheckSafety(t *testing.T) {
	data, err := os.ReadFile(adapterL5X)
	must(t, err)
	project := func(class string) string {
		p := filepath.Join(t.TempDir(), "p.L5X")
		tag := `<Tag Name="Stop" TagType="Base" DataType="BOOL" Class="` + class + `" Constant="false" ExternalAccess="Read/Write"/>`
		text := strings.Replace(string(data), "<Tags>", "<Tags>"+tag, 1)
		if text == string(data) {
			t.Fatal("no tags in the project")
		}
		must(t, os.WriteFile(p, []byte(text), 0o600))
		return p
	}
	safety := project("Safety")
	check := func(p string, more ...string) result {
		return run(t, append([]string{"adapter", "--project", p, "--allow-client", "127.0.0.1", "--check"}, more...)...)
	}
	check(safety).want(t, 0).has(t, "ready: 7 tag(s) served, 1 left out (1 safety)", "left-out", "safety", "Stop: a safety tag")
	check(safety, "--format", "table").want(t, 0).has(t, "left-out", "safety", "Stop")
	check(safety, "--format", "json").want(t, 0).has(t, `"outcome": "ready"`, `"left_out": 1`, `"safety_left_out": 1`, `"code": "safety"`, `"name": "Stop"`)
	check(project("Unheard")).want(t, 1).has(t, "incomplete: 7 tag(s) served, 1 left out,", "class-unknown", "Stop")

	a := startAdapter(t, "--project", safety, "--allow-client", "127.0.0.1")
	if d := a.detail(t, "project"); len(d) != 1 || !strings.Contains(d[0], "1 left out (1 safety)") {
		t.Errorf("project: %q", d)
	}
	if r := run(t, "tag", "read", a.addr, "Stop"); r.code == 0 {
		t.Errorf("a safety tag was served: %s", r.stdout)
	}
}

// Flags that contradict each other, and files that do not fit the project, are refused
// before anything listens.
func TestAdapterProjectInvalid(t *testing.T) {
	const code, address, conf = "invalid_flag_combination", "invalid_address", "invalid_config"
	project := []string{"--project", adapterL5X, "--allow-client", "127.0.0.1"}
	with := func(more ...string) []string { return append(append([]string{}, project...), more...) }
	scenario := func(text string) []string { return with("--scenario", scenarioFile(t, text)) }
	step := func(set string) []string { return scenario("steps: [{at: 1s, set: [" + set + "]}]") }
	fault := func(f string) []string { return scenario("faults: [" + f + "]") }
	for _, x := range []struct {
		name string
		args []string
		code string
		says string
	}{
		{"no client named", []string{"--project", adapterL5X}, code, "--allow-client"},
		{"check needs the clients too", []string{"--project", adapterL5X, "--check"}, code, "--allow-client"},
		{"named and any", with("--allow-any-client"), code, "exclude each other"},
		{"model", with("--config", "../testdata/adapter.yaml"), code, "--config"},
		{"demo tags", with("--logix"), code, "--logix"},
		{"echo", with("--echo"), code, "--echo"},
		{"max-io-timeout", with("--max-io-timeout", "10m"), code, "--max-io-timeout"},
		{"max-io-production", with("--max-io-production", "1"), code, "--max-io-production"},
		{"identity", with("--product-name", "x"), code, "--product-name"},
		{"scenario alone", []string{"--scenario", scenarioYAML}, code, "--project"},
		{"check alone", []string{"--check"}, code, "--project"},
		{"client alone", []string{"--allow-client", "127.0.0.1"}, code, "--project"},
		{"any client alone", []string{"--allow-any-client"}, code, "--project"},
		{"a host name", []string{"--project", adapterL5X, "--allow-client", "localhost"}, address, "localhost"},
		{"an address with a mask", []string{"--project", adapterL5X, "--allow-client", "10.0.0.7/24"}, address, "no network"},
		{"a mapped network", []string{"--project", adapterL5X, "--allow-client", "::ffff:10.0.0.0/104"}, address, "::ffff:10.0.0.0"},
		{"IPv6, which the adapter does not serve", []string{"--project", adapterL5X, "--allow-client", "::1"}, address, "IPv4 only"},
		{"an IPv6 network beside an address", with("--allow-client", "2001:db8::/32"), address, "IPv4 only"},
		{"an address with a zone", []string{"--project", adapterL5X, "--allow-client", "fe80::1%en0"}, address, "fe80::1%en0"},
		{"an address with a port", []string{"--project", adapterL5X, "--allow-client", "10.0.0.7:44818"}, address, "10.0.0.7:44818"},
		{"a mask too long", []string{"--project", adapterL5X, "--allow-client", "10.0.0.0/33"}, address, "10.0.0.0/33"},
		{"half an address", []string{"--project", adapterL5X, "--allow-client", "10.0"}, address, "10.0"},
		{"two in one", []string{"--project", adapterL5X, "--allow-client", "10.0.0.1 10.0.0.2"}, address, "10.0.0.2"},
		{"one of two is wrong", with("--allow-client", "nobody"), address, "nobody"},
		{"an empty client", []string{"--project", adapterL5X, "--allow-client", ""}, code, "--allow-client"},
		{"no L5X", []string{"--project", "../testdata/garbage.eds", "--allow-any-client"}, "invalid_l5x", ""},
		{"no file", []string{"--project", "none.L5X", "--allow-any-client"}, "input_file_open_failed", ""},
		{"listen", with("--check", "--listen", "a b"), address, "--listen"},
		{"duration", with("--duration", "-1s"), "invalid_value", "--duration"},

		{"empty scenario", scenario("steps: []"), conf, "neither steps nor faults"},
		{"unknown field", scenario("stepz: []"), conf, "stepz"},
		{"no value", scenario("steps: [{at: 1s}]"), conf, "sets nothing"},
		{"time", scenario("steps: [{at: soon, set: [{tag: Count, type: DINT, value: 1}]}]"), conf, "soon"},
		{"negative time", scenario("steps: [{at: -1s, set: [{tag: Count, type: DINT, value: 1}]}]"), conf, "-1s"},
		{"order", scenario("steps: [{at: 2s, set: [{tag: Count, type: DINT, value: 1}]}, {at: 1s, set: [{tag: Count, type: DINT, value: 1}]}]"), conf, "before"},
		{"repeat", scenario("repeat: 1s\nsteps: [{at: 2s, set: [{tag: Count, type: DINT, value: 1}]}]"), conf, "repeats"},
		{"repeat alone", scenario("repeat: 1s\nfaults: [{kind: lost-answer}]"), conf, "repeat without steps"},
		{"unknown tag", step("{tag: Nope, type: DINT, value: 1}"), conf, "Nope"},
		{"wrong type", step("{tag: Count, type: REAL, value: 1}"), conf, "Count"},
		{"value", step("{tag: Count, type: DINT, value: x}"), conf, "Count"},

		{"fault kind", fault("{kind: explode}"), conf, "lost-answer"},
		{"fault tag", fault("{kind: lost-answer, tag: Nope}"), conf, "Nope"},
		{"fault without status", fault("{kind: refuse}"), conf, "status"},
		{"a refusal that leaves the outcome open", fault("{kind: refuse, status: 0x06}"), conf, "0x06"},
		{"fault delay", fault("{kind: delay, delay: long}"), conf, "long"},
		{"fault without delay", fault("{kind: delay}"), conf, "delay"},
		{"too many faults", fault(strings.Repeat("{kind: lost-answer},", 257)), conf, "257"},
	} {
		t.Run(x.name, func(t *testing.T) {
			r := run(t, append([]string{"adapter", "--listen", "127.0.0.1:0", "--io-address", "127.0.0.1:0", "--duration", "1ms", "--format", "json"}, x.args...)...).want(t, 3)
			if _, got := r.errorCode(t); got != x.code || !strings.Contains(r.stdout, x.says) {
				t.Errorf("code %s, want %s: %s", got, x.code, r.stdout)
			}
		})
	}
}

// The values go on changing while the adapter runs, and repeat; a stop in the middle, also
// of a fault that waits, ends it cleanly.
func TestAdapterScenarioRepeats(t *testing.T) {
	t.Parallel()
	a := startAdapter(t, "--project", adapterL5X, "--allow-any-client", "--scenario", scenarioFile(t, `
repeat: 40ms
steps:
  - {at: 0s, set: [{tag: Count, type: DINT, value: "1"}]}
  - {at: 20ms, set: [{tag: Count, type: DINT, value: "2"}]}
faults:
  - {kind: late-answer, tag: Speed, delay: 1h}
`))
	for _, want := range []string{" 1\n", " 2\n", " 1\n"} {
		eventually(t, "Count ="+want, func() bool { return strings.Contains(run(t, "tag", "read", a.addr, "Count").stdout+"\n", want) })
	}
	run(t, "tag", "read", a.addr, "Speed", "--timeout", patience.String()).want(t, 5)
	if code := a.stop(t); code != 0 || a.events(t)["scenario-ended"] != 0 {
		t.Errorf("exit %d: %s", code, a.stdout.String())
	}
}

// The scenario is what the file said at the start: whoever changes the file later changes
// nothing in the adapter, and no request does.
func TestAdapterScenarioReadOnce(t *testing.T) {
	p := scenarioFile(t, "faults: [{kind: refuse, tag: Speed, status: 0x02}]")
	a := startAdapter(t, "--project", adapterL5X, "--allow-client", "127.0.0.1", "--scenario", p)
	run(t, "tag", "read", a.addr, "Speed").want(t, 6)
	must(t, os.WriteFile(p, []byte("faults: [{kind: refuse, tag: Count, status: 0x02}]"), 0o600))
	run(t, "tag", "read", a.addr, "Speed").want(t, 6)
	run(t, "tag", "read", a.addr, "Count").want(t, 0)
	must(t, os.Remove(p))
	run(t, "tag", "read", a.addr, "Speed").want(t, 6)
	run(t, "tag", "read", a.addr, "Count").want(t, 0)
}

// Without a project nobody has to be named, as before.
func TestAdapterWithoutProjectAdmitsAll(t *testing.T) {
	a := startAdapter(t, "--logix")
	run(t, "tag", "read", a.addr, "Count").want(t, 0)
	if ev := a.events(t); ev["project"] != 0 || ev["client-refused"] != 0 {
		t.Errorf("events %v", ev)
	}
}
