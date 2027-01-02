// SPDX-License-Identifier: MIT

package cmd

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/server"
)

// The jq expressions of docs/json-output.md that are for the report of `diagnose` of v0.19.0 and
// of later versions give the same of both, for a device with a status that has flags.
func TestDocumentedJQOfDiagnose(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		if os.Getenv("ETHERNETIPCTL_REQUIRE_JQ") == "1" {
			t.Fatal("ETHERNETIPCTL_REQUIRE_JQ=1: there is no jq")
		}
		t.Skip("there is no jq (ETHERNETIPCTL_REQUIRE_JQ=1 makes this a failure)")
	}
	doc, err := os.ReadFile("../docs/json-output.md")
	must(t, err)
	_, section, ok := strings.Cut(string(doc), "### Upgrading a script that reads `diagnose`")
	section, _, _ = strings.Cut(section, "\n## ")
	example := regexp.MustCompile("(?s)```sh\nethernetipctl diagnose [0-9.]+ --format json \\| jq '\n(.*?)'\n```").FindStringSubmatch(section)
	if !ok || example == nil {
		t.Fatal("docs/json-output.md: no example")
	}
	def := regexp.MustCompile(`(?s)def num:.*?else \. end;`).FindString(example[1])
	rows := regexp.MustCompile("(?m)^\\| `([a-z-]+)` \\|.*\\| `([^`]*)` \\|$").FindAllStringSubmatch(section, -1)
	alone := regexp.MustCompile("With a later version alone, `([^`]*)`").FindStringSubmatch(section)
	if def == "" || len(rows) != 6 || alone == nil {
		t.Fatalf("docs/json-output.md: definition %q, %d rows, %q", def, len(rows), alone)
	}

	id := testIdentity
	id.Status = cip.StatusMinorRecoverableFault
	f := startFixture(t, server.WithIdentity(id))
	later := f.run(t, "diagnose", "ADDR", "--format", "json").json(t)
	// What v0.19.0 wrote for the same device: internal/eip/diagnose.go of that version.
	first := maps.Clone(later)
	first["checks"] = nil
	var checks []any
	for _, c := range later["checks"].([]any) {
		c := maps.Clone(c.(map[string]any))
		checks = append(checks, c)
		d, _ := c["detail"].(map[string]any)
		switch d = maps.Clone(d); c["name"] {
		case "register-session":
			d["session"] = hexWord(d["session"], 8)
		case "list-identity":
			d["status"] = hexWord(d["device_status"], 4) + " " + d["status_flags"].(string)
			d["state"] = d["state_name"]
			delete(d, "device_status")
			delete(d, "state_name")
			delete(d, "status_flags")
		case "identity":
			d["serial_number"] = hexWord(d["serial_number"], 8)
		case "tcpip-interface":
			d["status"] = d["interface_status"]
			delete(d, "interface_status")
		case "list-services":
			two := []any{map[string]any{"name": "Communications"}, map[string]any{"name": "Other"}}
			c["detail"] = map[string]any{"services": two}
			later["checks"].([]any)[len(checks)-1] = maps.Clone(c)
			d["services"] = "Communications,Other"
		}
		c["detail"] = d
	}
	first["checks"] = checks

	query := func(report map[string]any, expr string) string {
		t.Helper()
		b, err := json.Marshal(report)
		must(t, err)
		cmd := exec.CommandContext(t.Context(), jq, "-c", expr)
		cmd.Stdin = strings.NewReader(string(b))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%s\n%v: %s", expr, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	want := []string{"", "256", `"operational"`, "305419896", "1", `"Communications,Other"`}
	for i, row := range rows {
		expr := def + ` .checks[] | select(.name == "` + row[1] + `") | ` + strings.ReplaceAll(row[2], `\|`, "|")
		a, b := query(first, expr), query(later, expr)
		if a != b || want[i] != "" && a != want[i] || a == "" || a == "null" {
			t.Errorf("%s: %s of the report of v0.19.0, %s of this one, want %q", row[0], a, b, want[i])
		}
	}
	for _, r := range []map[string]any{first, later} {
		if got := query(r, example[1]); got != "256" {
			t.Errorf("the example gives %s", got)
		}
	}
	if got := query(later, alone[1]); got != "256" {
		t.Errorf("%s gives %s", alone[1], got)
	}
}

// hexWord is a number of a report as v0.19.0 wrote it.
func hexWord(v any, digits int) string {
	return fmt.Sprintf("0x%0*X", digits, uint64(v.(float64)))
}
