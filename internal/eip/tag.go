// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/client"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/number"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// TagTypes are the types `tag write` encodes.
var TagTypes = []string{"BOOL", "SINT", "INT", "DINT", "LINT", "USINT", "UINT", "UDINT", "ULINT", "REAL", "LREAL", "BYTE", "WORD", "DWORD", "LWORD", "STRING"}

// connectedMaxData is the data of a request that fits a Class 3 connection of 4000 octets.
const connectedMaxData = 3960

// openLogix opens a session and a Logix client over it.
func (e Env) openLogix(ctx context.Context, host string, m config.MessagingConfig, opts ...logix.ClientOption) (*Session, *logix.Client, error) {
	t, err := e.ParseTarget(host)
	if err != nil {
		return nil, nil, err
	}
	route, err := ParseRoute(m.Route)
	if err != nil {
		return nil, nil, err
	}
	co := client.ConnectionOptions{}
	if m.Connected {
		// Logix tools use a large Class 3 connection: 4000 octets.
		co = client.ConnectionOptions{Large: true, Size: 4000}
		opts = append(opts, logix.WithMaxData(connectedMaxData))
	}
	s, err := e.openTarget(ctx, t, route, m.Connected, co)
	if err != nil {
		return nil, nil, err
	}
	lc, err := logix.New(s.Doer(), opts...)
	if err != nil {
		s.Close()
		return nil, nil, err
	}
	return s, lc, nil
}

// checkTag validates a tag name.
func checkTag(tag string) (logix.TagPath, error) {
	name := strings.TrimSpace(tag)
	tp, err := logix.ParseTag(name)
	if err != nil {
		return logix.TagPath{}, errs.InvalidInput(errs.CodeInvalidPath, fmt.Sprintf("invalid tag name %q: %s", tag, tagNameErrText(err, name)), err)
	}
	return tp, nil
}

// tagNameErrText is what ParseTag's error says beyond "invalid tag name"
// and the name, which the message already gives: `symbol "1x"`, not
// `logix: invalid tag name: "1x": symbol "1x"`.
func tagNameErrText(err error, name string) string {
	s := strings.TrimPrefix(err.Error(), logix.ErrTagName.Error())
	s = strings.TrimPrefix(s, ": ")
	q := strconv.Quote(name)
	s = strings.TrimPrefix(s, q+": ")
	if s == "" || s == q {
		return trimPrefix(err.Error())
	}
	return s
}

// bitErr refuses a name that ends in a bit number where a tag is read.
func bitErr(tag string) error {
	return invalid(errs.CodeInvalidPath, "%q names a bit, which is not read by itself: read the integer it is in, without the number at the end", strings.TrimSpace(tag))
}

// typeName renders the type of a value.
func typeName(v logix.Value) (string, *uint16) {
	switch {
	case v.IsStruct() && v.Handle == logix.StringHandle:
		return "STRING", nil
	case v.IsStruct():
		h := v.Handle
		return "struct", &h
	}
	return v.Type.String(), nil
}

// valuesOf returns the elements of an atomic or STRING value. Every element has at least
// one octet, so the data bounds the room the elements take, whatever count the value
// declares.
func valuesOf(v logix.Value) []any {
	out := make([]any, 0, max(min(v.Count, len(v.Data)), 0))
	for i := 0; i < v.Count; i++ {
		var x any
		var err error
		switch {
		case v.IsStruct() && v.Handle == logix.StringHandle:
			x, err = v.Text(i)
		case v.IsStruct():
			return nil
		case v.Type == cip.TypeBOOL:
			x, err = v.Bool(i)
		case v.Type.IsFloat():
			var f float64
			f, err = v.Float(i)
			x = floatValue(f, 8*v.Type.Size())
		case v.Type == cip.TypeULINT || v.Type == cip.TypeLWORD:
			var n uint64
			n, err = v.Uint(i)
			x = uint64Text(n)
		case v.Type == cip.TypeLINT:
			var n int64
			n, err = v.Int(i)
			x = int64Text(n)
		default:
			x, err = v.Int(i)
		}
		if err != nil {
			return nil
		}
		out = append(out, x)
	}
	return out
}

// CheckTagRead validates `tag read`.
func CheckTagRead(tag string, cfg config.TagReadConfig) error {
	tp, err := checkTag(tag)
	switch {
	case err != nil:
		return err
	case tp.Bit >= 0:
		return bitErr(tag)
	case cfg.Count < 1 || cfg.Count > 65535:
		return invalid(errs.CodeInvalidValue, "invalid --count %d: 1 to 65535", cfg.Count)
	case cfg.Decode && cfg.Count > 1:
		return invalid(errs.CodeInvalidFlagCombination, "--decode decodes one structure: name the element (%s[1]) and leave --count out", strings.TrimSpace(tag))
	}
	return nil
}

// TagRead runs `tag read` (and `tag decode`, with cfg.Decode).
func (e Env) TagRead(ctx context.Context, host, tag string, cfg config.TagReadConfig) (*types.TagReadResult, error) {
	if err := CheckTagRead(tag, cfg); err != nil {
		return nil, err
	}
	s, lc, err := e.openLogix(ctx, host, cfg.MessagingConfig)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	start := time.Now()
	v, err := lc.Read(ctx, strings.TrimSpace(tag), cfg.Count)
	if err != nil {
		return nil, WrapError(err)
	}
	r := &types.TagReadResult{Messaging: messaging(s, cfg.MessagingConfig), Tag: strings.TrimSpace(tag), Count: v.Count, Data: Hex(v.Data), RTTMs: ms(time.Since(start))}
	r.Type, r.Handle = typeName(v)
	r.Values = valuesOf(v)
	if cfg.Decode && v.IsStruct() && v.Handle != logix.StringHandle {
		id, err := templateOfHandle(ctx, lc, tag)
		if err != nil {
			return nil, err
		}
		fs, err := lc.DecodeStruct(ctx, id, v)
		if errors.Is(err, logix.ErrType) {
			err = fmt.Errorf("%w: %w", ethernetip.ErrProtocol, err) // value and template are both of the controller
		}
		if err != nil {
			return nil, WrapError(err)
		}
		b := fieldBudget(len(v.Data) + maxFieldBits)
		if r.Fields, err = b.fieldsOf(fs); err != nil {
			return nil, err
		}
		if tpl, err := lc.Template(ctx, id); err == nil {
			r.Struct = tpl.Name
		}
	}
	return r, nil
}

// templateOfHandle finds the template ID of a structure tag (or of an element of a
// structure array) from the tag list: the read reply carries only the structure handle.
func templateOfHandle(ctx context.Context, lc *logix.Client, tag string) (uint16, error) {
	name := strings.TrimSpace(tag)
	program, rest := "", name
	if strings.HasPrefix(strings.ToLower(name), "program:") {
		before, after, ok := strings.Cut(name, ".")
		if !ok {
			return 0, invalid(errs.CodeInvalidPath, "invalid tag name %q", name)
		}
		program, rest = before, after
	}
	base := rest
	if i := strings.IndexAny(rest, ".["); i >= 0 {
		base = rest[:i]
		if strings.Contains(rest[i:], ".") {
			return 0, invalid(errs.CodeInvalidPath, "--decode decodes structure tags and their array elements, not members: %q", name)
		}
	}
	if program != "" {
		base = program + "." + base
	}
	tags, err := lc.ListTags(ctx, program)
	if err != nil {
		return 0, WrapError(err)
	}
	for _, t := range tags {
		if strings.EqualFold(t.Name, base) && t.Type.IsStruct() {
			return t.Type.Template(), nil
		}
	}
	return 0, invalid(errs.CodeInvalidPath, "--decode: %q is not a structure tag of the tag list", base)
}

// fieldBudget is how many octets the fields of one decode may still have. Members of a template
// can stand over the same octets, so the value does not bound what its fields have in all: BOOLs
// share those of their host, and other members of a controller's template can too.
type fieldBudget int

// maxFieldBits is the octets beyond those of the value. It has room for every BOOL, which has one
// in a field: a structure is decoded into at most 65536 fields.
const maxFieldBits = 1 << 16

// fieldsOf converts decoded structure members. The name of a member stands at each structure of
// its type, so a long one is shortened. Fields beyond the budget are an error, before they take
// room, and none is returned.
func (b *fieldBudget) fieldsOf(fs []logix.Field) ([]types.TagField, error) {
	out := make([]types.TagField, 0, len(fs))
	for _, f := range fs {
		tf := types.TagField{Name: format.Shorten(f.Name, maxTypeName)}
		tf.Type, _ = typeName(f.Value)
		if len(f.Struct) > 0 && tf.Type != "STRING" {
			var err error
			if tf.Fields, err = b.fieldsOf(f.Struct); err != nil {
				return nil, err
			}
			out = append(out, tf)
			continue
		}
		if *b -= fieldBudget(len(f.Value.Data)); *b < 0 {
			return nil, errs.New(errs.KindProtocol, errs.CodeProtocolViolation, "the members of the controller's template stand over the same octets so often that the structure is not decoded: tag types shows the members, and tag read the value", nil)
		}
		if vs := valuesOf(f.Value); len(vs) == 1 {
			tf.Value = vs[0]
		} else if len(vs) > 1 {
			tf.Value = vs
		} else {
			tf.Data = Hex(f.Value.Data)
		}
		out = append(out, tf)
	}
	return out, nil
}

// TagValue encodes a value as `tag write` takes it.
func TagValue(typ, value string) (logix.Value, error) {
	v, _, err := tagValue(typ, value)
	return v, err
}

// TagElements is how many elements the value has that TagValue takes: a STRING is one, whatever
// commas are in it.
func TagElements(typ, value string) int {
	if tagTypeName(typ) == stringType {
		return 1
	}
	return 1 + strings.Count(value, ",")
}

// stringType is the one type of `tag write` whose value is no list.
const stringType = "STRING"

func tagTypeName(typ string) string { return strings.ToUpper(strings.TrimSpace(typ)) }

// tagValue encodes the values of `tag write`.
func tagValue(typ, value string) (logix.Value, []any, error) {
	name := tagTypeName(typ)
	if name == stringType {
		v, err := logix.Strings(value)
		if err != nil {
			return logix.Value{}, nil, invalid(errs.CodeInvalidValue, "invalid STRING value: %s", valueErrText(err))
		}
		return v, []any{value}, nil
	}
	t, err := ParseType(name)
	if err != nil || t.IsString() {
		return logix.Value{}, nil, invalid(errs.CodeInvalidValue, "unknown tag type %q (expected one of %s)", typ, strings.Join(TagTypes, ", "))
	}
	parts := strings.Split(value, ",")
	var vals []any
	if t == cip.TypeBOOL {
		// Logix stores true as 0xFF: the library encodes BOOL.
		is := make([]int64, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSpace(p)
			b, err := parseBool(p)
			if err != nil {
				return logix.Value{}, nil, invalid(errs.CodeInvalidValue, "invalid BOOL value %q: %v", p, err)
			}
			var n int64
			if b {
				n = 1
			}
			vals = append(vals, b)
			is = append(is, n)
		}
		v, err := logix.Ints(t, is...)
		return v, vals, wrapValueErr(err)
	}
	// The other types go through the library's constructors: Ints for the
	// signed types, Uints for the unsigned ones (ULINT and LWORD take their
	// whole range), Floats for REAL and LREAL (a REAL beyond float32 is
	// refused, not stored as infinity). An integer is parsed in 64 bits, and the
	// library checks its type's range; a REAL is rounded once, from the text
	// to 32 bits.
	var (
		v    logix.Value
		ints []int64
		uns  []uint64
		fls  []float64
	)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		bad := func(err error) error {
			return invalid(errs.CodeInvalidValue, "invalid %s value %q: %v", t, p, err)
		}
		switch {
		case t == cip.TypeREAL || t == cip.TypeLREAL:
			f, err := number.Float(p, 8*t.Size())
			if err != nil {
				return logix.Value{}, nil, bad(err)
			}
			fls = append(fls, f)
		case t.IsSigned():
			n, err := number.Int(p, 64)
			if err != nil {
				return logix.Value{}, nil, bad(err)
			}
			ints = append(ints, n)
		default:
			n, err := number.Uint(p, 64)
			if err != nil {
				return logix.Value{}, nil, bad(err)
			}
			uns = append(uns, n)
		}
	}
	switch {
	case fls != nil:
		v, err = logix.Floats(t, fls...)
	case ints != nil:
		v, err = logix.Ints(t, ints...)
	default:
		v, err = logix.Uints(t, uns...)
	}
	if err != nil {
		return logix.Value{}, nil, wrapValueErr(err)
	}
	r := cip.NewReader(v.Data)
	for range parts {
		vals = append(vals, decodeOne(t, r))
	}
	return v, vals, nil
}

// valueErrText is the text of a value error of the library without its
// sentinel prefix, which says nothing to a user: "300 does not fit SINT" does.
func valueErrText(err error) string {
	return strings.TrimPrefix(trimPrefix(err.Error()), logix.ErrType.Error()+": ")
}

func wrapValueErr(err error) error {
	if err != nil {
		return invalid(errs.CodeInvalidValue, "invalid value: %s", valueErrText(err))
	}
	return nil
}

// CheckTagWrite validates `tag write` before anything is sent.
func CheckTagWrite(tag string, cfg config.TagWriteConfig) (logix.TagPath, logix.Value, []any, error) {
	tp, err := checkTag(tag)
	if err != nil {
		return tp, logix.Value{}, nil, err
	}
	if cfg.Type == "" || cfg.Value == "" && (!cfg.ValueGiven || !strings.EqualFold(strings.TrimSpace(cfg.Type), "STRING")) {
		return tp, logix.Value{}, nil, invalid(errs.CodeInvalidInput, "--type and --value are required")
	}
	v, vals, err := tagValue(cfg.Type, cfg.Value)
	if err != nil {
		return tp, logix.Value{}, nil, err
	}
	if tp.Bit >= 0 {
		if v.Type == 0 || !v.Type.IsInteger() || v.Type == cip.TypeBOOL || len(vals) != 1 {
			return tp, logix.Value{}, nil, invalid(errs.CodeInvalidFlagCombination, "%q names a bit: give the --type of the integer tag (SINT, INT, DINT, LINT) and one --value of 0 or 1", tag)
		}
		x, _ := v.Int(0)
		if x != 0 && x != 1 {
			return tp, logix.Value{}, nil, invalid(errs.CodeInvalidValue, "a bit is written with 0 or 1, not %d", x)
		}
		if tp.Bit >= 8*v.Type.Size() {
			return tp, logix.Value{}, nil, invalid(errs.CodeInvalidValue, "bit %d is beyond the %d bits of %s", tp.Bit, 8*v.Type.Size(), v.Type)
		}
	}
	return tp, v, vals, confirm(cfg.Yes, "tag write")
}

// TagWrite runs `tag write`.
func (e Env) TagWrite(ctx context.Context, host, tag string, cfg config.TagWriteConfig) (*types.TagWriteResult, error) {
	tp, v, vals, err := CheckTagWrite(tag, cfg)
	if err != nil {
		return nil, err
	}
	ch := e.watch(host)
	s, lc, err := e.openLogix(ctx, host, cfg.MessagingConfig)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	name := strings.TrimSpace(tag)
	start := time.Now()
	r := &types.TagWriteResult{Messaging: messaging(s, cfg.MessagingConfig), Tag: name, Values: vals, Count: len(vals)}
	r.Type, _ = typeName(v)
	if tp.Bit >= 0 {
		x, _ := v.Int(0)
		bit := tp.Bit
		r.Bit = &bit
		err = ch.sendTag(func() error { return lc.WriteBit(ctx, name, v.Type.Size(), x == 1) })
	} else {
		err = ch.sendTag(func() error { return lc.Write(ctx, name, v) })
	}
	if err != nil {
		return nil, err
	}
	r.RTTMs = ms(time.Since(start))
	return r, nil
}

// symbolTypeName renders the type of a tag of the tag list.
func symbolTypeName(t logix.SymbolType) string {
	switch {
	case t.IsStruct() && t.Template() == logix.StringTemplate().ID:
		return "STRING"
	case t.IsStruct():
		return fmt.Sprintf("struct 0x%04X", t.Template())
	case t.Dims() > 0 && t.Atomic() == cip.TypeDWORD:
		// Logix lists a BOOL array as a DWORD array (its dimension in
		// bits); a user cannot declare DWORD tags.
		return "BOOL"
	}
	return t.Atomic().String()
}

// maxTypeName is the longest name of a type or a member, in octets, in a result that can have it
// many times: the type in `tag list` and `project compare`, where it stands at every tag of it, the
// member in `tag decode`. A name in Logix has 40 characters, one of a module type some more. `tag
// types` has all of them whole, whatever their length.
const maxTypeName = 256

// TagList runs `tag list`.
func (e Env) TagList(ctx context.Context, host string, cfg config.TagListConfig) (*types.TagListResult, error) {
	program := strings.TrimSpace(cfg.Program)
	if program != "" && !strings.HasPrefix(strings.ToLower(program), "program:") {
		program = "Program:" + program
	}
	s, lc, err := e.openLogix(ctx, host, cfg.MessagingConfig)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	tags, err := lc.ListTags(ctx, program)
	if err != nil {
		return nil, WrapError(err)
	}
	r := &types.TagListResult{Messaging: messaging(s, cfg.MessagingConfig), Program: program, Tags: []types.TagEntry{}}
	if name, err := lc.ProgramName(ctx); err == nil {
		r.ProgramName = name
	} else if fatal(err) {
		return nil, WrapError(err)
	}
	// Structure types are named by their template, read once per template; one
	// that cannot be read, or whose name is too long to be in every line, keeps
	// its number.
	names := map[uint16]string{}
	n := 0
	for _, t := range tags {
		if cfg.System || !t.Type.IsSystem() {
			n++
		}
	}
	r.Tags = make([]types.TagEntry, 0, n)
	noDims := []uint32{}
	for _, t := range tags {
		if t.Type.IsSystem() && !cfg.System {
			continue
		}
		te := types.TagEntry{Name: t.Name, Type: symbolTypeName(t.Type), Instance: t.Instance, System: t.Type.IsSystem(), Dims: noDims}
		if id := t.Type.Template(); t.Type.IsStruct() && id != logix.StringTemplate().ID {
			name, ok := names[id]
			if !ok {
				if tpl, err := lc.Template(ctx, id); err == nil {
					if len(tpl.Name) <= maxTypeName {
						name = tpl.Name
					}
				} else if fatal(err) {
					return nil, WrapError(err)
				}
				names[id] = name
			}
			if name != "" {
				te.Type = name
			}
		}
		if d := min(t.Type.Dims(), len(t.Dims)); d > 0 {
			te.Dims = slices.Clone(t.Dims[:d])
		}
		if t.Type.IsStruct() {
			id := t.Type.Template()
			te.Template = &id
		}
		r.Tags = append(r.Tags, te)
	}
	r.Count = len(r.Tags)
	return r, nil
}

// memberTypeName renders the type of a template member.
func memberTypeName(m logix.Member) string {
	s := symbolTypeName(m.Type)
	if m.Type.Dims() > 0 {
		s += fmt.Sprintf("[%d]", m.Info)
	}
	return s
}

// TagTemplate runs `tag types`: a structure template and its members.
func (e Env) TagTemplate(ctx context.Context, host, id string, cfg config.MessagingConfig) (*types.TemplateResult, error) {
	n, err := number.Uint(strings.TrimSpace(id), 16)
	if err != nil || n == 0 || n > 0x0FFF {
		return nil, invalid(errs.CodeInvalidValue, "invalid template ID %q: 1 to 0x0FFF (the template of a structure tag in tag list)%s", id, number.Hint(id))
	}
	s, lc, err := e.openLogix(ctx, host, cfg)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	tpl, err := lc.Template(ctx, uint16(n))
	if err != nil {
		return nil, WrapError(err)
	}
	r := &types.TemplateResult{Messaging: messaging(s, cfg), ID: tpl.ID, Name: tpl.Name, Handle: tpl.Handle, Size: tpl.Size, Members: []types.TemplateMember{}}
	for _, m := range tpl.Members {
		r.Members = append(r.Members, types.TemplateMember{Name: m.Name, Type: memberTypeName(m), Offset: m.Offset, Info: m.Info, Hidden: m.Hidden()})
	}
	return r, nil
}
