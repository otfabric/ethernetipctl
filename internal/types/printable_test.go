// SPDX-License-Identifier: MIT

package types

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/otfabric/ethernetipctl/internal/format"
)

// The escapes printable writes; built from parts so the source stays ASCII.
const (
	escNEL = `\u` + "0085"
	escLS  = `\u` + "2028"
	escBOM = `\u` + "feff"
)

func TestPrintable(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"Motor 1", "Motor 1"},
		{"caf\xc3\xa9 \xe6\xbc\xa2", "caf\xc3\xa9 \xe6\xbc\xa2"}, // e-acute and a CJK rune print
		{"\xef\xbf\xbd", "\xef\xbf\xbd"},                         // U+FFFD as such prints
		{"a\x1b[2Jb", `a\x1b[2Jb`},
		{"\r\n\t\a\b\f\v\x00", `\r\n\t\a\b\f\v\x00`},
		{"\x7f", `\x7f`},
		{"\xc2\x85", escNEL},                  // C1 control
		{"x\xe2\x80\xa8y", "x" + escLS + "y"}, // line separator
		{"\xef\xbb\xbf", escBOM},              // byte order mark
		{"a\xffb", `a\xffb`},                  // not UTF-8
		{"\xe2\x80", `\xe2\x80`},              // a cut rune
	} {
		if got := printable(c.in); got != c.want {
			t.Errorf("printable(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// bad returns what in s is neither printable nor a newline or tab.
func bad(s string) []string {
	var out []string
	for i, r := range s {
		switch {
		case r == '\n' || r == '\t':
		case r == utf8.RuneError:
			out = append(out, strconv.Quote(s[i:i+1]))
		case !strconv.IsPrint(r):
			out = append(out, strconv.QuoteRuneToASCII(r))
		}
	}
	return out
}

type textTable interface {
	format.TextMarshaler
	format.TableMarshaler
}

// textOf is the text of v as it writes it, before package format escapes what is left.
func textOf(v format.TextMarshaler) string {
	var b strings.Builder
	v.WriteText(&b)
	return b.String()
}

func rowsOf(v format.TableMarshaler) (rows [][]string) {
	v.TableRows(func(cells ...string) { rows = append(rows, cells) })
	return rows
}

// Every string a device sends is escaped in text and table output.
func TestDeviceStringsEscaped(t *testing.T) {
	const odd = "x\x1b]0;t\x07\r\nforged\t\x7f\xc2\x85\xe2\x80\xa8\xff"
	id, oddErr := Identity{ProductName: odd}, &ErrorInfo{Message: odd}
	h := uint16(0x0BEE)
	oddInfo := SnapshotInfo{Controller: &SnapshotController{Name: odd}, Project: &SnapshotProject{Fingerprint: "l5x1:0"}}
	oddTags := []SnapshotTag{{Name: odd, Type: odd, Dims: []int{2}, Project: &SnapshotTagProject{Outcome: "o", Codes: []string{"c"}}, Unreadable: format.ItemsOf([]SnapshotUnreadable{{Name: odd, Reason: odd}})}}
	oddDiffs := []SnapshotDifference{{Code: "value", Name: odd, Before: odd, After: odd}, {Code: "type", Name: odd, Before: odd}}
	for name, v := range map[string]textTable{
		"identify":  &IdentifyResult{Messaging: Messaging{Target: "t"}, Identity: &id},
		"status":    &StatusResult{Target: "t", Identity: id},
		"discover":  &DiscoverResult{Found: 1, Devices: format.ItemsOf([]Device{{Address: "a", Identity: id}})},
		"services":  &ServicesResult{Target: "t", Count: 1, Services: []Service{{Name: odd}}},
		"tag list":  &TagListResult{Count: 1, Program: "Program:" + odd, ProgramName: odd, Tags: []TagEntry{{Name: odd, Type: odd}}},
		"tag types": &TemplateResult{Name: odd, Members: []TemplateMember{{Name: odd, Type: "DINT"}}},
		"tag decode": &TagReadResult{Tag: "T", Type: "struct", Struct: odd, Handle: &h, Count: 1,
			Fields: []TagField{{Name: odd, Type: "STRUCT", Fields: []TagField{{Name: odd, Type: "STRING", Value: odd}}}}},
		"tag read": &TagReadResult{Tag: "T", Type: "STRING", Count: 1, Values: []any{odd}},
		"tag read-many": &TagReadManyResult{Count: 2, Failed: 1, ExchangeError: &ErrorInfo{Message: odd},
			Tags: []TagReadItem{{Tag: "T", Outcome: "read", Type: "STRING", Values: []any{odd}}, {Tag: "U", Outcome: "failed", Error: &ErrorInfo{Message: odd}}}},
		"tag write-many": &TagWriteManyResult{Count: 1, Failed: 1, ExchangeError: &ErrorInfo{Message: odd},
			Tags: []TagWriteItem{{Tag: "T", Outcome: "unknown", Type: "STRING", Values: []any{odd}, Error: &ErrorInfo{Message: odd}}}},
		"project inspect": &ProjectInspectResult{ProjectSource: ProjectSource{File: odd}, Controller: ProjectController{Name: odd, Processor: odd, Revision: odd}, SchemaRevision: odd, SoftwareRevision: odd, TargetType: odd, TargetName: odd,
			Types: format.ItemsOf([]ProjectType{{Name: odd, Family: odd, Class: odd, Members: []ProjectMember{{Name: odd, Type: odd, Dims: []int{2}, Host: odd, Bit: new(int)}}}}), Programs: []ProjectProgram{{Name: odd}},
			Tags:         format.ItemsOf([]ProjectTag{{Name: odd, Type: odd, Usage: odd, Dims: []int{2}}, {Name: odd, AliasFor: odd}, {Name: odd, AliasFor: odd, Target: &ProjectTarget{Name: odd, Type: odd}}}),
			Instructions: []ProjectComponent{{Name: odd}}, Modules: []ProjectComponent{{Name: odd}}, Excluded: format.ItemsOf([]ProjectExclusion{{Name: odd, Message: odd}}), Skipped: []ProjectSkipped{{Element: odd}}},
		"project validate": &ProjectValidateResult{ProjectSource: ProjectSource{File: odd}, Accepted: &Accepted{Accept: []Acceptance{{Code: "type-not-described", Name: odd}}}, Problems: format.ItemsOf([]ProjectProblem{{Name: odd, Message: odd}}), Excluded: format.ItemsOf([]ProjectExclusion{{Name: odd, Message: odd}}), Skipped: []ProjectSkipped{{Element: odd}}},
		"project compare": &ProjectCompareResult{Required: ProjectSource{File: odd}, Actual: &ProjectSource{File: odd}, Additional: []ProjectName{{Kind: "tag", Name: odd}},
			Declarations: format.ItemsOf([]ProjectDeclaration{{ProjectName: ProjectName{Kind: "type", Name: odd}, Reasons: []ProjectReason{{Message: odd}}}, {ProjectName: ProjectName{Kind: "tag", Name: odd}, Needs: []ProjectName{{Name: odd}}}})},
		"tag watch": &TagWatchRound{ControllerChanged: true, ExchangeError: &ErrorInfo{Message: odd},
			Tags: []TagReadItem{{Tag: "T", Outcome: "read", Type: "STRING", Values: []any{odd}}, {Tag: "U", Outcome: "failed", Error: &ErrorInfo{Message: odd}}}},
		"snapshot take":    &SnapshotTakeResult{SnapshotInfo: oddInfo, Tags: format.ItemsOf(oddTags)},
		"snapshot inspect": &SnapshotInspectResult{SnapshotFile: SnapshotFile{File: odd}, SnapshotInfo: oddInfo, Tags: format.ItemsOf(oddTags)},
		"snapshot compare": &SnapshotCompareResult{Before: SnapshotSource{SnapshotFile: &SnapshotFile{File: odd}}, After: SnapshotSource{Messaging: &Messaging{}},
			Types: format.ItemsOf([]SnapshotTypeDiff{{Name: odd, Differences: format.ItemsOf(oddDiffs)}}), Tags: format.ItemsOf([]SnapshotTagDiff{{Name: odd, Differences: format.ItemsOf(oddDiffs)}, {Name: odd}})},
		"adapter": &AdapterEvent{Timestamp: "t", Event: "tag-write", Address: odd, Remote: odd, Service: odd, Status: odd, Tag: odd, Detail: odd,
			Conn: &Connection{Path: odd}},
		"eds inspect":   &EDSInspectResult{File: odd},
		"eds validate":  &EDSValidateResult{File: odd, Issues: []EDSIssue{{Severity: "error", Section: odd, Message: odd}}},
		"file":          &FileResult{Output: odd},
		"adapter check": &AdapterCheckResult{ProjectSource: ProjectSource{File: odd}, Served: []string{odd}, Findings: []AdapterFinding{{Kind: "tag", Name: odd, Message: odd}}},
		"diagnose":      &DiagnoseResult{Target: "t", Checks: []Check{{Name: "identity", Detail: map[string]any{"product": odd}}, {Name: "identity", Error: oddErr}}},
		"object":        &ObjectResult{ClassAttributes: []AttributeValue{{Name: "revision", Error: oddErr}}, InstanceError: oddErr},
		"connections":   &ConnectionsResult{Counters: []Counter{{Name: "open_requests", Error: oddErr}}},
	} {
		text := textOf(v)
		if b := bad(text); len(b) > 0 || strings.Contains(text, "\nforged") || strings.Contains(text, "forged\t") {
			t.Errorf("%s text: not escaped %v in %q", name, b, text)
		}
		for _, row := range rowsOf(v) {
			for _, cell := range row {
				if b := bad(cell); len(b) > 0 || strings.ContainsAny(cell, "\n\t") {
					t.Errorf("%s table: not escaped %v in %q", name, b, cell)
				}
			}
		}
	}
}

// reset names the route it went through, as the other messaging commands do.
func TestResetNamesTheRoute(t *testing.T) {
	r := &ResetResult{Target: "10.0.0.1:44818", Route: "1/0", Type: 0, RTTMs: 1.5}
	text := textOf(r)
	if want := "Reset type 0 (power cycle) of 10.0.0.1:44818 route 1/0 accepted in 1.5 ms"; text != want {
		t.Errorf("text %q, want %q", text, want)
	}
	if got := rowsOf(r)[0][0]; got != "10.0.0.1:44818 route 1/0" {
		t.Errorf("table TARGET %q", got)
	}
	r.Route = ""
	if got := rowsOf(r)[0][0]; got != "10.0.0.1:44818" {
		t.Errorf("table TARGET without a route %q", got)
	}
}

// What a comparison does not list has a line in its tag and one in all, in text and table.
func TestOmittedOfAComparison(t *testing.T) {
	side := SnapshotSource{SnapshotFile: &SnapshotFile{File: "f"}}
	r := &SnapshotCompareResult{Before: side, After: side, Omitted: 7, Tags: format.ItemsOf([]SnapshotTagDiff{
		{Name: "A", Differences: format.ItemsOf([]SnapshotDifference{{Code: "value", Name: "A[0]", Before: "1", After: "2"}}), Omitted: 3}, {Name: "B", Omitted: 4}, {Name: "C"},
	})}
	text := textOf(r)
	for _, line := range []string{"A[0]: 1 -> 2\n      and 3 more values, not listed\n", " B ", "      and 4 more values, not listed\n", "Omitted  7 in all"} {
		if !strings.Contains(text, line) {
			t.Errorf("no %q in\n%s", line, text)
		}
	}
	rows := rowsOf(r)
	if len(rows) != 4 || rows[1][5] != "and 3 more values, not listed" || rows[2][5] != "and 4 more values, not listed" || rows[3][5] != "-" {
		t.Errorf("%v", rows)
	}
	r.Omitted, r.Tags = 0, format.ItemsOf([]SnapshotTagDiff{r.Tags.At(2)})
	if text := textOf(r); strings.Contains(text, "not listed") || strings.Contains(text, "Omitted") {
		t.Error(text)
	}
}
