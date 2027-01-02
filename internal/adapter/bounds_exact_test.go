// SPDX-License-Identifier: MIT

package adapter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/server"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// An assembly of 65000 octets is the largest of a model; one octet more is refused.
func TestModelAssemblySize(t *testing.T) {
	model := func(size int) string {
		return modelIdentity + fmt.Sprintf("assemblies: [{instance: 1, kind: input, size: %d}]\n", size)
	}
	if _, err := resolveModel(t, model(65000)); err != nil {
		t.Errorf("65000 octets: %v", err)
	}
	_, err := resolveModel(t, model(65001))
	wantInvalidConfig(t, "65001 octets", err)
}

// The values of a scenario count over all its steps: 65536 are taken, one more is refused.
func TestScenarioValuesBound(t *testing.T) {
	step := func(n int) Step {
		s := Step{At: "1s"}
		for range n {
			s.Set = append(s.Set, SetValue{Tag: "Count", Type: "DINT", Value: "1"})
		}
		return s
	}
	f := &Scenario{Steps: []Step{step(65535), step(1)}}
	if _, err := f.steps(); err != nil {
		t.Errorf("65536 values: %v", err)
	}
	f.Steps = append(f.Steps, step(1))
	if _, err := f.steps(); err == nil || !strings.Contains(err.Error(), "more than 65536 values") {
		t.Errorf("65537 values: %v", err)
	}
}

// The adapter keeps as many events for a slow stdout as LIMITATIONS.md says.
func TestEventQueueIsTheDocumentedOne(t *testing.T) {
	if eventQueue != 1024 {
		t.Errorf("%d events, documented 1024", eventQueue)
	}
}

// 64 MiB of data is the most of a model, to the octet.
func TestModelDataBound(t *testing.T) {
	model := func(last int) string {
		return modelIdentity + "assemblies:\n" + repeat(1032, "  - {instance: %d, kind: input, size: 65000}\n") +
			fmt.Sprintf("  - {instance: 2000, kind: input, size: %d}\n", last)
	}
	const last = 64<<20 - 1032*65000
	if _, err := resolveModel(t, model(last)); err != nil {
		t.Errorf("64 MiB: %v", err)
	}
	_, err := resolveModel(t, model(last+1))
	wantInvalidConfig(t, "64 MiB and one octet", err)
}

// The steps at 0 are done before the adapter listens: no client sees what was there before.
func TestStepsAtZeroAreDoneBeforeListening(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.yaml")
	if err := os.WriteFile(file, []byte("steps: [{at: 0s, set: [{tag: Count, type: DINT, value: \"77\"}]}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSimulation(t.Context(), &config.AdapterConfig{Project: "../../testdata/adapter.L5X", Scenario: file, AllowAnyClient: true})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.WithIdentity(cip.Identity{ProductName: "x"}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()
	e := newEmitter(func(types.AdapterEvent) {})
	defer e.close(time.Second)
	if err := s.attach(srv, e); err != nil {
		t.Fatal(err)
	}
	v, err := s.controller.Tags().Get("Count")
	if err != nil || len(v.Data) != 4 || v.Data[0] != 77 {
		t.Errorf("Count is %+v, %v", v, err)
	}
}

// A YAML alias counts as what it stands for: a file is as large as what it says.
func TestAliasesCountInFull(t *testing.T) {
	load := func(v any, text string) error {
		t.Helper()
		file := filepath.Join(t.TempDir(), "x.yaml")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return decodeFile(t.Context(), file, v)
	}
	const refused = "with each alias written out"
	value := strings.Repeat("x", 1<<20-4) // with the name of the tag of 4 octets, 1 MiB
	scenario := func(n int) string {
		return "steps:\n- set:\n  - {tag: Name, value: &v " + value + "}\n" + strings.Repeat("  - {tag: Name, value: *v}\n", n-1)
	}
	if err := load(&Scenario{}, scenario(16)); err != nil {
		t.Errorf("16 MiB: %v", err)
	}
	if err := load(&Scenario{}, strings.Replace(scenario(16), "tag: Name", "tag: Names", 1)); err == nil || !strings.Contains(err.Error(), refused) {
		t.Errorf("16 MiB and one octet: %v", err)
	}
	for name, text := range map[string]string{
		"assembly data": "assemblies:\n- {data: &v " + value + "}\n" + strings.Repeat("- {data: *v}\n", 16),
		"tag value":     "logix:\n  tags:\n  - {name: Name, value: &v " + value + "}\n" + strings.Repeat("  - {name: Name, value: *v}\n", 16),
		"template name": "logix:\n  templates:\n  - {name: &v " + value + "}\n" + strings.Repeat("  - {name: *v, members: [{name: *v}]}\n", 8),
	} {
		if err := load(&Model{}, text); err == nil || !strings.Contains(err.Error(), refused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The elements of the values of a scenario are counted before one is made: 1048576 over all
// the steps are taken, one more is refused.
func TestScenarioElementsBound(t *testing.T) {
	set := func(n int) Step {
		return Step{At: "1s", Set: []SetValue{{Tag: "Count", Type: "SINT", Value: strings.Repeat("1,", n-1) + "1"}}}
	}
	f := &Scenario{Steps: []Step{set(1<<20 - 1), set(1)}}
	if _, err := f.steps(); err != nil {
		t.Errorf("1048576 elements: %v", err)
	}
	f.Steps = append(f.Steps, set(1))
	if _, err := f.steps(); err == nil || !strings.Contains(err.Error(), "more than 1048576 elements") {
		t.Errorf("1048577 elements: %v", err)
	}
	// A STRING is one element, whatever its text is.
	f = &Scenario{Steps: []Step{{At: "1s"}}}
	for range MaxScenarioValues {
		f.Steps[0].Set = append(f.Steps[0].Set, SetValue{Tag: "Name", Type: " string", Value: strings.Repeat("a,", 20)})
	}
	if _, err := f.steps(); err != nil {
		t.Errorf("STRING values with commas: %v", err)
	}
	// What is refused is not made.
	f = &Scenario{Steps: []Step{set(4 << 20)}}
	if n := testing.AllocsPerRun(1, func() { _, _ = f.steps() }); n > 20 {
		t.Errorf("%v allocations for a value that is refused", n)
	}
}
