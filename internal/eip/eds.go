// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/token"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/eds"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/number"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// ReadEDS reads and parses an EDS file.
func ReadEDS(ctx context.Context, path string) (*eds.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errs.InvalidInput(errs.CodeInputFileOpenFailed, fmt.Sprintf("cannot open %s: %v", path, err), err)
	}
	defer func() { _ = f.Close() }()
	file, err := eds.Parse(UntilDone(ctx, f))
	if err := errs.Interrupted(ctx); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, errs.InvalidInput(errs.CodeInvalidEDS, fmt.Sprintf("%s: %v", path, err), err)
	}
	return file, nil
}

// maxIssueSection is how much of the name of its section an issue has: a file can have as many
// issues in one section as it has entries, and `eds inspect` has the name whole.
const maxIssueSection = 256

// issuesOf converts validation issues and counts them.
func issuesOf(is []eds.Issue) ([]types.EDSIssue, int, int) {
	out := make([]types.EDSIssue, 0, len(is))
	var nerr, nwarn int
	for _, i := range is {
		if i.Severity == eds.Error {
			nerr++
		} else {
			nwarn++
		}
		out = append(out, types.EDSIssue{Severity: i.Severity.String(), Line: i.Line, Section: format.Shorten(i.Section, maxIssueSection), Message: i.Message})
	}
	return out, nerr, nwarn
}

// EDSValidate runs `eds validate`. It returns the exit code: 0 for a file without
// errors, 3 (invalid input) for a file with errors; the report is written either way.
func EDSValidate(ctx context.Context, path string) (*types.EDSValidateResult, int, error) {
	f, err := ReadEDS(ctx, path)
	if err != nil {
		return nil, 0, err
	}
	issues, nerr, nwarn := issuesOf(eds.Validate(f))
	r := &types.EDSValidateResult{File: path, Valid: nerr == 0, Errors: nerr, Warnings: nwarn, Issues: issues}
	if nerr > 0 {
		return r, errs.ExitInvalidInput, nil
	}
	return r, errs.ExitOK, nil
}

// EDSInspect runs `eds inspect`.
func EDSInspect(ctx context.Context, path string) (*types.EDSInspectResult, error) {
	f, err := ReadEDS(ctx, path)
	if err != nil {
		return nil, err
	}
	_, nerr, nwarn := issuesOf(eds.Validate(f))
	r := &types.EDSInspectResult{File: path, Errors: nerr, Warnings: nwarn, Sections: []string{},
		Params: []types.EDSParam{}, Assemblies: []types.EDSAssembly{}, Connections: []types.EDSConnection{}}
	for _, s := range f.Sections {
		r.Sections = append(r.Sections, s.Name)
	}
	d, err := f.Device()
	if err != nil {
		return nil, edsErr(path, err)
	}
	r.Device = types.EDSDevice{VendorID: d.VendorID, VendorName: d.VendorName, DeviceType: uint16(d.DeviceType), TypeName: d.TypeName,
		ProductCode: d.ProductCode, Revision: d.Revision.String(), ProductName: d.ProductName, Catalog: d.Catalog}
	params, err := f.Params()
	if err != nil {
		return nil, edsErr(path, err)
	}
	for _, p := range params {
		ep := types.EDSParam{Number: p.Number, Name: p.Name, Type: p.Type.String(), Size: p.Size, Units: p.Units, Min: p.Min, Max: p.Max, Default: p.Default, EnumCount: len(p.Enum)}
		if len(p.Path) > 0 {
			ep.Path = p.Path.String()
		}
		r.Params = append(r.Params, ep)
	}
	asms, err := f.Assemblies()
	if err != nil {
		return nil, edsErr(path, err)
	}
	for _, a := range asms {
		in, _ := a.Instance()
		r.Assemblies = append(r.Assemblies, types.EDSAssembly{Number: a.Number, Name: a.Name, Instance: in, Size: a.Size, MemberCount: len(a.Members)})
	}
	conns, err := f.Connections()
	if err != nil {
		return nil, edsErr(path, err)
	}
	for _, c := range conns {
		p := c.PathText
		if len(c.Path) > 0 {
			p = c.Path.String()
		}
		classes := []int{} // numbers in JSON: a []uint8 would be base64
		for _, n := range c.Classes() {
			classes = append(classes, int(n))
		}
		r.Connections = append(r.Connections, types.EDSConnection{Number: c.Number, Name: c.Name, Classes: classes,
			OTRPI: c.OTRPI, TORPI: c.TORPI, OTSize: c.OTSize, TOSize: c.TOSize, Path: p})
	}
	return r, nil
}

func edsErr(path string, err error) error {
	return errs.InvalidInput(errs.CodeInvalidEDS, fmt.Sprintf("%s: %v (run eds validate)", path, err), err)
}

// EDSCodegen runs `eds codegen`: Go source for the device an EDS describes.
func EDSCodegen(ctx context.Context, path string, cfg config.EDSCodegenConfig) ([]byte, error) {
	if err := checkPackage(cfg.Package); err != nil {
		return nil, err
	}
	if sameFile(path, cfg.Output) {
		return nil, invalid(errs.CodeInvalidFlagCombination, "--output %s is the EDS file itself: --force does not replace it", cfg.Output)
	}
	f, err := ReadEDS(ctx, path)
	if err != nil {
		return nil, err
	}
	src, err := eds.GenerateGo(f, eds.GenerateOptions{Package: cfg.Package, Source: commentName(filepath.Base(path))})
	if err != nil {
		return nil, edsErr(path, err)
	}
	return src, nil
}

// commentName returns a file name for the one-line header comment of generated code:
// control characters (C0, DEL, C1), the line and paragraph separators U+2028 and U+2029,
// the byte order mark and octets that are not UTF-8 become "_", so the header stays one
// line of comment whatever the file is called.
func commentName(name string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7F && r <= 0x9F || r == 0x2028 || r == 0x2029 || r == 0xFEFF || r == utf8.RuneError {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(name, string(utf8.RuneError)))
}

// checkPackage refuses what --package cannot be: a name of ASCII letters, digits and "_"
// that Go takes for a package.
func checkPackage(name string) error {
	if !token.IsIdentifier(name) || !validIdent(name) || name == "_" {
		return invalid(errs.CodeInvalidValue, "invalid --package %q: a Go package name", name)
	}
	return nil
}

func validIdent(s string) bool {
	for i, r := range s {
		letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// parseRevision parses major.minor.
func parseRevision(s string) (cip.Revision, error) {
	maj, min, ok := strings.Cut(strings.TrimSpace(s), ".")
	a, err1 := strconv.ParseUint(maj, 10, 7)
	b, err2 := strconv.ParseUint(min, 10, 8)
	if !ok || err1 != nil || err2 != nil || a == 0 {
		return cip.Revision{}, invalid(errs.CodeInvalidValue, "invalid revision %q: major.minor, e.g. 1.1", s)
	}
	return cip.Revision{Major: uint8(a), Minor: uint8(b)}, nil
}

// parseSpecAssembly parses instance:size[:name].
func parseSpecAssembly(s string) (eds.SpecAssembly, error) {
	parts := strings.SplitN(s, ":", 3)
	if len(parts) < 2 {
		return eds.SpecAssembly{}, invalid(errs.CodeInvalidValue, "invalid --assembly %q: instance:size[:name]", s)
	}
	in, err1 := number.Uint(strings.TrimSpace(parts[0]), 32)
	size, err2 := number.Uint(strings.TrimSpace(parts[1]), 16)
	if err1 != nil || err2 != nil || in == 0 {
		return eds.SpecAssembly{}, invalid(errs.CodeInvalidValue, "invalid --assembly %q: instance:size[:name]%s", s, number.Hint(parts[:2]...))
	}
	a := eds.SpecAssembly{Instance: uint32(in), Size: int(size), Name: fmt.Sprintf("Assembly %d", in)}
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		a.Name = strings.TrimSpace(parts[2])
	}
	return a, nil
}

// parseSpecConnection parses config:output:input:output-size:input-size[:rpi[:name]].
func parseSpecConnection(s string) (eds.SpecConnection, error) {
	parts := strings.SplitN(s, ":", 7)
	bad := invalid(errs.CodeInvalidValue, "invalid --connection %q: config:output:input:output-size:input-size[:rpi[:name]]%s", s, number.Hint(parts[:min(5, len(parts))]...))
	if len(parts) < 5 {
		return eds.SpecConnection{}, bad
	}
	var inst [3]uint32
	for i := range inst {
		v, err := number.Uint(strings.TrimSpace(parts[i]), 32)
		if err != nil {
			return eds.SpecConnection{}, bad
		}
		inst[i] = uint32(v & 0xFFFFFFFF)
	}
	var size [2]int
	for i := range size {
		v, err := number.Uint(strings.TrimSpace(parts[3+i]), 16)
		if err != nil {
			return eds.SpecConnection{}, bad
		}
		size[i] = int(v & 0xFFFF)
	}
	if inst[1] == 0 || inst[2] == 0 {
		return eds.SpecConnection{}, bad
	}
	c := eds.SpecConnection{Config: inst[0], Output: inst[1], Input: inst[2], OutputSize: size[0], InputSize: size[1], Name: "Exclusive Owner"}
	if len(parts) > 5 && strings.TrimSpace(parts[5]) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(parts[5]))
		if err != nil || d <= 0 {
			return eds.SpecConnection{}, bad
		}
		c.RPI = d
	}
	if len(parts) > 6 && strings.TrimSpace(parts[6]) != "" {
		c.Name = strings.TrimSpace(parts[6])
	}
	return c, nil
}

// parseDate parses --date.
func parseDate(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t, nil
		}
	}
	return time.Time{}, invalid(errs.CodeInvalidValue, "invalid --date %q: YYYY-MM-DD or RFC 3339", s)
}

// CheckEDSGenerate validates `eds generate` and returns the spec without the identity of
// --from-device.
func CheckEDSGenerate(cfg config.EDSGenerateConfig) (eds.Spec, error) {
	var spec eds.Spec
	var err error
	if spec.Date, err = parseDate(cfg.Date); err != nil {
		return spec, err
	}
	if cfg.FromDevice == "" {
		if cfg.ProductName == "" || cfg.VendorID == 0 {
			return spec, invalid(errs.CodeInvalidInput, "give --from-device, or the identity: --vendor-id and --product-name at least")
		}
		rev, err := parseRevision(cfg.Revision)
		if err != nil {
			return spec, err
		}
		spec.Identity = cip.Identity{VendorID: cfg.VendorID, DeviceType: cip.DeviceType(cfg.DeviceType), ProductCode: cfg.ProductCode, Revision: rev, ProductName: cfg.ProductName}
	}
	for _, a := range cfg.Assemblies {
		sa, err := parseSpecAssembly(a)
		if err != nil {
			return spec, err
		}
		spec.Assemblies = append(spec.Assemblies, sa)
	}
	for _, c := range cfg.Connections {
		sc, err := parseSpecConnection(c)
		if err != nil {
			return spec, err
		}
		spec.Connections = append(spec.Connections, sc)
	}
	spec.VendorName, spec.Description = cfg.VendorName, cfg.Description
	// An EDS string is one quoted line: a control character (a newline
	// above all) would end it and leave a file that does not parse.
	for _, t := range []struct{ what, s string }{
		{"--product-name", spec.Identity.ProductName}, {"--vendor-name", spec.VendorName}, {"--description", spec.Description},
	} {
		if err := checkText(t.what, t.s); err != nil {
			return spec, err
		}
	}
	for _, a := range spec.Assemblies {
		if err := checkText("--assembly name", a.Name); err != nil {
			return spec, err
		}
	}
	for _, c := range spec.Connections {
		if err := checkText("--connection name", c.Name); err != nil {
			return spec, err
		}
	}
	return spec, nil
}

// checkText refuses a text with control characters for an EDS string.
func checkText(what, s string) error {
	if strings.ContainsFunc(s, unicode.IsControl) {
		return invalid(errs.CodeInvalidValue, "%s %q has a control character: an EDS string is one line", what, s)
	}
	return nil
}

// EDSGenerate runs `eds generate`: an EDS for a device, from its identity (read from the
// device or given by flags) and the assemblies and connections of the flags.
func (e Env) EDSGenerate(ctx context.Context, cfg config.EDSGenerateConfig) ([]byte, error) {
	spec, err := CheckEDSGenerate(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.FromDevice != "" {
		s, err := e.Open(ctx, cfg.FromDevice, config.MessagingConfig{})
		if err != nil {
			return nil, err
		}
		id, err := s.Client.Identity(ctx)
		s.Close()
		if err != nil {
			return nil, WrapError(err)
		}
		if strings.ContainsFunc(id.ProductName, unicode.IsControl) {
			return nil, errs.New(errs.KindProtocol, errs.CodeProtocolViolation, fmt.Sprintf("the device's product name %q has a control character, which an EDS string cannot hold", id.ProductName), nil)
		}
		spec.Identity = id
	}
	if spec.VendorName == "" {
		spec.VendorName = cip.VendorName(spec.Identity.VendorID)
	}
	f, err := eds.Build(spec)
	if err != nil {
		return nil, invalid(errs.CodeInvalidInput, "cannot build the EDS: %v", err)
	}
	return []byte(f.Format()), nil
}

// WriteOutput writes what write gives to path ("" or "-" is stdout, which the caller handles)
// and returns the result; an existing file is not replaced without force.
func WriteOutput(path, kind string, write func(io.Writer) error, force bool) (*types.FileResult, error) {
	r := &types.FileResult{Kind: kind, Output: path}
	var sum hash.Hash
	err := writeFile(path, func(w io.Writer) error {
		sum = sha256.New() // it can be written twice: see writeFile
		n := &counter{}
		err := write(io.MultiWriter(w, sum, n))
		r.Bytes = n.n
		return err
	}, force)
	if err != nil {
		return nil, err
	}
	r.SHA256 = hex.EncodeToString(sum.Sum(nil))
	return r, nil
}

type counter struct{ n int }

func (c *counter) Write(p []byte) (int, error) {
	c.n += len(p)
	return len(p), nil
}
