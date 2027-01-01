// SPDX-License-Identifier: MIT

// Package adapter runs the simulated EtherNet/IP adapter of `ethernetipctl adapter`: a
// go-ethernetip server built from a model (YAML or JSON) or from flags.
package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/server"
	"gopkg.in/yaml.v3"

	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/number"
)

// Model describes a simulated adapter.
type Model struct {
	Identity   Identity   `json:"identity" yaml:"identity"`
	Assemblies []Assembly `json:"assemblies" yaml:"assemblies"`
	// Echo copies the data written to an output assembly into an input assembly.
	Echo  []Echo `json:"echo,omitempty" yaml:"echo,omitempty"`
	Logix *Logix `json:"logix,omitempty" yaml:"logix,omitempty"`
}

// Identity is the identity the adapter reports.
type Identity struct {
	VendorID     uint16 `json:"vendor_id" yaml:"vendor_id"`
	DeviceType   uint16 `json:"device_type" yaml:"device_type"`
	ProductCode  uint16 `json:"product_code" yaml:"product_code"`
	Revision     string `json:"revision" yaml:"revision"`
	SerialNumber uint32 `json:"serial_number" yaml:"serial_number"`
	ProductName  string `json:"product_name" yaml:"product_name"`
}

// Assembly is an assembly instance.
type Assembly struct {
	Instance uint32 `json:"instance" yaml:"instance"`
	// Kind is input, output, config, input-only or listen-only.
	Kind string `json:"kind" yaml:"kind"`
	Size int    `json:"size" yaml:"size"`
	// Data is the initial data as hex; zeros when empty.
	Data string `json:"data,omitempty" yaml:"data,omitempty"`
}

// Echo copies output assembly Output into input assembly Input.
type Echo struct {
	Output uint32 `json:"output" yaml:"output"`
	Input  uint32 `json:"input" yaml:"input"`
}

// Logix is an emulated Logix tag database (Rockwell, vendor specific).
type Logix struct {
	ProgramName string     `json:"program_name,omitempty" yaml:"program_name,omitempty"`
	Templates   []Template `json:"templates,omitempty" yaml:"templates,omitempty"`
	Tags        []Tag      `json:"tags" yaml:"tags"`
	// AccessStatus is the general status a read or write refused by a tag's Access is
	// answered with; 0 means 0x0F (privilege violation). Which status a Logix
	// controller answers for a tag's External Access is not taken from a recording.
	AccessStatus uint8 `json:"access_status,omitempty" yaml:"access_status,omitempty"`
}

// Template is a structure (UDT) definition.
type Template struct {
	ID      uint16   `json:"id" yaml:"id"`
	Name    string   `json:"name" yaml:"name"`
	Handle  uint16   `json:"handle" yaml:"handle"`
	Size    uint32   `json:"size" yaml:"size"`
	Members []Member `json:"members" yaml:"members"`
}

// Member is a member of a template: an atomic type, STRING, or the template ID of a
// structure in Template.
type Member struct {
	Name     string `json:"name" yaml:"name"`
	Type     string `json:"type" yaml:"type"`
	Template uint16 `json:"template,omitempty" yaml:"template,omitempty"`
	// Array is the array length of an array member; Bit the bit of a BOOL member in the
	// octet at Offset.
	Array  uint16 `json:"array,omitempty" yaml:"array,omitempty"`
	Bit    uint16 `json:"bit,omitempty" yaml:"bit,omitempty"`
	Offset uint32 `json:"offset" yaml:"offset"`
}

// Tag is a tag of the database.
type Tag struct {
	Name string `json:"name" yaml:"name"`
	// Type is an atomic type (DINT, REAL, ...), STRING, or "struct" with Template.
	Type     string `json:"type" yaml:"type"`
	Template uint16 `json:"template,omitempty" yaml:"template,omitempty"`
	Dims     []int  `json:"dims,omitempty" yaml:"dims,omitempty"`
	// Value is the initial value: one value per element, comma-separated (one text for a
	// STRING).
	Value string `json:"value,omitempty" yaml:"value,omitempty"`
	// Access is what originators may do with the tag: "read-write" (the default),
	// "read-only" (writes refused) or "none" (reads and writes refused), as Logix's
	// External Access. The tag list names the tag either way.
	Access string `json:"access,omitempty" yaml:"access,omitempty"`
}

// Tag access, as Tag.Access gives it.
const (
	accessReadWrite = "read-write"
	accessReadOnly  = "read-only"
	accessNone      = "none"
)

// DefaultAccessStatus answers a read or write a tag's access refuses: privilege violation.
const DefaultAccessStatus = cip.GeneralStatus(0x0F)

// accessOf returns the access of t: read-write, read-only or none.
func accessOf(t Tag) (string, error) {
	switch a := strings.ToLower(strings.TrimSpace(t.Access)); a {
	case "", accessReadWrite:
		return accessReadWrite, nil
	case accessReadOnly, accessNone:
		return a, nil
	default:
		return "", fmt.Errorf("tag %s: access %q: read-write, read-only or none", t.Name, t.Access)
	}
}

// Refused reports a read ("read") or write ("write") of a tag its access refused.
type Refused func(service, tag string, status cip.GeneralStatus)

// installAccess makes ts refuse what the tags' access does not allow, reporting each
// refusal to refused. Tags are matched by name without regard to case, as Logix does.
// The model's check has refused an access that does not parse; such a tag is not
// restricted here.
func (l *Logix) installAccess(ts *logix.TagServer, refused Refused) {
	access := map[string]string{}
	for _, t := range l.Tags {
		if a, err := accessOf(t); err == nil && a != accessReadWrite {
			access[strings.ToLower(t.Name)] = a
		}
	}
	if len(access) == 0 {
		return
	}
	status := DefaultAccessStatus
	if l.AccessStatus != 0 {
		status = cip.GeneralStatus(l.AccessStatus)
	}
	ts.CheckRead(func(name string) cip.GeneralStatus {
		if access[strings.ToLower(name)] == accessNone {
			refused("read", name, status)
			return status
		}
		return cip.StatusSuccess
	})
	ts.CheckWrite(func(_ context.Context, name string, _ logix.Value) cip.GeneralStatus {
		if access[strings.ToLower(name)] != "" {
			refused("write", name, status)
			return status
		}
		return cip.StatusSuccess
	})
}

// DefaultIdentity is the identity of an adapter without one.
var DefaultIdentity = Identity{VendorID: 0xFFFF, DeviceType: uint16(cip.DeviceTypeCommunicationsAdapter), ProductCode: 1, Revision: "1.1", SerialNumber: 1, ProductName: "ethernetipctl adapter"}

// DefaultAssemblies are the assemblies of an adapter without any: input 100 and output 150
// of 32 octets, configuration 151 of 10, and the heartbeat points 152 (input-only) and 153
// (listen-only), after OpENer's sample application.
var DefaultAssemblies = []Assembly{
	{Instance: 100, Kind: "input", Size: 32},
	{Instance: 150, Kind: "output", Size: 32},
	{Instance: 151, Kind: "config", Size: 10},
	{Instance: 152, Kind: "input-only"},
	{Instance: 153, Kind: "listen-only"},
}

// DemoLogix is the tag database of --logix.
func DemoLogix() *Logix {
	return &Logix{
		ProgramName: "OTFabric",
		Templates: []Template{{
			ID: 0x123, Name: "Motor", Handle: 0xBEEF, Size: 112,
			Members: []Member{
				{Name: "Speed", Type: "REAL", Offset: 0},
				{Name: "Count", Type: "DINT", Array: 4, Offset: 4},
				{Name: "ZZZZZZZZZZMotor0", Type: "SINT", Offset: 20},
				{Name: "Running", Type: "BOOL", Bit: 0, Offset: 20},
				{Name: "Name", Type: "STRING", Offset: 24},
			},
		}},
		Tags: []Tag{
			{Name: "Count", Type: "DINT", Value: "42"},
			{Name: "Speed", Type: "REAL", Value: "1.5"},
			{Name: "Flags", Type: "DINT"},
			{Name: "Values", Type: "INT", Dims: []int{10}, Value: "0,1,2,3,4,5,6,7,8,9"},
			{Name: "Name", Type: "STRING", Value: "line 1"},
			{Name: "Motors", Type: "struct", Template: 0x123, Dims: []int{2}},
			{Name: "Program:Main.Local", Type: "SINT", Value: "7"},
		},
	}
}

// MaxModelSize is the largest model file Load reads.
const MaxModelSize = 16 << 20

// The bounds of what a file says, which are looked at before it is decoded: a value takes the
// decoder some hundred octets of memory, and two in the file.
const (
	// maxParts bounds its values, by the characters that separate them.
	maxParts = 1 << 18
	// maxNodes bounds the same values as the YAML parser has them, with each alias written out.
	maxNodes = 2*maxParts + 2
	// maxKeys bounds the keys of one mapping. The YAML decoder compares each with each, before it
	// looks at their names. No mapping of a model or scenario has half as many.
	maxKeys = 64
)

// Load reads a model file: YAML, or JSON for a .json file. The end of ctx ends it.
func Load(ctx context.Context, path string) (*Model, error) {
	m := &Model{}
	if err := decodeFile(ctx, path, m); err != nil {
		return nil, err
	}
	return m, nil
}

// decodeFile reads a YAML file, or a JSON file by its .json extension, into v. A field
// that v does not have is an error.
func decodeFile(ctx context.Context, path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	// A model is a few kilobytes; a larger file (or a device such as
	// /dev/zero) is refused rather than read into memory.
	data, err := io.ReadAll(untilDone{ctx, io.LimitReader(f, MaxModelSize+1)})
	if err != nil {
		return err
	}
	if len(data) > MaxModelSize {
		return fmt.Errorf("%s: model file larger than %d octets", path, MaxModelSize)
	}
	switch in := (untilDone{ctx, bytes.NewReader(data)}); {
	case parts(data) > maxParts:
		err = fmt.Errorf("more than %d values: counted by the , : ? [ { - and # in the file", maxParts)
	case strings.EqualFold(filepath.Ext(path), ".json"):
		err = decodeJSON(in, v)
	default:
		if err = checkYAML(in); err == nil {
			dec := yaml.NewDecoder(untilDone{ctx, bytes.NewReader(data)})
			dec.KnownFields(true)
			err = dec.Decode(v)
		}
	}
	if err == nil && textSize(reflect.ValueOf(v)) > MaxModelSize {
		err = fmt.Errorf("with each alias written out, the file is larger than %d octets", MaxModelSize)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, shown(err))
	}
	return nil
}

// What an error of a file shows: the YAML decoder has one for each value that does not fit, with
// the value in it.
const (
	maxShown     = 10
	maxShownText = 256
)

// shown is err with at most maxShown errors of the YAML decoder, and says how many more there are.
func shown(err error) error {
	te, ok := errors.AsType[*yaml.TypeError](err)
	if !ok {
		return err
	}
	out := &yaml.TypeError{Errors: slices.Clone(te.Errors[:min(len(te.Errors), maxShown)])}
	for i, s := range out.Errors {
		out.Errors[i] = format.Shorten(s, maxShownText)
	}
	if n := len(te.Errors) - maxShown; n > 0 {
		out.Errors = append(out.Errors, fmt.Sprintf("and %d more", n))
	}
	return out
}

// untilDone is a reader that ctx ends.
type untilDone struct {
	ctx context.Context //nolint:containedctx // it is that of reading one file
	r   io.Reader
}

func (u untilDone) Read(p []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.r.Read(p[:min(len(p), 64<<10)])
}

// parts counts the characters that begin a value in YAML or JSON, wherever they are: there are
// twice as many nodes at most. A - before a digit, a letter or a point is a sign, or part of a word.
// A # counts because the parser keeps comments too.
func parts(data []byte) int {
	n := 0
	for i, c := range data {
		switch c {
		case ',', ':', '?', '[', '{', '#':
			n++
		case '-':
			if i+1 == len(data) || !strings.ContainsRune(signed, rune(data[i+1])) {
				n++
			}
		default:
		}
	}
	return n
}

// signed is what follows a - that begins no value.
const signed = ".0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var errSecond = errors.New("something follows the first document: a file holds one")

// decodeJSON decodes the one document of a file into v.
func decodeJSON(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errSecond
	}
	return nil
}

// checkYAML parses a file, without a look at what it means: one document, and no more of it than
// the decoder takes in a short time. A second document would be left out without a word, and the
// adapter would serve half of what the file says.
func checkYAML(r io.Reader) error {
	dec := yaml.NewDecoder(r)
	var doc, more yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return err
	}
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return errSecond
	}
	n, err := nodes(&doc, map[*yaml.Node]int{})
	if err == nil && n > maxNodes {
		err = fmt.Errorf("with each alias written out, the file has more than %d values", maxParts)
	}
	return err
}

// nodes counts the nodes of n with each alias written out, up to a few above maxNodes. of has the
// count of each anchor, and 0 while that is made: the decoder refuses one that is in itself.
func nodes(n *yaml.Node, of map[*yaml.Node]int) (int, error) {
	if n.Kind == yaml.AliasNode {
		n = n.Alias
		if c, ok := of[n]; ok {
			return c, nil
		}
	}
	if n.Kind == yaml.MappingNode && len(n.Content) > 2*maxKeys {
		return 0, fmt.Errorf("line %d: a mapping with %d keys: at most %d", n.Line, len(n.Content)/2, maxKeys)
	}
	if n.Anchor != "" {
		of[n] = 0
	}
	sum := 1
	for _, c := range n.Content {
		k, err := nodes(c, of)
		if err != nil {
			return 0, err
		}
		sum = min(sum+k, maxNodes+1)
	}
	if n.Anchor != "" {
		of[n] = sum
	}
	return sum, nil
}

// textSize returns the octets of the texts in v. A YAML alias costs a file a few octets and
// repeats a text of any length, which would be read and checked each time: the bound of the
// file holds for what it says, not only for how it is written.
func textSize(v reflect.Value) int64 {
	n := int64(0)
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			n = textSize(v.Elem())
		}
	case reflect.String:
		n = int64(v.Len())
	case reflect.Struct:
		for i := range v.NumField() {
			n += textSize(v.Field(i))
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.String || v.Type().Elem().Kind() == reflect.Struct {
			for i := range v.Len() {
				n += textSize(v.Index(i))
			}
		}
	default: // a number or a bool
	}
	return n
}

// assemblyKinds maps the kinds of a model.
var assemblyKinds = map[string]server.AssemblyKind{
	"input":       server.AssemblyInput,
	"output":      server.AssemblyOutput,
	"config":      server.AssemblyConfig,
	"input-only":  server.AssemblyInputOnly,
	"listen-only": server.AssemblyListenOnly,
}

// ParseAssembly parses instance:kind[:size] of --assembly.
func ParseAssembly(s string) (Assembly, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return Assembly{}, fmt.Errorf("invalid --assembly %q: instance:kind[:size]", s)
	}
	in, err := number.Uint(parts[0], 32)
	if err != nil {
		return Assembly{}, fmt.Errorf("invalid --assembly %q: instance %q%s", s, parts[0], number.Hint(parts[0]))
	}
	a := Assembly{Instance: uint32(in), Kind: strings.ToLower(parts[1])}
	if len(parts) == 3 {
		n, err := number.Uint(parts[2], 16)
		if err != nil {
			return Assembly{}, fmt.Errorf("invalid --assembly %q: size %q%s", s, parts[2], number.Hint(parts[2]))
		}
		a.Size = int(n)
	}
	return a, nil
}

// identity converts the identity of the model.
func (id Identity) identity() (cip.Identity, error) {
	out := cip.Identity{VendorID: id.VendorID, DeviceType: cip.DeviceType(id.DeviceType), ProductCode: id.ProductCode,
		SerialNumber: id.SerialNumber, ProductName: id.ProductName, State: 3}
	maj, min, ok := strings.Cut(id.Revision, ".")
	a, err1 := strconv.ParseUint(maj, 10, 7)
	b, err2 := strconv.ParseUint(min, 10, 8)
	if !ok || err1 != nil || err2 != nil || a == 0 {
		return cip.Identity{}, fmt.Errorf("identity: invalid revision %q: major.minor", id.Revision)
	}
	out.Revision = cip.Revision{Major: uint8(a), Minor: uint8(b)}
	if len(id.ProductName) == 0 || len(id.ProductName) > 32 {
		return cip.Identity{}, fmt.Errorf("identity: the product name must have 1 to 32 characters")
	}
	return out, nil
}

// The bounds of a model, beyond those of each assembly and tag: the data the adapter
// holds for it (the sizes of the assemblies and of the tags) and the number of
// assemblies, tags and templates. A model above them is refused before anything is
// built, so that what the adapter allocates follows from these bounds rather than from
// the sizes a model declares.
const (
	maxModelData       = 64 << 20
	maxModelAssemblies = 4096
	maxModelTags       = 4096
	maxModelTemplates  = 4096
)

// Check validates the model without building a server.
func (m *Model) Check() error {
	if _, err := m.Identity.identity(); err != nil {
		return err
	}
	if n := len(m.Assemblies); n > maxModelAssemblies {
		return fmt.Errorf("%d assemblies: at most %d", n, maxModelAssemblies)
	}
	total := int64(0)
	seen := map[uint32]Assembly{}
	for _, a := range m.Assemblies {
		k, ok := assemblyKinds[a.Kind]
		switch {
		case a.Instance == 0:
			return fmt.Errorf("assembly: instance 0")
		case !ok:
			return fmt.Errorf("assembly %d: unknown kind %q (input, output, config, input-only or listen-only)", a.Instance, a.Kind)
		case seen[a.Instance].Instance != 0:
			return fmt.Errorf("assembly %d: defined twice", a.Instance)
		case (k == server.AssemblyInputOnly || k == server.AssemblyListenOnly) && a.Size != 0:
			return fmt.Errorf("assembly %d: a %s point has no data (size 0)", a.Instance, a.Kind)
		case a.Size < 0 || a.Size > 65000:
			return fmt.Errorf("assembly %d: size %d", a.Instance, a.Size)
		}
		if a.Data != "" {
			d, err := parseHex(a.Data)
			if err != nil || len(d) != a.Size {
				return fmt.Errorf("assembly %d: data must be %d octets of hex", a.Instance, a.Size)
			}
		}
		seen[a.Instance] = a
		total += int64(a.Size)
	}
	for _, e := range m.Echo {
		o, i := seen[e.Output], seen[e.Input]
		if o.Kind != "output" || i.Kind != "input" || o.Size != i.Size {
			return fmt.Errorf("echo %d -> %d: needs an output and an input assembly of the same size", e.Output, e.Input)
		}
	}
	if m.Logix != nil {
		tags, err := m.Logix.check()
		if err != nil {
			return err
		}
		total += tags
	}
	if total > maxModelData {
		return fmt.Errorf("the assemblies and tags hold more than %d MiB of data", maxModelData>>20)
	}
	return nil
}

// check validates the bounds of the tag database and returns the octets its tags hold,
// or a number above maxModelData once they hold more.
func (l *Logix) check() (int64, error) {
	if n := len(l.Templates); n > maxModelTemplates {
		return 0, fmt.Errorf("logix: %d templates: at most %d", n, maxModelTemplates)
	}
	if n := len(l.Tags); n > maxModelTags {
		return 0, fmt.Errorf("logix: %d tags: at most %d", n, maxModelTags)
	}
	sizes := map[uint16]int64{logix.StringTemplate().ID: int64(logix.StringTemplate().Size)}
	for _, t := range l.Templates {
		for _, mb := range t.Members {
			if strings.EqualFold(mb.Type, "BOOL") && mb.Bit > 7 {
				return 0, fmt.Errorf("template %s member %s: bit %d of a BOOL: 0 to 7 (the bit in the octet at offset)", t.Name, mb.Name, mb.Bit)
			}
		}
		if _, ok := sizes[t.ID]; !ok {
			sizes[t.ID] = int64(t.Size)
		}
	}
	total := int64(0)
	for _, t := range l.Tags {
		if _, err := accessOf(t); err != nil {
			return 0, err
		}
		total += tagSize(t, sizes)
		if total > maxModelData {
			break
		}
	}
	return total, nil
}

// tagSize returns the octets a tag holds in the tag database, at least as many as it
// holds when that is more than maxModelData; 0 for a tag the database refuses anyway (an
// unknown type or template, a dimension out of its range).
func tagSize(t Tag, templates map[uint16]int64) int64 {
	if len(t.Dims) > 3 {
		return 0
	}
	n := int64(1)
	for _, d := range t.Dims {
		if d < 1 || d > 1<<20 {
			return 0
		}
		n *= int64(d) // at most 2^60
	}
	var elem int64
	switch upper := strings.ToUpper(t.Type); upper {
	case "STRING":
		elem = templates[logix.StringTemplate().ID]
	case "STRUCT":
		elem = templates[t.Template]
	default:
		dt, ok := cip.ParseDataType(upper)
		if !ok {
			return 0
		}
		if dt == cip.TypeBOOL && len(t.Dims) > 0 {
			// A BOOL array is held as DWORDs, as in Logix.
			return (n + 31) / 32 * 4
		}
		elem = int64(dt.Size())
	}
	if elem <= 0 {
		return 0
	}
	if n > maxModelData {
		return n // every element holds at least one octet
	}
	return n * elem // at most 2^26 * 2^32
}

// EchoPairs returns, for each output assembly, the input assembly of the same size with
// the lowest instance: the echo of --echo.
func EchoPairs(as []Assembly) []Echo {
	sorted := append([]Assembly(nil), as...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Instance < sorted[j].Instance })
	var out []Echo
	for _, o := range sorted {
		if o.Kind != "output" {
			continue
		}
		for _, i := range sorted {
			if i.Kind == "input" && i.Size == o.Size {
				out = append(out, Echo{Output: o.Instance, Input: i.Instance})
				break
			}
		}
	}
	return out
}

// buildTagServer builds the tag database of the model.
func (l *Logix) buildTagServer() (*logix.TagServer, error) {
	name := l.ProgramName
	if name == "" {
		name = "OTFabric"
	}
	ts := logix.NewTagServer(logix.WithProgramName(name))
	for _, t := range l.Templates {
		tpl := logix.Template{ID: t.ID, Name: t.Name, Handle: t.Handle, Size: t.Size}
		for _, m := range t.Members {
			st, err := symbolType(m.Type, m.Template, m.Array > 0, m.Bit)
			if err != nil {
				return nil, fmt.Errorf("template %s member %s: %w", t.Name, m.Name, err)
			}
			info := m.Array
			if strings.EqualFold(m.Type, "BOOL") {
				info = m.Bit
			}
			tpl.Members = append(tpl.Members, logix.Member{Name: m.Name, Type: st, Info: info, Offset: m.Offset})
		}
		if err := ts.AddTemplate(tpl); err != nil {
			return nil, fmt.Errorf("template %s: %w", t.Name, err)
		}
	}
	for _, t := range l.Tags {
		if err := addTag(ts, t); err != nil {
			return nil, fmt.Errorf("tag %s: %w", t.Name, err)
		}
	}
	return ts, nil
}

// symbolType returns the type of a template member.
func symbolType(typ string, template uint16, array bool, bit uint16) (logix.SymbolType, error) {
	dims := 0
	if array {
		dims = 1
	}
	switch strings.ToUpper(typ) {
	case "STRING":
		return logix.NewStructType(logix.StringTemplate().ID, dims), nil
	case "STRUCT":
		return logix.NewStructType(template, dims), nil
	}
	t, ok := cip.ParseDataType(strings.ToUpper(typ))
	if !ok || t.Size() == 0 {
		return 0, fmt.Errorf("unknown type %q", typ)
	}
	return logix.NewAtomicType(t, dims, int(bit)), nil
}

// addTag adds a tag and sets its initial value.
func addTag(ts *logix.TagServer, t Tag) error {
	upper := strings.ToUpper(t.Type)
	var err error
	switch upper {
	case "STRING":
		err = ts.AddStructTag(t.Name, logix.StringTemplate().ID, t.Dims...)
	case "STRUCT":
		err = ts.AddStructTag(t.Name, t.Template, t.Dims...)
	default:
		dt, ok := cip.ParseDataType(upper)
		if !ok {
			return fmt.Errorf("unknown type %q", t.Type)
		}
		err = ts.AddTag(t.Name, dt, t.Dims...)
	}
	if err != nil || t.Value == "" {
		return err
	}
	var v logix.Value
	switch upper {
	case "STRING":
		v, err = logix.Strings(strings.Split(t.Value, "|")...)
	case "STRUCT":
		return fmt.Errorf("a structure tag has no initial value in the model")
	case "REAL", "LREAL":
		dt, _ := cip.ParseDataType(upper)
		var fs []float64
		for p := range strings.SplitSeq(t.Value, ",") {
			f, perr := number.Float(strings.TrimSpace(p), 8*dt.Size())
			if perr != nil {
				return fmt.Errorf("value %q: %w", p, perr)
			}
			fs = append(fs, f)
		}
		v, err = logix.Floats(dt, fs...)
	default:
		// Signed types and BOOL as int64, the unsigned ones as uint64:
		// ULINT and LWORD values above the int64 range are taken, as tag
		// write takes them.
		dt, _ := cip.ParseDataType(upper)
		signed := dt.IsSigned() || dt == cip.TypeBOOL
		var is []int64
		var us []uint64
		for p := range strings.SplitSeq(t.Value, ",") {
			p = strings.TrimSpace(p)
			if signed {
				n, perr := number.Int(p, 64)
				if perr != nil {
					return fmt.Errorf("value %q%s", p, number.Hint(p))
				}
				is = append(is, n)
				continue
			}
			n, perr := number.Uint(p, 64)
			if perr != nil {
				return fmt.Errorf("value %q%s", p, number.Hint(p))
			}
			us = append(us, n)
		}
		if signed {
			v, err = logix.Ints(dt, is...)
		} else {
			v, err = logix.Uints(dt, us...)
		}
	}
	if err != nil {
		return err
	}
	return ts.Set(t.Name, v)
}

func parseHex(s string) ([]byte, error) {
	clean := strings.NewReplacer(" ", "", ":", "").Replace(s)
	out := make([]byte, 0, len(clean)/2)
	if len(clean)%2 != 0 {
		return nil, fmt.Errorf("odd hex")
	}
	for i := 0; i < len(clean); i += 2 {
		n, err := strconv.ParseUint(clean[i:i+2], 16, 8)
		if err != nil {
			return nil, err
		}
		out = append(out, byte(n))
	}
	return out, nil
}
