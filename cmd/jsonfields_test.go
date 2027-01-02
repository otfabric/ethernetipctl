// SPDX-License-Identifier: MIT

package cmd

import (
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/types"
)

// resultTypes are the results of the commands, by the first cell of their row in
// docs/json-output.md. `version` is tested with package buildinfo.
var resultTypes = map[string][]any{
	"`discover`":   {types.DiscoverResult{}},
	"`identify`":   {types.IdentifyResult{}},
	"`status`":     {types.StatusResult{}},
	"`services`":   {types.ServicesResult{}},
	"`interfaces`": {types.InterfacesResult{}},
	"`read`, `write`, `assembly read`, `assembly write`": {types.AttributeResult{}},
	"`objects`":                     {types.ObjectsResult{}},
	"`object`":                      {types.ObjectResult{}},
	"`reset`":                       {types.ResetResult{}},
	"`connections`":                 {types.ConnectionsResult{}},
	"`session`":                     {types.SessionResult{}},
	"`forward-open`":                {types.ForwardOpenResult{}},
	"`forward-close`":               {types.ForwardCloseResult{}},
	"`diagnose`":                    {types.DiagnoseResult{}},
	"`tag read`, `tag decode`":      {types.TagReadResult{}},
	"`tag write`":                   {types.TagWriteResult{}},
	"`tag read-many`":               {types.TagReadManyResult{}},
	"`tag write-many`":              {types.TagWriteManyResult{}},
	"`tag list`":                    {types.TagListResult{}},
	"`tag types`":                   {types.TemplateResult{}},
	"`eds inspect`":                 {types.EDSInspectResult{}},
	"`eds validate`":                {types.EDSValidateResult{}},
	"`project inspect`":             {types.ProjectInspectResult{}},
	"`project validate`":            {types.ProjectValidateResult{}},
	"`project compare`":             {types.ProjectCompareResult{}},
	"`generate go` with `--output`": {types.ProjectGoResult{}},
	"`snapshot take`":               {types.SnapshotTakeResult{}},
	"`snapshot inspect`":            {types.SnapshotInspectResult{}},
	"`snapshot compare`":            {types.SnapshotCompareResult{}},
	"`eds generate`, `eds codegen` with `--output`": {types.FileResult{}},
	"`io`":              {types.IOSample{}, types.IOLeft{}},
	"`tag watch`":       {types.TagWatchRound{}},
	"`adapter --check`": {types.AdapterCheckResult{}},
	"`adapter`":         {types.AdapterEvent{}},
}

// jsonFields adds the JSON fields of t, those of its parts included, to out.
func jsonFields(t reflect.Type, out map[string]reflect.Type) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	if at, ok := t.FieldByName("At"); ok && at.Type.Kind() == reflect.Func { // a format.Items
		jsonFields(at.Type.Out(0), out)
		return
	}
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case name == "-" || !f.IsExported():
			continue
		case f.Anonymous && name == "":
			jsonFields(f.Type, out)
			continue
		case name == "":
			name = f.Name // as encoding/json has it: no documented name
		}
		if _, seen := out[name]; !seen { // a type can hold itself
			out[name] = f.Type
			jsonFields(f.Type, out)
		}
	}
}

// fieldNames returns the words in backquotes that can be the name of a field.
func fieldNames(text string) []string {
	var out []string
	for _, m := range regexp.MustCompile("`([a-z][a-z0-9_]*)`").FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// Each command's JSON has the fields that docs/json-output.md names, and no others: a field
// that is renamed, added or removed without the document fails here, also where no golden
// file has it.
func TestJSONFieldsAreThoseOfTheDocument(t *testing.T) {
	raw, err := os.ReadFile("../docs/json-output.md")
	must(t, err)
	doc := string(raw)
	section := func(from, to string) string {
		_, s, ok := strings.Cut(doc, from)
		if !ok {
			t.Fatalf("the document has no %q", from)
		}
		s, _, _ = strings.Cut(s, to)
		return s
	}
	row := map[string]string{}
	for line := range strings.SplitSeq(section("\n## Results", "\n### Upgrading")+section("\n## Streams", "\n## Streams and stderr"), "\n") {
		if cells := strings.SplitN(strings.Trim(line, "| "), " | ", 2); strings.HasPrefix(line, "| `") && len(cells) == 2 {
			row[cells[0]] = cells[1]
		}
	}
	// What the rows refer to, by the field or the command that has it.
	parts := map[string]string{
		"identity":   section("\n## Identity", "\n## Results"),
		"connection": section("\nA `connection` object has", "\n"),
		"error":      section("| A failure inside a result |", "\n") + section("| Fatal error |", "\n"),
		"project":    section("\n## Logix projects", "\n## Snapshots"),
		"snapshot":   section("\n## Snapshots", "\n## Streams"),
		"items":      row["`tag read-many`"],
	}
	// Words of the rows that are values, or the keys of a map, and not fields.
	values := map[string][]string{
		"`object`":           {"revision", "max_instance", "number_of_instances", "max_class_attribute", "max_instance_attribute"},
		"`connections`":      {"open_requests", "open_format_rejects", "open_resource_rejects", "open_other_rejects", "close_requests", "close_format_rejects", "close_other_rejects", "connection_timeouts"},
		"`adapter --check`":  {"ready", "incomplete"},
		"`adapter`":          {"listening", "connected", "disconnected", "request", "reset", "stopping", "project", "fault", "dropped", "abandoned"},
		"`diagnose`":         {"identity"},
		"`project validate`": {"false"},
	}
	counters := fieldNames(section("the command's own counters", "\n"))[:3]
	for name := range row {
		if _, ok := resultTypes[name]; !ok && !strings.HasPrefix(name, "`version`") {
			t.Errorf("the row %s is not tested", name)
		}
	}
	for name, results := range resultTypes {
		text, ok := row[name]
		if !ok {
			t.Errorf("no row %s", name)
			continue
		}
		fields := map[string]reflect.Type{}
		for _, r := range results {
			jsonFields(reflect.TypeOf(r), fields)
		}
		documented := fieldNames(text)
		for _, d := range documented {
			if _, ok := fields[d]; !ok && !slices.Contains(values[name], d) {
				t.Errorf("%s: the document has %q, the result has not", name, d)
			}
		}
		for part, words := range parts {
			_, has := fields[part]
			if has || strings.HasPrefix(name, "`"+part) || part == "error" || part == "project" && strings.HasPrefix(name, "`generate go`") || part == "items" && name == "`tag watch`" {
				documented = append(documented, fieldNames(words)...)
			}
		}
		for _, f := range slices.Sorted(maps.Keys(fields)) {
			if !slices.Contains(documented, f) {
				t.Errorf("%s: the field %q is not in the document", name, f)
			}
			// A number above 2^53 loses digits in many parsers. The document leaves the
			// command's own counters as numbers.
			if k := fields[f].Kind(); (k == reflect.Int64 || k == reflect.Uint64) && !slices.Contains(counters, f) {
				t.Errorf("%s: %q is a 64-bit number", name, f)
			}
		}
	}
}
