// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/otfabric/go-ethernetip/l5x"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/logixproject"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// ReadProject reads an L5X file. It is read in full, up to the limits of the l5x package,
// before anything else happens.
func ReadProject(ctx context.Context, path string) (*l5x.Project, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errs.InvalidInput(errs.CodeInputFileOpenFailed, fmt.Sprintf("cannot open %s: %v", path, err), err)
	}
	defer func() { _ = f.Close() }()
	p, err := l5x.Parse(UntilDone(ctx, f))
	if err := errs.Interrupted(ctx); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, projectErr(path, err)
	}
	return p, nil
}

// projectErr classifies an error of package l5x, with the place it has.
func projectErr(path string, err error) error {
	code := ""
	switch {
	case errors.Is(err, l5x.ErrSyntax), errors.Is(err, l5x.ErrInvalid):
		code = errs.CodeInvalidL5X
	case errors.Is(err, l5x.ErrUnsupported):
		code = errs.CodeUnsupportedL5X
	case errors.Is(err, l5x.ErrLimit):
		code = errs.CodeL5XLimit
	case errors.Is(err, l5x.ErrNotFound), errors.Is(err, logixproject.ErrNoSelection):
		code = errs.CodeTagNotDeclared
	case errors.Is(err, l5x.ErrUnresolved):
		code = errs.CodeTagNotDescribed
	default:
		// The file was opened and cannot be read: a directory, a failing disk.
		return errs.InvalidInput(errs.CodeInputFileOpenFailed, fmt.Sprintf("cannot read %s: %v", path, err), err)
	}
	e := errs.InvalidInput(code, fmt.Sprintf("%s: %v", path, err), err)
	if le, ok := errors.AsType[*l5x.Error](err); ok {
		e.Line, e.Where = le.Line, le.Where
	}
	return e
}

// ProjectSourceOf names a project in a report.
func ProjectSourceOf(path string, p *l5x.Project) types.ProjectSource { return projectSource(path, p) }

func projectSource(path string, p *l5x.Project) types.ProjectSource {
	return types.ProjectSource{File: path, SHA256: p.Source.SHA256, Fingerprint: logixproject.Fingerprint(p), Complete: p.Complete()}
}

// ProjectProblemCodes are the codes --accept of `project validate` takes: those of the
// library that leave a declaration open.
func ProjectProblemCodes() []string {
	var out []string
	for _, c := range l5x.ProblemCodes() {
		if c.Unresolved {
			out = append(out, c.Code)
		}
	}
	return out
}

// ProjectReasonCodes are the codes --accept of `project compare` takes.
func ProjectReasonCodes() []string { return logixproject.ReasonCodes() }

// parseAccept parses the values of --accept, "code" or "code=name". A code that does not
// exist is refused: it would be without effect and without a word.
func parseAccept(values, known []string) ([]types.Acceptance, error) {
	out := make([]types.Acceptance, 0, len(values))
	for _, v := range values {
		code, name, named := strings.Cut(v, "=")
		if !slices.Contains(known, code) {
			return nil, invalid(errs.CodeInvalidValue, "invalid --accept %q: expected <code> or <code>=<name>, with a code of %s", v, strings.Join(known, ", "))
		}
		if named && name == "" {
			return nil, invalid(errs.CodeInvalidValue, "invalid --accept %q: no name after the =", v)
		}
		out = append(out, types.Acceptance{Code: code, Name: name})
	}
	return out, nil
}

// CheckProjectValidate validates the flags of `project validate`.
func CheckProjectValidate(cfg config.ProjectValidateConfig) error {
	_, err := parseAccept(cfg.Accept, ProjectProblemCodes())
	return err
}

// ProjectValidate runs `project validate`. A file that is not valid is an error.
func ProjectValidate(ctx context.Context, path string, cfg config.ProjectValidateConfig) (*types.ProjectValidateResult, error) {
	accept, err := parseAccept(cfg.Accept, ProjectProblemCodes())
	if err != nil {
		return nil, err
	}
	p, err := ReadProject(ctx, path)
	if err != nil {
		return nil, err
	}
	r := &types.ProjectValidateResult{ProjectSource: projectSource(path, p), Outcome: types.ProjectResolved,
		Problems: projectProblems(p), Excluded: projectExcluded(p), Skipped: projectSkipped(p)}
	left := 0
	for _, x := range r.Problems.All() {
		switch {
		case !x.Unresolved:
			r.Notes++
			continue
		case !slices.ContainsFunc(accept, func(a types.Acceptance) bool { return acceptsProblem(a, &x) }):
			left++
		}
		r.Unresolved++
		r.Outcome = types.ProjectUnresolved
	}
	if len(accept) > 0 {
		r.Accepted = &types.Accepted{Accept: accept, Outcome: types.ProjectResolved}
		if left > 0 {
			r.Accepted.Outcome = types.ProjectUnresolved
		}
	}
	return r, nil
}

// acceptsProblem reports whether a is for the problem p: by its code, and by the name of the
// data type that is not described, or else of the declaration.
func acceptsProblem(a types.Acceptance, p *types.ProjectProblem) bool {
	name := p.Name
	if p.Type != "" {
		name = p.Type
	}
	return a.Code == p.Code && (a.Name == "" || strings.EqualFold(a.Name, name))
}

// ValidateExit is the exit code of `project validate`: 1 when a declaration is left open
// that the caller did not accept.
func ValidateExit(v any) int {
	r, ok := v.(*types.ProjectValidateResult)
	if ok && decided(r.Outcome, r.Accepted) == types.ProjectResolved {
		return errs.ExitOK
	}
	return errs.ExitFindings
}

// decided is the outcome the exit code is made of.
func decided(outcome string, a *types.Accepted) string {
	if a != nil {
		return a.Outcome
	}
	return outcome
}

func projectProblems(p *l5x.Project) format.Items[types.ProjectProblem] {
	return format.Items[types.ProjectProblem]{Len: len(p.Problems), At: func(i int) types.ProjectProblem {
		x := &p.Problems[i]
		return types.ProjectProblem{Unresolved: x.Unresolved(), Severity: x.Severity.String(),
			Code: x.Code, Name: x.Where, Type: x.Type, Message: x.Msg, Line: x.Line}
	}}
}

func projectExcluded(p *l5x.Project) format.Items[types.ProjectExclusion] {
	return format.Items[types.ProjectExclusion]{Len: len(p.Excluded), At: func(i int) types.ProjectExclusion {
		x := &p.Excluded[i]
		return types.ProjectExclusion{Name: x.Name, Code: x.Code, Message: x.Reason, Line: x.Line}
	}}
}

func projectSkipped(p *l5x.Project) []types.ProjectSkipped {
	out := make([]types.ProjectSkipped, 0, len(p.Skipped))
	for _, x := range p.Skipped {
		out = append(out, types.ProjectSkipped{Element: x.Element, Count: x.Count})
	}
	return out
}

// accessName writes an external access as the adapter model does.
func accessName(a l5x.Access) string {
	switch a {
	case l5x.AccessReadWrite:
		return "read-write"
	case l5x.AccessReadOnly:
		return "read-only"
	case l5x.AccessNone:
		return "none"
	default:
		return "unknown"
	}
}

// ints is dims, never nil: an empty array in JSON.
func ints(dims []int) []int { return append([]int{}, dims...) }

// ProjectInspect runs `project inspect`.
func ProjectInspect(ctx context.Context, path string) (*types.ProjectInspectResult, error) {
	p, err := ReadProject(ctx, path)
	if err != nil {
		return nil, err
	}
	r := &types.ProjectInspectResult{
		ProjectSource: projectSource(path, p), Size: p.Source.Size,
		SchemaRevision: p.SchemaRevision, SoftwareRevision: p.SoftwareRevision, TargetType: p.TargetType, TargetName: p.TargetName,
		ContainsContext: p.ContainsContext.String(),
		Controller: types.ProjectController{Name: p.Controller.Name, Processor: p.Controller.Processor,
			Revision: p.Controller.Revision, Description: p.Controller.Description},
		Types:        format.Items[types.ProjectType]{Len: len(p.Types), At: func(i int) types.ProjectType { return projectType(&p.Types[i]) }},
		Programs:     make([]types.ProjectProgram, 0, len(p.Programs)),
		Instructions: components(p.Instructions), Modules: components(p.Modules), Excluded: projectExcluded(p), Skipped: projectSkipped(p),
	}
	first := make([]int, 0, len(p.Programs)) // of each program, the place of its first tag in the list
	n := len(p.Tags)
	for i := range p.Programs {
		pr := &p.Programs[i]
		r.Programs = append(r.Programs, types.ProjectProgram{Name: pr.Name, Description: pr.Description, Context: pr.Use == l5x.UseContext})
		first = append(first, n)
		n += len(pr.Tags)
	}
	r.Tags = format.Items[types.ProjectTag]{Len: n, At: func(i int) types.ProjectTag {
		if i < len(p.Tags) {
			return projectTag(p, "", &p.Tags[i])
		}
		at := sort.SearchInts(first, i+1) - 1 // the last one that begins at i or before, which has it
		pr := &p.Programs[at]
		return projectTag(p, pr.Name, &pr.Tags[i-first[at]])
	}}
	for i := range p.Problems {
		if p.Problems[i].Unresolved() {
			r.Unresolved++
		} else {
			r.Notes++
		}
	}
	return r, nil
}

func components(cs []l5x.Component) []types.ProjectComponent {
	out := make([]types.ProjectComponent, 0, len(cs))
	for _, c := range cs {
		out = append(out, types.ProjectComponent{Name: c.Name, Encoded: c.Encoded})
	}
	return out
}

func projectType(t *l5x.DataType) types.ProjectType {
	out := types.ProjectType{Name: t.Name, Description: t.Description, Family: t.Family, Class: t.Class, Recognized: t.Recognized(),
		Context: t.Use == l5x.UseContext, Members: make([]types.ProjectMember, 0, len(t.Members))}
	for i := range t.Members {
		m := &t.Members[i]
		pm := types.ProjectMember{Name: m.Name, Type: m.Type, Dims: []int{}, Access: accessName(m.Access), Hidden: m.Hidden, Host: m.Host}
		if m.Dimension > 0 {
			pm.Dims = []int{m.Dimension}
		}
		if m.Host != "" {
			pm.Bit = &m.Bit
		}
		out.Members = append(out.Members, pm)
	}
	return out
}

func projectTag(p *l5x.Project, program string, t *l5x.Tag) types.ProjectTag {
	name := t.Name
	if program != "" {
		name = "Program:" + program + "." + t.Name
	}
	out := types.ProjectTag{Name: name, Program: program, Description: t.Description, Kind: strings.ToLower(t.Kind.String()), Type: t.Type, Dims: ints(t.Dims),
		Usage: string(t.Usage), Access: accessName(t.Access), EffectiveAccess: accessName(l5x.AccessUnknown), WholeAccess: accessName(l5x.AccessUnknown),
		Constant: t.Constant.String(), AliasFor: t.AliasFor, Context: t.Use == l5x.UseContext}
	// What the file does not describe has no more than an unknown access.
	if ref, err := p.Lookup(program, t.Name); err == nil {
		out.EffectiveAccess, out.WholeAccess, out.Constant = accessName(ref.Access), accessName(ref.Whole), ref.Constant.String()
		if t.Kind == l5x.TagAlias {
			out.Target = &types.ProjectTarget{Name: ref.Name(), Type: ref.Type, Dims: ints(ref.Dims)}
		}
	}
	return out
}

// CheckProjectCompare validates `project compare`: one other project, or a controller.
func CheckProjectCompare(args []string, cfg config.ProjectCompareConfig, routed bool) error {
	switch controller := strings.TrimSpace(cfg.Controller) != ""; {
	case controller && len(args) > 1:
		return invalid(errs.CodeInvalidFlagCombination, "compare with %q or with --controller, not with both", args[1])
	case !controller && len(args) < 2:
		return errs.New(errs.KindUsage, errs.CodeInvalidInput, "nothing to compare with: give a second L5X file, or --controller <host[:port]>", nil)
	case !controller && routed:
		return invalid(errs.CodeInvalidFlagCombination, "--route and --connected need --controller")
	}
	_, err := parseAccept(cfg.Accept, ProjectReasonCodes())
	return err
}

// ProjectCompare runs `project compare`. It writes nothing to a controller.
func (e Env) ProjectCompare(ctx context.Context, args []string, cfg config.ProjectCompareConfig) (*types.ProjectCompareResult, error) {
	accept, err := parseAccept(cfg.Accept, ProjectReasonCodes())
	if err != nil {
		return nil, err
	}
	required, err := ReadProject(ctx, args[0])
	if err != nil {
		return nil, err
	}
	r := &types.ProjectCompareResult{Required: projectSource(args[0], required)}
	start := time.Now()
	var report *logixproject.Report
	if len(args) > 1 {
		actual, err := ReadProject(ctx, args[1])
		if err != nil {
			return nil, err
		}
		src := projectSource(args[1], actual)
		r.Actual = &src
		report = logixproject.Compare(required, actual)
	} else {
		s, lc, err := e.openLogix(ctx, strings.TrimSpace(cfg.Controller), cfg.MessagingConfig, logix.WithExternalAccess())
		if err != nil {
			return nil, err
		}
		defer s.Close()
		m := messaging(s, cfg.MessagingConfig)
		r.Controller = &m
		if report, err = logixproject.CompareController(ctx, lc, required); err != nil {
			return nil, WrapError(err)
		}
	}
	r.DurationMs = ms(time.Since(start))
	r.Outcome = report.Outcome.String()
	if len(accept) > 0 {
		by := make([]logixproject.Acceptance, len(accept))
		for i, a := range accept {
			by[i] = logixproject.Acceptance{Code: a.Code, Name: a.Name}
		}
		r.Accepted = &types.Accepted{Accept: accept, Outcome: report.OutcomeAccepting(by...).String()}
	}
	r.Declarations, r.Summary = projectDeclarations(report)
	r.Additional = make([]types.ProjectName, 0, len(report.Additional))
	for _, x := range report.Additional {
		r.Additional = append(r.Additional, types.ProjectName{Kind: string(x.Kind), Name: x.Name})
	}
	return r, nil
}

func projectDeclarations(report *logixproject.Report) (format.Items[types.ProjectDeclaration], types.ProjectSummary) {
	var sum types.ProjectSummary
	for i := range report.Declarations {
		switch report.Declarations[i].Outcome {
		case logixproject.Compatible:
			sum.Compatible++
		case logixproject.Incompatible:
			sum.Incompatible++
		case logixproject.Excluded:
			sum.Excluded++
		default:
			sum.Indeterminate++
		}
	}
	return format.Items[types.ProjectDeclaration]{Len: len(report.Declarations), At: func(i int) types.ProjectDeclaration {
		d := report.Declarations[i]
		x := types.ProjectDeclaration{ProjectName: types.ProjectName{Kind: string(d.Kind), Name: d.Name}, Outcome: d.Outcome.String(),
			Reasons: make([]types.ProjectReason, 0, len(d.Reasons)), Needs: make([]types.ProjectName, 0, len(d.Needs))}
		for i := range d.Reasons {
			x.Reasons = append(x.Reasons, projectReason(&d.Reasons[i]))
		}
		for _, n := range d.Needs {
			x.Needs = append(x.Needs, types.ProjectName{Kind: string(n.Kind), Name: n.Name})
		}
		return x
	}}, sum
}

// projectReason takes over a reason, with an access in the words of the other commands. A type
// stands at every tag that has it, and the name of one of a controller can have any length.
func projectReason(w *logixproject.Reason) types.ProjectReason {
	out := types.ProjectReason{Outcome: w.Outcome.String(), Code: w.Code, Member: w.Member, Exclusion: w.Exclusion,
		Required: format.Shorten(w.Required, maxTypeName), Actual: format.Shorten(w.Actual, maxTypeName), Message: w.Msg}
	if w.Code == logixproject.CodeAccess || w.Code == logixproject.CodeEffectiveAccess || w.Code == logixproject.CodeMemberAccess {
		out.Required, out.Actual = accessWord(w.Required), accessWord(w.Actual)
	}
	return out
}

// accessWord is accessName for an access in the words of the library; "" stays "".
func accessWord(s string) string {
	for _, a := range []l5x.Access{l5x.AccessUnknown, l5x.AccessNone, l5x.AccessReadOnly, l5x.AccessReadWrite} {
		if s == a.String() {
			return accessName(a)
		}
	}
	return s
}

// CompareExit is the exit code of `project compare`: 0 only for what is compatible. All
// else is a finding: a difference, what cannot be verified, and a project of which nothing
// was compared because all of it is excluded.
func CompareExit(v any) int {
	r, ok := v.(*types.ProjectCompareResult)
	if ok && decided(r.Outcome, r.Accepted) == logixproject.Compatible.String() {
		return errs.ExitOK
	}
	return errs.ExitFindings
}

// ProjectGo runs `generate go --project`: Go source for the data types and tags of a
// project, and the result that --output writes about it.
func ProjectGo(ctx context.Context, cfg config.GenerateGoConfig) ([]byte, *types.ProjectGoResult, error) {
	if err := checkPackage(cfg.Package); err != nil {
		return nil, nil, err
	}
	if sameFile(cfg.Project, cfg.Output) {
		return nil, nil, invalid(errs.CodeInvalidFlagCombination, "--output %s is the project itself: --force does not replace it", cfg.Output)
	}
	p, err := ReadProject(ctx, cfg.Project)
	if err != nil {
		return nil, nil, err
	}
	src, err := logixproject.GenerateGo(p, logixproject.GenerateOptions{Package: cfg.Package, Source: commentName(filepath.Base(cfg.Project)), Tags: cfg.Tags})
	if err != nil {
		return nil, nil, selectionErr(cfg.Project, err)
	}
	r := &types.ProjectGoResult{Package: cfg.Package, Project: cfg.Project, ProjectSHA256: p.Source.SHA256,
		Fingerprint: logixproject.Fingerprint(p), Tags: append([]string{}, cfg.Tags...)}
	if len(cfg.Tags) > 0 {
		if r.Fingerprint, err = logixproject.FingerprintSelection(p, cfg.Tags); err != nil {
			return nil, nil, selectionErr(cfg.Project, err)
		}
	}
	return src, r, nil
}

// sameFile reports whether two paths lead to one file, by whatever name or link.
func sameFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// selectionErr classifies an error of a selection of tags. Any other error of the generator
// is not the user's.
func selectionErr(path string, err error) error {
	if errors.Is(err, l5x.ErrNotFound) || errors.Is(err, l5x.ErrUnresolved) || errors.Is(err, logixproject.ErrNoSelection) {
		return projectErr(path, err)
	}
	if errors.Is(err, logixproject.ErrTooLarge) {
		return errs.InvalidInput(errs.CodeL5XLimit, fmt.Sprintf("%s: %s: name the tags that you need with --tag", path, strings.TrimPrefix(err.Error(), "logixproject: ")), err)
	}
	return errs.Internal(err)
}
