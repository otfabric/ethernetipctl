// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strconv"
	"strings"
)

// ProjectSource names an L5X file and what it declares.
type ProjectSource struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	// Fingerprint identifies the declarations of the file (go-ethernetip
	// logixproject.Fingerprint). It does not identify what a controller runs.
	Fingerprint string `json:"fingerprint"`
	// Complete is true for the export of a whole controller. Of any other file it is not
	// known that a name it does not declare is not in the project.
	Complete bool `json:"complete"`
}

// ProjectController is what an L5X file says about the controller.
type ProjectController struct {
	Name        string `json:"name"`
	Processor   string `json:"processor"`
	Revision    string `json:"revision"`
	Description string `json:"description"`
}

// ProjectMember is a member of a data type, in the order of the file. It has no offset: an
// L5X file has none.
type ProjectMember struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Dims is the array length; empty for a single value.
	Dims   []int  `json:"dims"`
	Access string `json:"access"`
	Hidden bool   `json:"hidden"`
	// Host and Bit are the hidden member that holds a BIT member and its number in it.
	Host string `json:"host,omitempty"`
	Bit  *int   `json:"bit,omitempty"`
}

// ProjectType is a user-defined data type.
type ProjectType struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Family      string `json:"family"`
	Class       string `json:"class"`
	// Recognized is false for a class or family without a known meaning: all access in the
	// type is then unknown.
	Recognized bool            `json:"recognized"`
	Context    bool            `json:"context"`
	Members    []ProjectMember `json:"members"`
}

// ProjectTarget is the storage an alias stands for.
type ProjectTarget struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Dims []int  `json:"dims"`
}

// ProjectTag is a tag of the controller or of a program.
type ProjectTag struct {
	// Name is the full name, Program:Main.Speed for a tag of a program.
	Name string `json:"name"`
	// Program is the scope, "" for the controller.
	Program     string `json:"program"`
	Description string `json:"description"`
	// Kind is "base", "alias", "produced" or "consumed".
	Kind string `json:"kind"`
	// Type is "" for an alias: see Target.
	Type  string `json:"type"`
	Dims  []int  `json:"dims"`
	Usage string `json:"usage"`
	// Access is the external access declared for this name, EffectiveAccess what is left of
	// it through aliases, and WholeAccess what is left with every member in the value.
	Access          string `json:"access"`
	EffectiveAccess string `json:"effective_access"`
	WholeAccess     string `json:"whole_access"`
	// Constant is "yes", "no" or "unknown".
	Constant string `json:"constant"`
	AliasFor string `json:"alias_for,omitempty"`
	// Target is omitted for a tag that is no alias, and for an alias whose target the file
	// does not describe.
	Target  *ProjectTarget `json:"target,omitempty"`
	Context bool           `json:"context"`
}

// ProjectProgram is a program; its tags are among those of the project.
type ProjectProgram struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Context     bool   `json:"context"`
}

// ProjectComponent is a part of a project of which only the name is read.
type ProjectComponent struct {
	Name    string `json:"name"`
	Encoded bool   `json:"encoded"`
}

// ProjectExclusion is a program or tag that is left out on purpose.
type ProjectExclusion struct {
	Name string `json:"name"`
	// Code is "safety", "class-unknown" or "tag-type-unknown".
	Code    string `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line"`
}

// ProjectSkipped counts the elements of one XML name that are not read.
type ProjectSkipped struct {
	Element string `json:"element"`
	Count   int    `json:"count"`
}

// ProjectProblem is something a file leaves open.
type ProjectProblem struct {
	// Unresolved is true when a declaration, or the extent of the file, is left open, and
	// false for a note, which changes no outcome.
	Unresolved bool   `json:"unresolved"`
	Severity   string `json:"severity"`
	Code       string `json:"code"`
	// Name is the full name it is about, "" for the file.
	Name string `json:"name"`
	// Type is the data type that is not described, where the problem is that; else omitted.
	Type    string `json:"type,omitempty"`
	Message string `json:"message"`
	Line    int    `json:"line"`
}

// ProjectInspectResult is the result of `project inspect`.
type ProjectInspectResult struct {
	ProjectSource
	Size             int64              `json:"size"`
	SchemaRevision   string             `json:"schema_revision"`
	SoftwareRevision string             `json:"software_revision"`
	TargetType       string             `json:"target_type"`
	TargetName       string             `json:"target_name"`
	ContainsContext  string             `json:"contains_context"`
	Controller       ProjectController  `json:"controller"`
	Types            []ProjectType      `json:"types"`
	Programs         []ProjectProgram   `json:"programs"`
	Tags             []ProjectTag       `json:"tags"`
	Instructions     []ProjectComponent `json:"instructions"`
	Modules          []ProjectComponent `json:"modules"`
	Excluded         []ProjectExclusion `json:"excluded"`
	Skipped          []ProjectSkipped   `json:"skipped"`
	// Unresolved and Notes count what `project validate` lists.
	Unresolved int `json:"unresolved"`
	Notes      int `json:"notes"`
}

func dimsText(dims []int) string {
	if len(dims) == 0 {
		return ""
	}
	s := make([]string, len(dims))
	for i, d := range dims {
		s[i] = strconv.Itoa(d)
	}
	return "[" + strings.Join(s, ",") + "]"
}

func extent(complete bool) string {
	if complete {
		return "whole project"
	}
	return "part of a project"
}

// typeText is the type of a tag, or what an alias stands for.
func (t *ProjectTag) typeText() string {
	switch {
	case t.Target != nil:
		return "alias for " + printable(t.Target.Name) + " (" + printable(t.Target.Type) + dimsText(t.Target.Dims) + ")"
	case t.AliasFor != "":
		return "alias for " + printable(t.AliasFor) + " (not described)"
	default:
		return printable(t.Type) + dimsText(t.Dims)
	}
}

// detail is what a tag has beside its type and access.
func (t *ProjectTag) detail() string {
	var s []string
	if t.Kind != "base" && t.Kind != "alias" {
		s = append(s, t.Kind)
	}
	if t.Usage != "" {
		s = append(s, "usage "+printable(t.Usage))
	}
	if t.EffectiveAccess != t.Access {
		s = append(s, "effective access "+t.EffectiveAccess)
	}
	if t.WholeAccess != t.EffectiveAccess {
		s = append(s, "as a whole "+t.WholeAccess)
	}
	switch t.Constant {
	case "yes":
		s = append(s, "constant")
	case "unknown":
		if t.AliasFor == "" {
			s = append(s, "constant unknown")
		}
	}
	return strings.Join(s, ", ")
}

func (m *ProjectMember) typeText() string {
	s := printable(m.Type)
	if len(m.Dims) > 0 {
		s += dimsText(m.Dims)
	}
	return s
}

func (m *ProjectMember) detail() string {
	var s []string
	if m.Host != "" {
		s = append(s, fmt.Sprintf("bit %d of %s", *m.Bit, printable(m.Host)))
	}
	if m.Hidden {
		s = append(s, "hidden")
	}
	return strings.Join(s, ", ")
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *ProjectInspectResult) MarshalTextOutput() (string, error) {
	var b strings.Builder
	line := func(format string, args ...any) {
		b.WriteString(strings.TrimRight(fmt.Sprintf(format, args...), " ") + "\n")
	}
	c := r.Controller
	line("%s: controller %s", printable(r.File), quoteName(c.Name))
	kv(&b, "  ", "processor", orDash(printable(c.Processor))+", firmware "+orDash(printable(c.Revision)))
	kv(&b, "  ", "export of", fmt.Sprintf("%s %s, %s", printable(r.TargetType), quoteName(r.TargetName), extent(r.Complete)))
	kv(&b, "  ", "written by", "Studio 5000 "+orDash(printable(r.SoftwareRevision))+", schema "+printable(r.SchemaRevision))
	kv(&b, "  ", "sha256", r.SHA256)
	kv(&b, "  ", "fingerprint", r.Fingerprint)
	kv(&b, "  ", "left open", fmt.Sprintf("%d unresolved, %d note(s)", r.Unresolved, r.Notes))
	line("Data types (%d):", len(r.Types))
	for i := range r.Types {
		t := &r.Types[i]
		note := ""
		if !t.Recognized {
			note = fmt.Sprintf("  class %s, family %s: no known meaning", quoteName(t.Class), quoteName(t.Family))
		}
		line("  %s%s", printable(t.Name), note)
		for j := range t.Members {
			m := &t.Members[j]
			line("    %-24s %-20s %-10s %s", printable(m.Name), m.typeText(), m.Access, m.detail())
		}
	}
	line("Programs (%d):", len(r.Programs))
	for _, p := range r.Programs {
		line("  %s", printable(p.Name))
	}
	line("Tags (%d):", len(r.Tags))
	for i := range r.Tags {
		t := &r.Tags[i]
		line("  %-32s %-28s %-10s %s", printable(t.Name), t.typeText(), t.Access, t.detail())
	}
	for _, x := range []struct {
		what string
		list []ProjectComponent
	}{{"Add-On Instructions", r.Instructions}, {"Modules", r.Modules}} {
		if len(x.list) == 0 {
			continue
		}
		line("%s (%d), names only:", x.what, len(x.list))
		for _, c := range x.list {
			line("  %s", printable(c.Name))
		}
	}
	excludedText(line, r.Excluded, r.Skipped)
	return b.String(), nil
}

func excludedText(line func(string, ...any), excluded []ProjectExclusion, skipped []ProjectSkipped) {
	if len(excluded) > 0 {
		line("Excluded (%d):", len(excluded))
		for _, x := range excluded {
			line("  %-32s %-18s %s", printable(x.Name), x.Code, printable(x.Message))
		}
	}
	if len(skipped) > 0 {
		s := make([]string, len(skipped))
		for i, x := range skipped {
			s[i] = fmt.Sprintf("%s (%d)", printable(x.Element), x.Count)
		}
		line("Elements not read: %s", strings.Join(s, ", "))
	}
}

// TableHeaders implements format.TableMarshaler.
func (r *ProjectInspectResult) TableHeaders() []string {
	return []string{"KIND", "NAME", "TYPE", "ACCESS", "DETAIL"}
}

// TableRows implements format.TableMarshaler.
func (r *ProjectInspectResult) TableRows() [][]string {
	rows := [][]string{{"project", orDash(printable(r.Controller.Name)), orDash(printable(r.TargetType)), "-", r.Fingerprint}}
	for i := range r.Types {
		t := &r.Types[i]
		rows = append(rows, []string{"type", printable(t.Name), orDash(printable(t.Family)), "-", fmt.Sprintf("%d members", len(t.Members))})
		for j := range t.Members {
			m := &t.Members[j]
			rows = append(rows, []string{"member", printable(t.Name + "." + m.Name), m.typeText(), m.Access, orDash(m.detail())})
		}
	}
	for _, p := range r.Programs {
		rows = append(rows, []string{"program", printable(p.Name), "-", "-", "-"})
	}
	for i := range r.Tags {
		t := &r.Tags[i]
		rows = append(rows, []string{"tag", printable(t.Name), t.typeText(), t.Access, orDash(t.detail())})
	}
	for _, c := range r.Instructions {
		rows = append(rows, []string{"instruction", printable(c.Name), "-", "-", "name only"})
	}
	for _, c := range r.Modules {
		rows = append(rows, []string{"module", printable(c.Name), "-", "-", "name only"})
	}
	for _, x := range r.Excluded {
		rows = append(rows, []string{"excluded", printable(x.Name), "-", "-", x.Code})
	}
	for _, x := range r.Skipped {
		rows = append(rows, []string{"skipped", printable(x.Element), "-", "-", strconv.Itoa(x.Count)})
	}
	return rows
}

// Accepted is what the caller answers for with --accept, and the outcome that gives. It is
// an assumption of the caller and no verified fact: the report beside it keeps everything.
type Accepted struct {
	Accept  []Acceptance `json:"accept"`
	Outcome string       `json:"outcome"`
}

// Acceptance is one --accept: a code, for the declarations of a name or, with "", for all.
type Acceptance struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (a *Accepted) text(outcome string) string {
	if a == nil {
		return ""
	}
	by := make([]string, len(a.Accept))
	for i, x := range a.Accept {
		if by[i] = x.Code; x.Name != "" {
			by[i] += " of " + printable(x.Name)
		}
	}
	return fmt.Sprintf("accepted by the caller, not verified: %s; the exit code is that of %s", strings.Join(by, ", "), orSame(a.Outcome, outcome))
}

func orSame(accepted, outcome string) string {
	if accepted == outcome {
		return "\"" + outcome + "\" all the same"
	}
	return "\"" + accepted + "\""
}

// Outcomes of `project validate`.
const (
	ProjectResolved   = "resolved"
	ProjectUnresolved = "unresolved"
)

// ProjectValidateResult is the result of `project validate` for a valid file.
type ProjectValidateResult struct {
	ProjectSource
	// Outcome is "resolved" or "unresolved". A file that is not valid gives an error.
	Outcome    string             `json:"outcome"`
	Accepted   *Accepted          `json:"accepted,omitempty"`
	Unresolved int                `json:"unresolved"`
	Notes      int                `json:"notes"`
	Problems   []ProjectProblem   `json:"problems"`
	Excluded   []ProjectExclusion `json:"excluded"`
	Skipped    []ProjectSkipped   `json:"skipped"`
}

func (p *ProjectProblem) level() string {
	if p.Unresolved {
		return "unresolved"
	}
	return "note"
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *ProjectValidateResult) MarshalTextOutput() (string, error) {
	var b strings.Builder
	line := func(format string, args ...any) {
		b.WriteString(strings.TrimRight(fmt.Sprintf(format, args...), " ") + "\n")
	}
	line("%s: valid, %s, %s: %d unresolved, %d note(s), %d excluded", printable(r.File), extent(r.Complete), r.Outcome, r.Unresolved, r.Notes, len(r.Excluded))
	if s := r.Accepted.text(r.Outcome); s != "" {
		line("  %s", s)
	}
	for i := range r.Problems {
		p := &r.Problems[i]
		line("  %-10s line %-6d %-22s %s: %s", p.level(), p.Line, p.Code, orDash(printable(p.Name)), printable(p.Message))
	}
	excludedText(line, r.Excluded, r.Skipped)
	return b.String(), nil
}

// TableHeaders implements format.TableMarshaler.
func (r *ProjectValidateResult) TableHeaders() []string {
	return []string{"LEVEL", "LINE", "CODE", "NAME", "MESSAGE"}
}

// TableRows implements format.TableMarshaler.
func (r *ProjectValidateResult) TableRows() [][]string {
	rows := make([][]string, 0, len(r.Problems)+len(r.Excluded))
	for i := range r.Problems {
		p := &r.Problems[i]
		rows = append(rows, []string{p.level(), strconv.Itoa(p.Line), p.Code, orDash(printable(p.Name)), printable(p.Message)})
	}
	for _, x := range r.Excluded {
		rows = append(rows, []string{"excluded", strconv.Itoa(x.Line), x.Code, printable(x.Name), printable(x.Message)})
	}
	return rows
}

// ProjectReason is why a declaration is not compatible.
type ProjectReason struct {
	Outcome string `json:"outcome"`
	Code    string `json:"code"`
	// Member is the member of the data type it is about, omitted when it is about the
	// declaration as a whole.
	Member string `json:"member,omitempty"`
	// Exclusion is the code of the exclusion, for the code "excluded"; else omitted.
	Exclusion string `json:"exclusion,omitempty"`
	// Required and Actual are what the two sides have, "" where one has or tells nothing.
	Required string `json:"required"`
	Actual   string `json:"actual"`
	Message  string `json:"message"`
}

// ProjectName is a declaration by its kind ("controller", "type", "program", "tag") and name.
type ProjectName struct {
	Kind string `json:"kind"`
	// Name is "" for the kind "controller", which is the controller's tag list as a whole.
	Name string `json:"name"`
}

func (n ProjectName) text() string {
	if n.Kind == "controller" {
		return "controller (its tag list)"
	}
	return n.Kind + " " + printable(n.Name)
}

// ProjectDeclaration is the outcome of one declaration.
type ProjectDeclaration struct {
	ProjectName
	Outcome string `json:"outcome"`
	// Reasons are its own. A tag without one that is not compatible has the outcome of a
	// data type in Needs.
	Reasons []ProjectReason `json:"reasons"`
	Needs   []ProjectName   `json:"needs"`
}

// ProjectSummary counts the declarations by outcome.
type ProjectSummary struct {
	Compatible    int `json:"compatible"`
	Incompatible  int `json:"incompatible"`
	Indeterminate int `json:"indeterminate"`
	Excluded      int `json:"excluded"`
}

// ProjectCompareResult is the result of `project compare`.
type ProjectCompareResult struct {
	// Outcome is "compatible", "incompatible", "indeterminate" or "excluded".
	Outcome  string        `json:"outcome"`
	Accepted *Accepted     `json:"accepted,omitempty"`
	Required ProjectSource `json:"required"`
	// Actual is the other project; omitted with --controller.
	Actual *ProjectSource `json:"actual,omitempty"`
	// Controller is the controller of --controller; omitted for two projects.
	Controller   *Messaging           `json:"controller,omitempty"`
	Summary      ProjectSummary       `json:"summary"`
	Declarations []ProjectDeclaration `json:"declarations"`
	Additional   []ProjectName        `json:"additional"`
	DurationMs   float64              `json:"duration_ms"`
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *ProjectCompareResult) MarshalTextOutput() (string, error) {
	var b strings.Builder
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(&b, format+"\n", args...) }
	line("%s: %s", strings.ToUpper(r.Outcome), r.sides())
	s := r.Summary
	line("  %d incompatible, %d indeterminate, %d compatible, %d excluded, %d additional", s.Incompatible, s.Indeterminate, s.Compatible, s.Excluded, len(r.Additional))
	if s := r.Accepted.text(r.Outcome); s != "" {
		line("  %s", s)
	}
	for i := range r.Declarations {
		d := &r.Declarations[i]
		if d.Outcome == "compatible" {
			continue
		}
		line("%-14s %s", d.Outcome, d.text())
		for _, x := range d.Reasons {
			line("  %-14s %-18s %s", x.Outcome, x.Code, printable(x.Message))
		}
		if len(d.Reasons) == 0 {
			line("  by its data type: %s", needsText(d.Needs))
		}
	}
	for _, x := range r.Additional {
		line("%-14s %s", "additional", x.text())
	}
	return b.String(), nil
}

func (r *ProjectCompareResult) sides() string {
	with := ""
	if r.Actual != nil {
		with = printable(r.Actual.File)
	} else if r.Controller != nil {
		with = "the controller " + r.Controller.via()
	}
	return with + " against " + printable(r.Required.File)
}

func needsText(needs []ProjectName) string {
	s := make([]string, len(needs))
	for i, n := range needs {
		s[i] = printable(n.Name)
	}
	return strings.Join(s, ", ")
}

// TableHeaders implements format.TableMarshaler.
func (r *ProjectCompareResult) TableHeaders() []string {
	return []string{"KIND", "NAME", "OUTCOME", "CODE", "MESSAGE"}
}

// TableRows implements format.TableMarshaler: one row per reason, and one for a declaration
// without any.
func (r *ProjectCompareResult) TableRows() [][]string {
	rows := make([][]string, 0, len(r.Declarations)+len(r.Additional))
	for i := range r.Declarations {
		d := &r.Declarations[i]
		name := orDash(printable(d.Name))
		if len(d.Reasons) == 0 {
			why := "-"
			if d.Outcome != "compatible" {
				why = "by its data type: " + needsText(d.Needs)
			}
			rows = append(rows, []string{d.Kind, name, d.Outcome, "-", why})
		}
		for _, x := range d.Reasons {
			rows = append(rows, []string{d.Kind, name, x.Outcome, x.Code, printable(x.Message)})
		}
	}
	for _, x := range r.Additional {
		rows = append(rows, []string{x.Kind, printable(x.Name), "additional", "-", "-"})
	}
	return rows
}

// ProjectGoResult is the result of `generate go --project` with --output.
type ProjectGoResult struct {
	FileResult
	Package string `json:"package"`
	// Project and ProjectSHA256 are the L5X file the code was made from.
	Project       string `json:"project"`
	ProjectSHA256 string `json:"project_sha256"`
	// Fingerprint is the constant of that name in the code: of the tags of --tag, or of all
	// declarations.
	Fingerprint string   `json:"fingerprint"`
	Tags        []string `json:"tags"`
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *ProjectGoResult) MarshalTextOutput() (string, error) {
	s, err := r.FileResult.MarshalTextOutput()
	return s + "\nfingerprint " + r.Fingerprint, err
}

// TableHeaders implements format.TableMarshaler.
func (r *ProjectGoResult) TableHeaders() []string {
	return append(r.FileResult.TableHeaders(), "FINGERPRINT")
}

// TableRows implements format.TableMarshaler.
func (r *ProjectGoResult) TableRows() [][]string {
	return [][]string{append(r.FileResult.TableRows()[0], r.Fingerprint)}
}
