// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"slices"
	"strings"

	"github.com/otfabric/ethernetipctl/internal/format"
)

// SnapshotFile names a snapshot that was read.
type SnapshotFile struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// SnapshotController is the identity of the device that a snapshot was read from. It does
// not say which project it runs.
type SnapshotController struct {
	Vendor      uint16 `json:"vendor"`
	DeviceType  uint16 `json:"device_type"`
	ProductCode uint16 `json:"product_code"`
	Revision    string `json:"revision"`
	Serial      string `json:"serial"`
	Name        string `json:"name"`
}

// SnapshotProject is the project that was named when the snapshot was taken.
type SnapshotProject struct {
	Fingerprint string `json:"fingerprint"`
	Complete    bool   `json:"complete"`
}

// SnapshotInfo is what a snapshot says of itself.
type SnapshotInfo struct {
	// Version is that of the format of the file.
	Version  int    `json:"version"`
	Started  string `json:"started"`
	Finished string `json:"finished"`
	// Changes is "none" when the controller tells changes of its tags and there was none
	// during the reading, and "not-told" when it does not tell.
	Changes string `json:"changes"`
	// Controller is null when the device gave no identity, Project when none was named.
	Controller *SnapshotController `json:"controller"`
	Project    *SnapshotProject    `json:"project"`
	// Count is the number of tags.
	Count int `json:"count"`
}

// SnapshotUnreadable is a value that was not read, by its full name.
type SnapshotUnreadable struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// SnapshotTagProject is how the declaration of a tag compares with the controller.
type SnapshotTagProject struct {
	Outcome string   `json:"outcome"`
	Codes   []string `json:"codes"`
}

// SnapshotTag is a tag of a snapshot, without its value.
type SnapshotTag struct {
	Name string `json:"name"`
	// Type is "" when it is not known.
	Type   string `json:"type"`
	Dims   []int  `json:"dims"`
	Access string `json:"access"`
	// State is "read", "partial", "unreadable" or "not-listed".
	State      string                           `json:"state"`
	From       string                           `json:"from"`
	To         string                           `json:"to"`
	Unreadable format.Items[SnapshotUnreadable] `json:"unreadable"`
	Project    *SnapshotTagProject              `json:"project,omitempty"`
}

func (t *SnapshotTag) typeText() string {
	s := dash(printable(t.Type))
	if len(t.Dims) > 0 {
		s += strings.ReplaceAll(fmt.Sprint(t.Dims), " ", ",")
	}
	return s
}

// SnapshotTakeResult is the result of `snapshot take`.
type SnapshotTakeResult struct {
	FileResult
	Messaging
	SnapshotInfo
	// Failed counts the tags that were not read in full, Omitted the entries of their
	// Unreadable that are left out because the report would be too large.
	Failed  int                       `json:"failed"`
	Omitted int                       `json:"omitted"`
	Tags    format.Items[SnapshotTag] `json:"tags"`
}

// FailedTags returns how many tags were not read in full.
func (r *SnapshotTakeResult) FailedTags() int { return r.Failed }

// SnapshotInspectResult is the result of `snapshot inspect`.
type SnapshotInspectResult struct {
	SnapshotFile
	SnapshotInfo
	Failed  int                       `json:"failed"`
	Omitted int                       `json:"omitted"`
	Tags    format.Items[SnapshotTag] `json:"tags"`
}

func infoLines(b format.TextWriter, i *SnapshotInfo) {
	_, _ = fmt.Fprintf(b, "Read     %s to %s\n", i.Started, i.Finished)
	if i.Changes != "none" {
		_, _ = b.WriteString("         the controller does not tell whether its tags changed meanwhile\n")
	}
	if c := i.Controller; c != nil {
		_, _ = fmt.Fprintf(b, "Device   %s, revision %s, vendor %d, product code %d, serial %s\n", printable(c.Name), c.Revision, c.Vendor, c.ProductCode, c.Serial)
	}
	if p := i.Project; p != nil {
		_, _ = fmt.Fprintf(b, "Project  %s, as named by the caller\n", p.Fingerprint)
	}
}

func tagLines(b format.TextWriter, tags format.Items[SnapshotTag]) {
	for _, t := range tags.All() {
		_, _ = fmt.Fprintf(b, "  %-24s %-10s %-12s %s", printable(t.Name), t.State, t.typeText(), t.Access)
		if t.Project != nil {
			_, _ = fmt.Fprintf(b, ", project: %s", t.Project.Outcome)
			if len(t.Project.Codes) > 0 {
				_, _ = fmt.Fprintf(b, " (%s)", strings.Join(t.Project.Codes, ", "))
			}
		}
		_ = b.WriteByte('\n')
		if t.State == "not-listed" {
			continue
		}
		for _, u := range t.Unreadable.All() {
			_, _ = fmt.Fprintf(b, "      %s: %s\n", printable(u.Name), printable(u.Reason))
		}
	}
}

func omittedLine(b format.TextWriter, n int) {
	if n > 0 {
		_, _ = fmt.Fprintf(b, "  and %d more, left out: too many to list\n", n)
	}
}

func tagRows(row func(cells ...string), tags format.Items[SnapshotTag]) {
	for _, t := range tags.All() {
		row(printable(t.Name), t.State, t.typeText(), t.Access, t.From, t.To)
	}
}

var snapshotTagHeaders = []string{"TAG", "STATE", "TYPE", "ACCESS", "FROM", "TO"}

// WriteText implements format.TextMarshaler.
func (r *SnapshotTakeResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "%d of %d tags read in full at %s\n", r.Count-r.Failed, r.Count, r.via())
	infoLines(b, &r.SnapshotInfo)
	tagLines(b, r.Tags)
	omittedLine(b, r.Omitted)
	r.FileResult.WriteText(b)
}

// TableHeaders implements format.TableMarshaler.
func (r *SnapshotTakeResult) TableHeaders() []string { return snapshotTagHeaders }

// TableRows implements format.TableMarshaler.
func (r *SnapshotTakeResult) TableRows(row func(cells ...string)) { tagRows(row, r.Tags) }

// WriteText implements format.TextMarshaler.
func (r *SnapshotInspectResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "%s: a snapshot, version %d, %d of %d tags read in full\n", printable(r.File), r.Version, r.Count-r.Failed, r.Count)
	infoLines(b, &r.SnapshotInfo)
	tagLines(b, r.Tags)
	omittedLine(b, r.Omitted)
}

// TableHeaders implements format.TableMarshaler.
func (r *SnapshotInspectResult) TableHeaders() []string { return snapshotTagHeaders }

// TableRows implements format.TableMarshaler.
func (r *SnapshotInspectResult) TableRows(row func(cells ...string)) { tagRows(row, r.Tags) }

// SnapshotSource is one side of a comparison: a file, or a controller that was read now.
type SnapshotSource struct {
	*SnapshotFile
	*Messaging
	SnapshotInfo
}

func (s *SnapshotSource) name() string {
	if s.SnapshotFile != nil {
		return printable(s.File)
	}
	return s.via()
}

// SnapshotDifference is one thing that differs or cannot be compared.
type SnapshotDifference struct {
	Code string `json:"code"`
	// Name is the full name of the value, tag or member of a type.
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
	// Unreadable, of code "unreadable" only, has "before", "after" or both: there the text is
	// why the value was not read, and not the value.
	Unreadable []string `json:"unreadable,omitempty"`
}

// SnapshotTypeDiff is a structure that both have and that differs.
type SnapshotTypeDiff struct {
	Name        string                           `json:"name"`
	Differences format.Items[SnapshotDifference] `json:"differences"`
	// Omitted counts the differences of the type that Differences does not list, because the
	// report would be too large.
	Omitted int `json:"omitted"`
}

// SnapshotTagDiff is the outcome for one tag.
type SnapshotTagDiff struct {
	Name        string                           `json:"name"`
	Outcome     string                           `json:"outcome"`
	Schema      string                           `json:"schema"`
	Values      string                           `json:"values"`
	Differences format.Items[SnapshotDifference] `json:"differences"`
	// Omitted counts the values of the tag that differ or were not read and that Differences
	// does not list, because the report would be too large.
	Omitted int `json:"omitted"`
}

// SnapshotCompareResult is the result of `snapshot compare`.
type SnapshotCompareResult struct {
	Before SnapshotSource `json:"before"`
	After  SnapshotSource `json:"after"`
	// Outcome is "equal", "different" or "indeterminate"; Schema is for the types, Values
	// for the values, each by itself.
	Outcome string `json:"outcome"`
	Schema  string `json:"schema"`
	Values  string `json:"values"`
	// Identity and Project are "same", "different" or "unknown", and part of no outcome.
	Identity string `json:"identity"`
	Project  string `json:"project"`
	// Summary counts the tags by outcome.
	Summary map[string]int `json:"summary"`
	// Omitted counts the differences that are left out because the report would be too
	// large. The outcomes are those of all of them.
	Omitted int                            `json:"omitted"`
	Types   format.Items[SnapshotTypeDiff] `json:"types"`
	Tags    format.Items[SnapshotTagDiff]  `json:"tags"`
}

// sides are what the two have: "-" for nothing, and quotes for a STRING without characters.
func (d *SnapshotDifference) sides() (before, after string) {
	if d.Code == "value" || d.Code == "unreadable" {
		quote := func(s string) string {
			if s == "" {
				return `""`
			}
			return s
		}
		before, after = quote(printable(d.Before)), quote(printable(d.After))
		if slices.Contains(d.Unreadable, "before") {
			before = "not read (" + before + ")"
		}
		if slices.Contains(d.Unreadable, "after") {
			after = "not read (" + after + ")"
		}
		return before, after
	}
	return dash(printable(d.Before)), dash(printable(d.After))
}

func diffLines(b format.TextWriter, ds format.Items[SnapshotDifference]) {
	for _, d := range ds.All() {
		before, after := d.sides()
		_, _ = fmt.Fprintf(b, "      %-11s %s: %s -> %s\n", d.Code, printable(d.Name), before, after)
	}
}

// WriteText implements format.TextMarshaler.
func (r *SnapshotCompareResult) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "Before   %s, read %s\nAfter    %s, read %s\n", r.Before.name(), r.Before.Started, r.After.name(), r.After.Started)
	_, _ = fmt.Fprintf(b, "Outcome  %s: types %s, values %s\n", r.Outcome, r.Schema, r.Values)
	_, _ = fmt.Fprintf(b, "Beside   device identity %s, project fingerprint %s (not part of the outcome)\n", r.Identity, r.Project)
	for _, t := range r.Types.All() {
		_, _ = fmt.Fprintf(b, "  type %s\n", printable(t.Name))
		diffLines(b, t.Differences)
		if t.Omitted > 0 {
			_, _ = fmt.Fprintf(b, "      and %d more differences, not listed\n", t.Omitted)
		}
	}
	for _, t := range r.Tags.All() {
		_, _ = fmt.Fprintf(b, "  %-24s %s\n", printable(t.Name), t.Outcome)
		diffLines(b, t.Differences)
		if t.Omitted > 0 {
			_, _ = fmt.Fprintf(b, "      %s\n", notListed(t.Omitted))
		}
	}
	if r.Omitted > 0 {
		_, _ = fmt.Fprintf(b, "Omitted  %d in all: too many to list, and part of the outcomes\n", r.Omitted)
	}
}

func notListed(n int) string { return fmt.Sprintf("and %d more values, not listed", n) }

// TableHeaders implements format.TableMarshaler.
func (r *SnapshotCompareResult) TableHeaders() []string {
	return []string{"TAG", "OUTCOME", "SCHEMA", "VALUES", "DIFFERENCE", "NAME", "BEFORE", "AFTER"}
}

// TableRows implements format.TableMarshaler.
func (r *SnapshotCompareResult) TableRows(row func(cells ...string)) {
	for _, t := range r.Tags.All() {
		if t.Differences.Len == 0 && t.Omitted == 0 {
			row(printable(t.Name), t.Outcome, t.Schema, t.Values, "-", "-", "-", "-")
		}
		for _, d := range t.Differences.All() {
			before, after := d.sides()
			row(printable(t.Name), t.Outcome, t.Schema, t.Values, d.Code, printable(d.Name), before, after)
		}
		if t.Omitted > 0 {
			row(printable(t.Name), t.Outcome, t.Schema, t.Values, "-", notListed(t.Omitted), "-", "-")
		}
	}
}
