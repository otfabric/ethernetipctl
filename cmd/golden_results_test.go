// SPDX-License-Identifier: MIT

package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// goldenOf are the golden files of the result types, by the row of docs/json-output.md.
var goldenOf = map[string][]string{
	"`discover`":   {"discover"},
	"`identify`":   {"identify"},
	"`status`":     {"status"},
	"`services`":   {"services"},
	"`interfaces`": {"interfaces"},
	"`read`, `write`, `assembly read`, `assembly write`": {"read", "write", "assembly-read", "assembly-write"},
	"`objects`":                     {"objects"},
	"`object`":                      {"object"},
	"`reset`":                       {"reset"},
	"`connections`":                 {"connections"},
	"`session`":                     {"session"},
	"`forward-open`":                {"forward-open"},
	"`forward-close`":               {"forward-close"},
	"`diagnose`":                    {"diagnose"},
	"`tag read`, `tag decode`":      {"tag-read", "tag-decode"},
	"`tag write`":                   {"tag-write", "tag-write-bit"},
	"`tag read-many`":               {"tag-read-many"},
	"`tag write-many`":              {"tag-write-many"},
	"`tag list`":                    {"tag-list"},
	"`tag types`":                   {"tag-types"},
	"`eds inspect`":                 {"eds-inspect"},
	"`eds validate`":                {"eds-validate-invalid"},
	"`project inspect`":             {"project-inspect"},
	"`project validate`":            {"project-validate-unresolved"},
	"`project compare`":             {"project-compare", "project-compare-controller"},
	"`generate go` with `--output`": {"generate-go"},
	"`snapshot take`":               {"snapshot-take"},
	"`snapshot inspect`":            {"snapshot-inspect"},
	"`snapshot compare`":            {"snapshot-compare"},
	"`eds generate`, `eds codegen` with `--output`": {"eds-generate", "eds-codegen"},
	"`io`":              {"io"},
	"`tag watch`":       {"tag-watch"},
	"`adapter --check`": {"adapter-check"},
	"`adapter`":         {"adapter-events"},
}

// Every result type has a golden file.
func TestEveryResultHasAGoldenFile(t *testing.T) {
	for name := range resultTypes {
		if len(goldenOf[name]) == 0 {
			t.Errorf("%s has no golden file", name)
		}
		for _, g := range goldenOf[name] {
			if _, err := os.Stat(filepath.Join("testdata", "golden", g+".json")); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// replaced returns r with what differs from run to run in its stdout replaced.
func (r result) replaced(t *testing.T, patterns ...string) result {
	t.Helper()
	for i := 0; i < len(patterns); i += 2 {
		re := regexp.MustCompile(patterns[i])
		if !re.MatchString(r.stdout) {
			t.Errorf("no %s in\n%s", patterns[i], r.stdout)
		}
		r.stdout = re.ReplaceAllString(r.stdout, patterns[i+1])
	}
	return r
}

// The results of the commands that write, close, generate or stream.
func TestGoldenJSONOfChangesAndFiles(t *testing.T) {
	f := startFixture(t)
	j := func(args ...string) result {
		t.Helper()
		return f.run(t, append(args, "--format", "json")...)
	}
	golden(t, "interfaces", j("interfaces", "ADDR").want(t, 0), f.addr)
	golden(t, "assembly-read", j("assembly", "read", "ADDR", "151").want(t, 0), f.addr)
	golden(t, "assembly-write", j("assembly", "write", "ADDR", "150", "--data", strings.Repeat("07", 32), "--yes").want(t, 0), f.addr)
	golden(t, "reset", j("reset", "ADDR", "--yes").want(t, 0), f.addr)
	golden(t, "tag-write", j("tag", "write", "ADDR", "Values", "--type", "INT", "--value", "1,-2", "--yes").want(t, 0), f.addr)
	golden(t, "tag-write-bit", j("tag", "write", "ADDR", "Flags.3", "--type", "DINT", "--value", "1", "--yes").want(t, 0), f.addr)
	triad := []string{"ADDR", "--config", "151", "--output", "152", "--input", "100", "--connection-serial", "5", "--originator-serial", "6"}
	f.run(t, append([]string{"forward-open", "--input-size", "32", "--rpi", "1s", "--timeout-multiplier", "4", "--keep"}, triad...)...).want(t, 0)
	golden(t, "forward-close", j(append([]string{"forward-close", "--yes"}, triad...)...).want(t, 0), f.addr)

	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	slash := regexp.QuoteMeta(strings.Trim(func() string { b, _ := json.Marshal(dir + string(filepath.Separator)); return string(b) }(), `"`))
	// The size and the checksum of a file go with the times and versions in it.
	const sum, size = `"sha256": "[0-9a-f]{64}"`, `"bytes": \d{3,}`
	golden(t, "snapshot-take", j("snapshot", "take", "ADDR", "Count", "Nope", "--output", path("s.json")).want(t, 7).
		replaced(t, slash, "DIR/", `"(started|finished|from|to)": "20[^"]*"`, `"$1": "<dynamic>"`, sum, `"sha256": "<dynamic>"`, size, `"bytes": "<dynamic>"`), f.addr)
	golden(t, "eds-generate", j("eds", "generate", "--from-device", "ADDR", "--output", path("d.eds")).want(t, 0).replaced(t, slash, "DIR/", sum, `"sha256": "<dynamic>"`, size, `"bytes": "<dynamic>"`), f.addr)
	golden(t, "eds-codegen", j("eds", "codegen", adapterEDS, "--output", path("e.go")).want(t, 0).replaced(t, slash, "DIR/", sum, `"sha256": "<dynamic>"`, size, `"bytes": "<dynamic>"`), "")
	golden(t, "generate-go", j("generate", "go", "--project", lineL5X, "--output", path("g.go")).want(t, 0).replaced(t, slash, "DIR/", sum, `"sha256": "<dynamic>"`, size, `"bytes": "<dynamic>"`), "")
	// A test binary of Go 1.26 does not know its modules: the list is empty there.
	golden(t, "version", run(t, "version", "--json").want(t, 0).replaced(t, `"(version|tag|commit|built|go|platform)":"[^"]*"`, `"$1":"<dynamic>"`,
		`"libraries":\[(\{"name":"go-ethernetip","version":"<dynamic>"\})?\]`, `"libraries":[{"name":"go-ethernetip","version":"<dynamic>"}]`), "")
	golden(t, "error-outcome", run(t, "tag", "write", silentListener(t), "Count", "--type", "DINT", "--value", "1", "--yes", "--timeout", "-1s", "--format", "json").want(t, 3), "")
}

func TestGoldenJSONOfDatagrams(t *testing.T) {
	f := startFixture(t)
	f.requireUDP(t)
	golden(t, "discover", discovered(t, "--address", f.addr, "--wait", "5s", "--max-devices", "1", "--timeout", "5s", "--format", "json"), f.addr)
	r := f.run(t, "io", "ADDR", "--config", "151", "--output", "152", "--input", "100", "--input-size", "32", "--rpi", "20ms", "--timeout-multiplier", "7", "--count", "1", "--io-address", "127.0.0.1:0", "--format", "json").want(t, 0)
	golden(t, "io", r, f.addr)
}

// The events of the adapter: one of each kind that a client causes, in order.
func TestGoldenJSONOfAdapterEvents(t *testing.T) {
	a := startAdapter(t, "--assembly", "100:input:4", "--assembly", "150:output:4", "--assembly", "152:input-only", "--logix", "--requests")
	run(t, "read", a.addr, "@1/1/7").want(t, 0)
	run(t, "write", a.addr, "@4/150/3", "--data", "01020304", "--yes").want(t, 0)
	run(t, "tag", "write", a.addr, "Count", "--type", "DINT", "--value", "7", "--yes").want(t, 0)
	run(t, "reset", a.addr, "--yes").want(t, 0)
	run(t, "forward-open", a.addr, "--output", "152", "--input", "100", "--input-size", "4", "--rpi", "100ms", "--timeout-multiplier", "7").want(t, 0)
	eventually(t, "the end of the connection and of a session", func() bool {
		ev := a.events(t)
		return ev["connection-closed"] > 0 && ev["disconnected"] > 0
	})
	a.stop(t)
	// The first event of each name; connections end on goroutines of their own.
	seen := map[string]any{}
	for _, ev := range jsonLines(t, a.stdout.String()) {
		name, _ := ev["event"].(string)
		if _, ok := seen[name]; !ok {
			seen[name] = ev
		}
	}
	doc, err := json.Marshal(seen)
	must(t, err)
	r := result{stdout: string(doc)}.replaced(t, `127\.0\.0\.1:\d+`, "HOST:PORT")
	golden(t, "adapter-events", r, a.addr)
}
