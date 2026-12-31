// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/l5x"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/logixproject"
	"github.com/otfabric/go-ethernetip/server"

	"github.com/otfabric/ethernetipctl/internal/eip"
)

const (
	lineL5X    = "../testdata/line.L5X"    // every kind of declaration
	adapterL5X = "../testdata/adapter.L5X" // what the adapter of --logix and the fixture have
)

// changed writes a copy of a project with one text replaced.
func changed(t testing.TB, file, from, to string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	must(t, err)
	if bytes.Count(b, []byte(from)) != 1 {
		t.Fatalf("%q is in %s %d times", from, file, bytes.Count(b, []byte(from)))
	}
	p := filepath.Join(t.TempDir(), "changed.L5X")
	must(t, os.WriteFile(p, bytes.Replace(b, []byte(from), []byte(to), 1), 0o600))
	return p
}

// object returns the element of a JSON array whose name is name.
func object(t testing.TB, m map[string]any, list, name string) map[string]any {
	t.Helper()
	for _, x := range m[list].([]any) {
		if o := x.(map[string]any); o["name"] == name {
			return o
		}
	}
	t.Fatalf("%s has no %q", list, name)
	return nil
}

func TestProjectInspect(t *testing.T) {
	run(t, "project", "inspect", lineL5X).want(t, 0).has(t, `controller "Line1"`, "whole project", "l5x1:", "alias for Pump1.Speed (DINT)",
		"not described", "effective access read-only", "constant", "usage Input", "bit 1 of ZZZZZZZZZZPump1", "Program:Guard", "Elements not read: Module (1)")
	run(t, "project", "inspect", lineL5X, "--format", "table").want(t, 0).has(t, "KIND", "Pump.Faulted", "excluded", "skipped")

	m := run(t, "project", "inspect", lineL5X, "--format", "json").want(t, 0).json(t)
	for name, want := range map[string][4]string{ // kind, access, effective, whole
		"LineSpeed":            {"base", "read-write", "read-write", "read-write"},
		"Produced":             {"base", "read-only", "read-only", "read-only"},
		"Secret":               {"base", "none", "none", "none"},
		"Pump1":                {"base", "read-write", "read-write", "read-only"},
		"PumpFaulted":          {"alias", "read-write", "read-only", "read-only"},
		"Input":                {"alias", "read-write", "unknown", "unknown"},
		"Delay":                {"base", "read-write", "read-write", "unknown"},
		"Program:Main.Request": {"base", "read-write", "read-write", "read-write"},
	} {
		x := object(t, m, "tags", name)
		if got := [4]string{x["kind"].(string), x["access"].(string), x["effective_access"].(string), x["whole_access"].(string)}; got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	if x := object(t, m, "tags", "PumpSpeed"); x["alias_for"] != "Pump1.Speed" || x["target"].(map[string]any)["type"] != "DINT" {
		t.Errorf("alias: %v", x)
	}
	if x := object(t, m, "tags", "Input"); x["target"] != nil {
		t.Errorf("a target that is not described: %v", x)
	}
	if x := object(t, m, "excluded", "Stop"); x["code"] != "safety" {
		t.Errorf("excluded: %v", x)
	}
	odd := changed(t, lineL5X, `Name="LineSpeed" TagType="Base" DataType="DINT" Constant="false"`, `Name="LineSpeed" TagType="Base" DataType="DINT"`)
	run(t, "project", "inspect", odd).want(t, 0).has(t, "constant unknown")
	m = run(t, "project", "inspect", changed(t, lineL5X, `SoftwareRevision="35.00"`, `SoftwareRevision="99.00"`), "--format", "json").want(t, 0).json(t)
	if m["notes"] != 1.0 || m["unresolved"] != 2.0 {
		t.Errorf("notes %v, unresolved %v", m["notes"], m["unresolved"])
	}
	run(t, "project", "inspect").want(t, 2)
	run(t, "project").want(t, 0).has(t, "inspect", "validate", "compare")
	run(t, "project", "diff", lineL5X, lineL5X).want(t, 2)
}

// Invalid, unresolved and excluded are three things: an error with exit 3, a report with
// exit 1, and an entry of the report that changes nothing.
func TestProjectValidate(t *testing.T) {
	run(t, "project", "validate", adapterL5X).want(t, 0).has(t, "valid, whole project, resolved: 0 unresolved")

	safety := changed(t, adapterL5X, `<Tag Name="Speed"`, `<Tag Class="Safety" Name="Speed"`)
	m := run(t, "project", "validate", safety, "--format", "json").want(t, 0).json(t)
	if m["outcome"] != "resolved" || len(m["excluded"].([]any)) != 1 {
		t.Errorf("excluded: %v", m)
	}

	r := run(t, "project", "validate", lineL5X, "--format", "json").want(t, 1)
	if m := r.json(t); m["outcome"] != "unresolved" || m["unresolved"] != 2.0 || m["accepted"] != nil || r.stderr != "" {
		t.Errorf("unresolved: %v, stderr %q", m, r.stderr)
	}
	run(t, "project", "validate", lineL5X, "--format", "table").want(t, 1).has(t, "type-not-described", "excluded")

	// Accepting changes the exit code and not the report.
	run(t, "project", "validate", lineL5X, "--accept", "type-not-described").want(t, 1)
	m = run(t, "project", "validate", lineL5X, "--accept", "type-not-described,alias-unresolved", "--format", "json").want(t, 0).json(t)
	if a := m["accepted"].(map[string]any); m["outcome"] != "unresolved" || a["outcome"] != "resolved" || len(m["problems"].([]any)) != 2 {
		t.Errorf("accepted: %v", m)
	}
	run(t, "project", "validate", lineL5X, "--accept", "type-not-described,alias-unresolved").want(t, 0).has(t, "accepted by the caller, not verified")
	// By name: the predefined type, and no other one.
	run(t, "project", "validate", lineL5X, "--accept", "type-not-described=timer,alias-unresolved=Input").want(t, 0).has(t, "type-not-described of timer")
	lost := changed(t, lineL5X, `Name="LineSpeed" TagType="Base" DataType="DINT"`, `Name="LineSpeed" TagType="Base" DataType="Recipe"`)
	run(t, "project", "validate", lost, "--accept", "type-not-described=TIMER,alias-unresolved").want(t, 1).has(t, "Recipe")
	m = run(t, "project", "validate", lost, "--accept", "type-not-described,alias-unresolved", "--format", "json").want(t, 0).json(t)
	if x := object(t, m, "problems", "Delay"); x["type"] != "TIMER" {
		t.Errorf("the type of a problem: %v", x)
	}
	for _, bad := range []string{"typo", "typo=TIMER", "untested-revision", "type-not-described=", "=TIMER", " type-not-described"} {
		r = run(t, "project", "validate", lineL5X, "--accept", bad, "--format", "json").want(t, 3)
		if _, code := r.errorCode(t); code != "invalid_value" {
			t.Errorf("--accept %q: %s", bad, code)
		}
	}

	// A revision that was not tested is a note.
	m = run(t, "project", "validate", changed(t, adapterL5X, `SoftwareRevision="35.00"`, `SoftwareRevision="99.00"`), "--format", "json").want(t, 0).json(t)
	if m["notes"] != 1.0 || m["outcome"] != "resolved" {
		t.Errorf("a note: %v", m)
	}

	type place struct {
		code, where string
		line        bool
	}
	for name, tc := range map[string]struct {
		file string
		want place
	}{
		"no L5X":           {"../testdata/garbage.eds", place{"invalid_l5x", "", true}},
		"contradiction":    {changed(t, adapterL5X, `<Tag Name="Speed"`, `<Tag Name="Count"`), place{"invalid_l5x", "Count", true}},
		"another revision": {changed(t, adapterL5X, `SchemaRevision="1.0"`, `SchemaRevision="2.0"`), place{"unsupported_l5x", "", true}},
		"a long name":      {changed(t, adapterL5X, `<Tag Name="Speed"`, `<Tag Name="`+strings.Repeat("x", 600)+`"`), place{"l5x_limit_exceeded", "", true}},
		"missing file":     {"no/such/file.L5X", place{"input_file_open_failed", "", false}},
		"directory":        {"../testdata", place{"input_file_open_failed", "", false}},
	} {
		m := run(t, "project", "validate", tc.file, "--format", "json").want(t, 3).json(t)["error"].(map[string]any)
		where, _ := m["where"].(string)
		if _, line := m["line"]; m["kind"] != "invalid_input" || m["code"] != tc.want.code || line != tc.want.line || tc.want.where != "" && where != tc.want.where {
			t.Errorf("%s: %v", name, m)
		}
	}
}

// Every outcome of a comparison has its exit code: 0 for compatible and nothing else.
func TestProjectCompare(t *testing.T) {
	onlySafety := filepath.Join(t.TempDir(), "safety.L5X")
	must(t, os.WriteFile(onlySafety, []byte(`<RSLogix5000Content SchemaRevision="1.0" SoftwareRevision="35.00" TargetName="S" TargetType="Controller" ContainsContext="false"><Controller Use="Target" Name="S"><Tags><Tag Name="A" TagType="Base" DataType="DINT" Class="Safety"/></Tags></Controller></RSLogix5000Content>`), 0o600))
	other := changed(t, adapterL5X, `<Tag Name="Speed" TagType="Base" DataType="REAL"`, `<Tag Name="Speed" TagType="Base" DataType="DINT"`)
	open := changed(t, adapterL5X, `<Tag Name="Speed" TagType="Base" DataType="REAL" Constant="false"`, `<Tag Name="Speed" TagType="Base" DataType="REAL"`)
	member := changed(t, adapterL5X, `<Member Name="Speed" DataType="REAL"`, `<Member Name="Speed" DataType="DINT"`)
	for name, tc := range map[string]struct {
		required, actual string
		accept           string
		outcome          string
		exit             int
		tag, reason      string // a declaration and its one reason
	}{
		"same":                     {adapterL5X, adapterL5X, "", "compatible", 0, "Count", ""},
		"type":                     {adapterL5X, other, "", "incompatible", 1, "Speed", "type"},
		"type, accepted":           {adapterL5X, other, "type", "incompatible", 1, "Speed", "type"},
		"constant open":            {adapterL5X, open, "", "indeterminate", 1, "Speed", "constant"},
		"constant accepted":        {adapterL5X, open, "constant", "indeterminate", 0, "Speed", "constant"},
		"something else accepted":  {adapterL5X, open, "missing", "indeterminate", 1, "Speed", "constant"},
		"only excluded":            {onlySafety, onlySafety, "", "excluded", 1, "A", "excluded"},
		"only excluded, accepted":  {onlySafety, onlySafety, "excluded", "excluded", 1, "A", "excluded"},
		"a tag by its data type":   {adapterL5X, member, "", "incompatible", 1, "Motors", ""},
		"missing in whole project": {adapterL5X, onlySafety, "", "incompatible", 1, "Count", "missing"},
	} {
		t.Run(name, func(t *testing.T) {
			args := []string{"project", "compare", tc.required, tc.actual}
			if tc.accept != "" {
				args = append(args, "--accept", tc.accept)
			}
			m := run(t, append(args, "--format", "json")...).want(t, tc.exit).json(t)
			d := object(t, m, "declarations", tc.tag)
			reasons := d["reasons"].([]any)
			got := ""
			if len(reasons) > 0 {
				got = reasons[0].(map[string]any)["code"].(string)
			}
			if m["outcome"] != tc.outcome || got != tc.reason || (m["accepted"] != nil) != (tc.accept != "") {
				t.Errorf("%v %q\n%v", m["outcome"], got, m)
			}
			run(t, args...).want(t, tc.exit).has(t, strings.ToUpper(tc.outcome)+": ")
			run(t, append(args, "--format", "table")...).want(t, tc.exit).has(t, "OUTCOME")
		})
	}

	// The member that differs is named apart from the message.
	m := run(t, "project", "compare", adapterL5X, member, "--format", "json").want(t, 1).json(t)
	if x := object(t, m, "declarations", "Motor")["reasons"].([]any)[0].(map[string]any); x["code"] != "members" || x["member"] != "Speed" {
		t.Errorf("member: %v", x)
	}
	// What the two sides have is in fields, an access in the words of every command.
	readOnly := changed(t, adapterL5X, `<Tag Name="Count" TagType="Base" DataType="DINT" Constant="false" ExternalAccess="Read/Write"`, `<Tag Name="Count" TagType="Base" DataType="DINT" Constant="false" ExternalAccess="Read Only"`)
	for _, tc := range []struct{ file, tag, required, actual string }{{other, "Speed", "REAL", "DINT"}, {readOnly, "Count", "read-write", "read-only"}} {
		m = run(t, "project", "compare", adapterL5X, tc.file, "--format", "json").want(t, 1).json(t)
		if x := object(t, m, "declarations", tc.tag)["reasons"].([]any)[0].(map[string]any); x["required"] != tc.required || x["actual"] != tc.actual {
			t.Errorf("%s: %v", tc.tag, x)
		}
	}
	// Why something is excluded has its own code, whichever side excludes it.
	for _, args := range [][]string{{onlySafety, onlySafety}, {changed(t, onlySafety, ` Class="Safety"`, ``), onlySafety}} {
		m = run(t, append([]string{"project", "compare", "--format", "json"}, args...)...).want(t, 1).json(t)
		if x := object(t, m, "declarations", "A")["reasons"].([]any)[0].(map[string]any); x["code"] != "excluded" || x["exclusion"] != "safety" {
			t.Errorf("exclusion: %v", x)
		}
	}
	// A project with TIMER agrees with itself for a caller who answers for TIMER.
	run(t, "project", "compare", lineL5X, lineL5X, "--accept", "type-not-described=TIMER").want(t, 1)
	run(t, "project", "compare", lineL5X, lineL5X, "--accept", "type-not-described=TIMER,alias-target=Input").want(t, 0)
	// What only the other side has is no difference, and has its kind.
	more := changed(t, adapterL5X, `<Tag Name="Flags"`, `<Tag Name="motor" TagType="Base" DataType="DINT" ExternalAccess="Read/Write" Constant="false"/><Tag Name="Flags"`)
	m = run(t, "project", "compare", adapterL5X, more, "--format", "json").want(t, 0).json(t)
	if x := object(t, m, "additional", "motor"); x["kind"] != "tag" {
		t.Errorf("additional: %v", x)
	}

	for name, tc := range map[string]struct {
		args []string
		exit int
		code string
	}{
		"nothing to compare with":  {[]string{adapterL5X}, 2, "invalid_input"},
		"no file":                  {nil, 2, "invalid_input"},
		"three files":              {[]string{adapterL5X, adapterL5X, adapterL5X}, 2, "invalid_input"},
		"file and controller":      {[]string{adapterL5X, adapterL5X, "--controller", "127.0.0.1"}, 3, "invalid_flag_combination"},
		"route without controller": {[]string{adapterL5X, adapterL5X, "--route", "1/0"}, 3, "invalid_flag_combination"},
		"connected, no controller": {[]string{adapterL5X, adapterL5X, "--connected"}, 3, "invalid_flag_combination"},
		"a code that is none":      {[]string{adapterL5X, adapterL5X, "--accept", "Type"}, 3, "invalid_value"},
		"a code without a name":    {[]string{adapterL5X, adapterL5X, "--accept", "type="}, 3, "invalid_value"},
		"first file invalid":       {[]string{"../testdata/garbage.eds", adapterL5X}, 3, "invalid_l5x"},
		"second file invalid":      {[]string{adapterL5X, "../testdata/garbage.eds"}, 3, "invalid_l5x"},
		"bad address":              {[]string{adapterL5X, "--controller", "10.0.0.0/8"}, 3, "invalid_address"},
		"bad route":                {[]string{adapterL5X, "--controller", "127.0.0.1", "--route", "x"}, 3, "invalid_path"},
		"nobody there":             {[]string{adapterL5X, "--controller", refusedAddr(t)}, 4, "transport_connect_failed"},
		"no answer":                {[]string{adapterL5X, "--controller", silentListener(t), "--timeout", "200ms"}, 5, "request_timeout"},
	} {
		r := run(t, append(append([]string{"project", "compare"}, tc.args...), "--format", "json")...).want(t, tc.exit)
		if _, code := r.errorCode(t); code != tc.code {
			t.Errorf("%s: %s, want %s", name, code, tc.code)
		}
	}
	// A route in the environment is for controllers: two files are compared without it.
	t.Setenv("ETHERNETIPCTL_ROUTE", "1/0")
	run(t, "project", "compare", adapterL5X, adapterL5X).want(t, 0)
}

// A name of --accept is for a data type and a tag alike, which can share one: the documents
// say so. A program has a name of its own.
func TestProjectAcceptSharedName(t *testing.T) {
	const head = `<RSLogix5000Content SchemaRevision="1.0" SoftwareRevision="35.00" TargetName="%s" TargetType="%s" ContainsContext="%s"><Controller Use="%s" Name="C">`
	const foot = `</Controller></RSLogix5000Content>`
	write := func(name, content string) string {
		p := filepath.Join(t.TempDir(), name)
		must(t, os.WriteFile(p, []byte(content), 0o600))
		return p
	}
	required := write("required.L5X", fmt.Sprintf(head, "C", "Controller", "false", "Target")+
		`<DataTypes><DataType Name="Same" Family="NoFamily" Class="User"><Members><Member Name="A" DataType="DINT" Dimension="0" Hidden="false" ExternalAccess="Read/Write"/></Members></DataType></DataTypes>`+
		`<Tags><Tag Name="Same" TagType="Base" DataType="DINT" Constant="false" ExternalAccess="Read/Write"/></Tags>`+
		`<Programs><Program Name="Same"/></Programs>`+foot)
	// A part of a project: what it does not have is indeterminate.
	part := write("part.L5X", fmt.Sprintf(head, "X", "DataType", "true", "Context")+
		`<DataTypes><DataType Use="Target" Name="X" Family="NoFamily" Class="User"><Members><Member Name="A" DataType="DINT" Dimension="0" Hidden="false" ExternalAccess="Read/Write"/></Members></DataType></DataTypes>`+foot)
	args := []string{"project", "compare", required, part, "--format", "json", "--accept"}
	m := run(t, append(args, "missing=Other")...).want(t, 1).json(t)
	names := map[string]bool{}
	for _, x := range m["declarations"].([]any) {
		d := x.(map[string]any)
		if d["outcome"] != "indeterminate" || len(d["reasons"].([]any)) != 1 || d["reasons"].([]any)[0].(map[string]any)["code"] != "missing" {
			t.Errorf("%v", d)
		}
		names[d["kind"].(string)+" "+d["name"].(string)] = true
	}
	if len(names) != 3 || !names["type Same"] || !names["tag Same"] || !names["program Program:Same"] {
		t.Errorf("%v", names)
	}
	run(t, append(args, "missing=same")...).want(t, 1) // the program is left
	run(t, append(args, "missing=Program:Same")...).want(t, 1)
	run(t, append(args, "missing=same,missing=Program:Same")...).want(t, 0)
}

// services records the CIP services the fixture was asked for.
type services struct {
	*counters
	mu   sync.Mutex
	seen map[cip.Service]int
}

func (s *services) OnHandled(_ net.Addr, x cip.Service, _ cip.GeneralStatus, _ time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[x]++
}

// readServices are all services that `project compare --controller` may send; connecting
// with --connected adds Forward_Open and Forward_Close. None of them changes a controller.
var readServices = []cip.Service{
	cip.ServiceGetAttributesAll, cip.ServiceGetAttributeList, cip.ServiceGetAttributeSingle,
	0x4C, // Read Template (Template object); Read Tag for a tag
	0x55, // Get Instance Attribute List
	0x0A, // Multiple Service Packet
	0x52, // Unconnected_Send, the envelope of a request with --route
}

// whenListed calls f once, after the fixture has sent a tag list.
type whenListed struct {
	*counters
	once sync.Once
	f    func()
}

func (w *whenListed) OnHandled(_ net.Addr, x cip.Service, _ cip.GeneralStatus, _ time.Duration) {
	if x == 0x55 { // Get Instance Attribute List
		w.once.Do(w.f)
	}
}

// A controller that changes during the comparison is an error, whatever is accepted: there
// is no report, and a second run gives one.
func TestProjectCompareControllerChanged(t *testing.T) {
	w := &whenListed{counters: &counters{}}
	f := startFixture(t, server.WithMetrics(w))
	w.f = func() {
		if err := f.tags.AddTag("Added", cip.TypeDINT); err != nil {
			t.Error(err)
		}
	}
	args := []string{"project", "compare", adapterL5X, "--controller", "ADDR", "--accept", strings.Join(eip.ProjectReasonCodes(), ","), "--format", "json"}
	r := f.run(t, args...).want(t, 6)
	if kind, code := r.errorCode(t); kind != "protocol" || code != "controller_changed" {
		t.Errorf("%s, %s", kind, code)
	}
	if m := r.json(t); m["outcome"] != nil || m["declarations"] != nil {
		t.Errorf("a report of a controller that changed: %v", m)
	}
	f.run(t, args...).want(t, 0)
}

func TestProjectCompareController(t *testing.T) {
	s := &services{counters: &counters{}, seen: map[cip.Service]int{}}
	f := startFixture(t, server.WithMetrics(s))
	// A write that travels inside another service would be seen here.
	var writes atomic.Int64
	f.tags.CheckWrite(func(context.Context, string, logix.Value) cip.GeneralStatus {
		writes.Add(1)
		return cip.StatusSuccess
	})
	args := []string{"project", "compare", adapterL5X, "--controller", "ADDR"}
	m := f.run(t, append(args, "--format", "json")...).want(t, 1).json(t)
	if m["outcome"] != "indeterminate" || m["actual"] != nil || m["controller"].(map[string]any)["target"] != f.addr {
		t.Errorf("%v", m)
	}
	sum := m["summary"].(map[string]any)
	if sum["incompatible"] != 0.0 || sum["compatible"] == 0.0 || len(m["additional"].([]any)) == 0 {
		t.Errorf("%v", sum)
	}
	// What no controller tells can be accepted. The report stays as it is.
	accept := append(slices.Clone(args), "--accept", "constant,member-access")
	a := f.run(t, append(accept, "--format", "json")...).want(t, 0).json(t)
	if a["outcome"] != "indeterminate" || a["accepted"].(map[string]any)["outcome"] != "compatible" || len(a["declarations"].([]any)) != len(m["declarations"].([]any)) {
		t.Errorf("accepted: %v", a)
	}
	f.run(t, accept...).want(t, 0).has(t, "accepted by the caller, not verified")
	f.run(t, append(args, "--route", "1/0")...).want(t, 1).has(t, "route 1/0")

	// A certain difference stays one.
	wrong := changed(t, adapterL5X, `<Tag Name="Speed" TagType="Base" DataType="REAL"`, `<Tag Name="Speed" TagType="Base" DataType="DINT"`)
	every := strings.Join(eip.ProjectReasonCodes(), ",")
	m = f.run(t, "project", "compare", wrong, "--controller", "ADDR", "--accept", every, "--format", "json").want(t, 1).json(t)
	if m["outcome"] != "incompatible" || m["accepted"].(map[string]any)["outcome"] != "incompatible" {
		t.Errorf("%v, %v", m["outcome"], m["accepted"])
	}

	s.mu.Lock()
	for x := range s.seen {
		if !slices.Contains(readServices, x) {
			t.Errorf("service %s (0x%02X) was sent", x, uint8(x))
		}
	}
	if len(s.seen) == 0 {
		t.Error("no service was seen")
	}
	s.mu.Unlock()
	f.run(t, append(accept, "--connected")...).want(t, 0).has(t, "(connected)")
	if n := writes.Load(); n != 0 {
		t.Errorf("%d writes", n)
	}
	// The guard does see a write.
	f.run(t, "tag", "write", "ADDR", "Count", "--type", "DINT", "--value", "1", "--yes").want(t, 0)
	if writes.Load() == 0 {
		t.Error("the test does not notice a write")
	}
}

func TestGenerateGo(t *testing.T) {
	src := run(t, "generate", "go", "--project", lineL5X, "--package", "line").want(t, 0).
		has(t, "from line.L5X. DO NOT EDIT.", "package line\n", "logixproject.Fingerprint").stdout
	f, err := parser.ParseFile(token.NewFileSet(), "line.go", src, parser.ParseComments)
	must(t, err)
	got := map[string]string{} // function -> what it returns
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok {
			x := fn.Type.Results.List[0].Type.(*ast.StarExpr).X.(*ast.IndexExpr)
			got[fn.Name.Name] = x.X.(*ast.SelectorExpr).Sel.Name
		}
	}
	// The restrictions of the project hold in the code: an alias, a constant and what is
	// Read Only are read, and what is hidden, unknown or a parameter has no binding.
	want := map[string]string{
		"BindLineSpeed": "Binding", "BindRange": "Binding", "BindMain_LineSpeed": "Binding", "BindMain_Step": "Binding",
		"BindMaxSpeed": "ReadBinding", "BindProduced": "ReadBinding", "BindPump1": "ReadBinding", "BindPumpSpeed": "ReadBinding", "BindPumpFaulted": "ReadBinding",
	}
	for name, kind := range want {
		if got[name] != kind {
			t.Errorf("%s: %q, want %q", name, got[name], kind)
		}
		delete(got, name)
	}
	if len(got) > 0 || strings.Contains(src, "Stop") || strings.Contains(src, "Ready") {
		t.Errorf("not expected: %v", got)
	}

	// It is the library's output, with the same bytes each time.
	r, err := os.Open(lineL5X)
	must(t, err)
	p, err := l5x.Parse(r)
	must(t, err)
	must(t, r.Close())
	lib, err := logixproject.GenerateGo(p, logixproject.GenerateOptions{Package: "line", Source: "line.L5X"})
	must(t, err)
	if string(lib) != src {
		t.Error("the CLI changed the generated code")
	}
	if again := run(t, "generate", "go", "--project", lineL5X, "--package", "line").want(t, 0).stdout; again != src {
		t.Error("two runs give two results")
	}

	// A selection does not depend on its order or on a name given twice.
	one := run(t, "generate", "go", "--project", lineL5X, "--tag", "Range", "--tag", "PumpSpeed").want(t, 0)
	two := run(t, "generate", "go", "--project", lineL5X, "--tag", "pumpspeed", "--tag", "Range", "--tag", "Range").want(t, 0)
	if one.stdout != two.stdout || strings.Contains(one.stdout, "MaxSpeed") || !strings.Contains(one.stdout, "logixproject.FingerprintSelection") {
		t.Errorf("selection:\n%s", one.stdout)
	}
	// A comma does not split a name.
	grid := changed(t, adapterL5X, `Dimensions="10"`, `Dimensions="10 2"`)
	run(t, "generate", "go", "--project", grid, "--tag", "Values[1,1]").want(t, 0).has(t, `"Values[1,1]"`)

	for name, tc := range map[string]struct {
		args []string
		exit int
		code string
	}{
		"no project":         {nil, 2, "invalid_input"},
		"an argument":        {[]string{"--project", lineL5X, "x"}, 2, "invalid_input"},
		"no such tag":        {[]string{"--project", lineL5X, "--tag", "Nope"}, 3, "tag_not_declared"},
		"an empty tag":       {[]string{"--project", lineL5X, "--tag", ""}, 3, "tag_not_declared"},
		"a safety tag":       {[]string{"--project", lineL5X, "--tag", "Stop"}, 3, "tag_not_described"},
		"not described":      {[]string{"--project", lineL5X, "--tag", "Delay.PRE"}, 3, "tag_not_described"},
		"code in a tag":      {[]string{"--project", lineL5X, "--tag", "Range\"\nfunc init() {}"}, 3, "tag_not_declared"},
		"package":            {[]string{"--project", lineL5X, "--package", "9bad"}, 3, "invalid_value"},
		"package, a keyword": {[]string{"--project", lineL5X, "--package", "func"}, 3, "invalid_value"},
		"package, blank":     {[]string{"--project", lineL5X, "--package", "_"}, 3, "invalid_value"},
		"package, none":      {[]string{"--project", lineL5X, "--package", ""}, 3, "invalid_value"},
		"no L5X":             {[]string{"--project", "../testdata/garbage.eds"}, 3, "invalid_l5x"},
		"timeout":            {[]string{"--project", lineL5X, "--timeout", "-1s"}, 3, "invalid_value"},
	} {
		r := run(t, append(append([]string{"generate", "go"}, tc.args...), "--format", "json")...).want(t, tc.exit)
		if _, code := r.errorCode(t); code != tc.code {
			t.Errorf("%s: %s, want %s", name, code, tc.code)
		}
	}
	run(t, "generate", "go", "--project", lineL5X, "--format", "xml").want(t, 3)
	run(t, "generate").want(t, 0).has(t, "eds codegen")
	if code := Run(t.Context(), []string{"generate", "go", "--project", lineL5X}, failingWriter{}, &syncBuffer{}); code != 10 {
		t.Errorf("unwritable stdout: %d", code)
	}
}

func TestGenerateGoFile(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "tags.go")
	src := run(t, "generate", "go", "--project", lineL5X).want(t, 0).stdout
	gen := func(args ...string) result {
		t.Helper()
		return run(t, append([]string{"generate", "go", "--project", lineL5X}, args...)...)
	}
	m := gen("--output", out, "--format", "json").want(t, 0).json(t)
	b, err := os.ReadFile(out)
	must(t, err)
	fp := run(t, "project", "inspect", lineL5X, "--format", "json").want(t, 0).json(t)
	if string(b) != src || m["kind"] != "go" || m["output"] != out || m["package"] != "project" || m["project"] != lineL5X ||
		m["fingerprint"] != fp["fingerprint"] || m["project_sha256"] != fp["sha256"] || !strings.Contains(src, `const Fingerprint = "`+m["fingerprint"].(string)+`"`) {
		t.Errorf("%v", m)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(out)
		must(t, err)
		if st.Mode().Perm() != 0o600 {
			t.Errorf("mode %04o", st.Mode().Perm())
		}
	}
	// The fingerprint of a selection is the one in the code.
	m = gen("--output", out, "--force", "--tag", "Range", "--format", "json").want(t, 0).json(t)
	b, err = os.ReadFile(out)
	must(t, err)
	if m["fingerprint"] == fp["fingerprint"] || !bytes.Contains(b, []byte(m["fingerprint"].(string))) || len(m["tags"].([]any)) != 1 {
		t.Errorf("selection: %v", m)
	}
	gen("--output", out).want(t, 3).errHas(t, "pass --force")
	gen("--output", out, "--force").want(t, 0).has(t, "wrote "+out, "fingerprint l5x1:")
	gen("--output", out, "--force", "--format", "table").want(t, 0).has(t, "FINGERPRINT")
	gen("--output", filepath.Join(dir, "no", "dir.go")).want(t, 10)

	// What fails leaves the file of an earlier run alone.
	before, err := os.ReadFile(out)
	must(t, err)
	gen("--output", out, "--force", "--tag", "Nope").want(t, 3)
	if after, err := os.ReadFile(out); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the file changed: %v", err)
	}

	// The project is never replaced, by whatever name the output leads to it.
	own := changed(t, lineL5X, `Name="Delay"`, `Name="Later"`)
	outs := []string{own, filepath.Join(filepath.Dir(own), ".", filepath.Base(own))}
	if hard := filepath.Join(filepath.Dir(own), "hard.go"); os.Link(own, hard) == nil {
		outs = append(outs, hard)
	} else if os.Getenv("ETHERNETIPCTL_REQUIRE_LINKS") == "1" {
		t.Fatal("ETHERNETIPCTL_REQUIRE_LINKS=1: no hard links here")
	}
	if link := filepath.Join(dir, "link.go"); symlink(t, own, link) {
		outs = append(outs, link)
	}
	before, err = os.ReadFile(own)
	must(t, err)
	for _, o := range outs {
		r := run(t, "generate", "go", "--project", own, "--output", o, "--force", "--format", "json").want(t, 3)
		if _, code := r.errorCode(t); code != "invalid_flag_combination" {
			t.Errorf("%s: %s", o, code)
		}
	}
	if after, err := os.ReadFile(own); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the project changed: %v", err)
	}
}

// Whatever a project calls its declarations, text and table output have no control
// character, and the generated code parses.
func TestProjectHostileNames(t *testing.T) {
	odd := changed(t, lineL5X, `DataType="TIMER"`, `DataType="X&#10;Y&#9;\u202e&#x9b;31m*/"`)
	b, err := os.ReadFile(odd)
	must(t, err)
	must(t, os.WriteFile(odd, bytes.ReplaceAll(b, []byte(`\u202e`), []byte("\u202e")), 0o600))
	for _, args := range [][]string{{"project", "inspect", odd}, {"project", "validate", odd}, {"project", "compare", odd, lineL5X}, {"project", "compare", lineL5X, odd}} {
		for _, format := range []string{"text", "table"} {
			out := run(t, append(args, "--format", format)...).stdout
			if out == "" || strings.ContainsAny(out, "\t\u202e\u009b") || strings.Contains(out, "X\nY") {
				t.Errorf("%v %s: %q", args, format, out)
			}
		}
	}
	src := run(t, "generate", "go", "--project", odd).want(t, 0).stdout
	if _, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0); err != nil || strings.ContainsAny(src, "\u202e\u009b") {
		t.Errorf("%v\n%s", err, src)
	}
}

// The documents name every code that the library has, so that one it adds is noticed here.
func TestProjectCodesAreDocumented(t *testing.T) {
	b, err := os.ReadFile("../docs/json-output.md")
	must(t, err)
	rows := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if cells := strings.SplitN(line, "|", 4); len(cells) == 4 {
			rows[strings.TrimSpace(cells[1])] = cells[2]
		}
	}
	reasons, problems, excluded := rows["`code` of a reason"], rows["`code` of a problem"], rows["`excluded`"]
	unresolved, notes, _ := strings.Cut(problems, "Notes:")
	for _, c := range logixproject.ReasonCodes() {
		if !strings.Contains(reasons, "`"+c+"`") {
			t.Errorf("reason %s", c)
		}
	}
	for _, c := range l5x.ProblemCodes() {
		if in := strings.Contains(unresolved, "`"+c.Code+"`"); in != c.Unresolved || in == strings.Contains(notes, "`"+c.Code+"`") {
			t.Errorf("problem %s", c.Code)
		}
	}
	for _, c := range l5x.ExclusionCodes() {
		if !strings.Contains(excluded, `"`+c+`"`) {
			t.Errorf("exclusion %s", c)
		}
	}
	// Completion offers what --accept takes.
	for cmd, codes := range map[string][]string{"validate": eip.ProjectProblemCodes(), "compare": eip.ProjectReasonCodes()} {
		run(t, "__complete", "project", cmd, lineL5X, "--accept", "").want(t, 0).has(t, codes...)
	}
}
