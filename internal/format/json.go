// SPDX-License-Identifier: MIT

package format

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// WriteJSON writes v as one JSON document: indented, or compact on one line. It is what
// encoding/json makes of v, with a character that does not print escaped. The document is
// written in parts of 64 KiB and not made in memory first, which would need several times what
// v has. A value that has no JSON writes nothing.
func WriteJSON(w io.Writer, v any, compact bool) error {
	out := &checked{w: w}
	// A document of one part is made before it is written. Of a longer one all of it is made
	// once without a write, to know that it has an end.
	out.check = func() error { return encodeJSON(io.Discard, v, compact) }
	j := &jsonWriter{w: bufio.NewWriterSize(out, partSize), compact: compact}
	if err := j.document(v); err != nil {
		return err
	}
	out.check = nil
	return j.w.Flush()
}

func encodeJSON(w io.Writer, v any, compact bool) error {
	return (&jsonWriter{w: bufio.NewWriterSize(w, 1<<10), compact: compact}).document(v)
}

// partSize is how much of an output is written at once.
const partSize = 64 << 10

// checked runs check before the first write.
type checked struct {
	w     io.Writer
	check func() error
}

func (c *checked) Write(p []byte) (int, error) {
	if check := c.check; check != nil {
		c.check = nil
		if err := check(); err != nil {
			return 0, err
		}
	}
	return c.w.Write(p)
}

// jsonWriter writes values as encoding/json does. The structs, slices and maps are walked; what
// else there is, and every type with a JSON of its own, is encoding/json's.
type jsonWriter struct {
	w       *bufio.Writer // keeps the first error of a write
	compact bool
	depth   int
}

func (j *jsonWriter) document(v any) error {
	if err := j.value(reflect.ValueOf(v)); err != nil {
		return err
	}
	return j.w.WriteByte('\n')
}

// begin begins an object or an array; item comes before each of its items, and end after them.
func (j *jsonWriter) begin(c byte) {
	_ = j.w.WriteByte(c)
	j.depth++
}

// item has the error of an earlier write: nothing is made that nobody gets.
func (j *jsonWriter) item(n *int) error {
	if *n++; *n > 1 {
		if err := j.w.WriteByte(','); err != nil {
			return err
		}
	}
	j.newline()
	return nil
}

func (j *jsonWriter) end(n int, c byte) {
	j.depth--
	if n > 0 {
		j.newline()
	}
	_ = j.w.WriteByte(c)
}

func (j *jsonWriter) newline() {
	if j.compact {
		return
	}
	_ = j.w.WriteByte('\n')
	for range j.depth {
		_, _ = j.w.WriteString("  ")
	}
}

func (j *jsonWriter) name(s string) {
	j.string(s)
	_ = j.w.WriteByte(':')
	if !j.compact {
		_ = j.w.WriteByte(' ')
	}
}

// jsonType is what there is to know of a type.
type jsonType struct {
	list   bool // an Items
	own    bool // it, or a pointer to it, has a JSON of its own
	fields []jsonField
	walked bool // a struct with these fields
}

var jsonTypes sync.Map // reflect.Type to *jsonType

func jsonTypeOf(t reflect.Type) *jsonType {
	if k, ok := jsonTypes.Load(t); ok {
		if x, ok := k.(*jsonType); ok {
			return x
		}
	}
	p := reflect.PointerTo(t)
	x := &jsonType{
		list: t.Kind() == reflect.Struct && t.Implements(reflect.TypeFor[itemLister]()),
		own:  p.Implements(reflect.TypeFor[json.Marshaler]()) || p.Implements(reflect.TypeFor[encoding.TextMarshaler]()),
	}
	if t.Kind() == reflect.Struct {
		x.fields, x.walked = fieldsOf(t)
	}
	jsonTypes.Store(t, x)
	return x
}

func (j *jsonWriter) value(v reflect.Value) error {
	if !v.IsValid() {
		_, err := j.w.WriteString("null")
		return err
	}
	t := v.Type()
	x := jsonTypeOf(t)
	if x.list {
		if l, ok := v.Interface().(itemLister); ok {
			return j.items(l)
		}
	}
	if x.own && v.Kind() != reflect.Interface {
		return j.standard(v)
	}
	switch v.Kind() {
	case reflect.Bool:
		_, _ = j.w.Write(strconv.AppendBool(j.w.AvailableBuffer(), v.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		_, _ = j.w.Write(strconv.AppendInt(j.w.AvailableBuffer(), v.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		_, _ = j.w.Write(strconv.AppendUint(j.w.AvailableBuffer(), v.Uint(), 10))
	case reflect.Pointer, reflect.Interface:
		return j.value(v.Elem()) // the zero Value for nil
	case reflect.String:
		if t == reflect.TypeFor[json.Number]() {
			return j.standard(v)
		}
		j.string(v.String())
	case reflect.Struct:
		if !x.walked {
			return j.standard(v)
		}
		n := 0
		j.begin('{')
		for i := range x.fields {
			f := &x.fields[i]
			part, ok := f.of(v)
			if !ok || f.omitEmpty && empty(part) {
				continue
			}
			if err := j.item(&n); err != nil {
				return err
			}
			j.name(f.name)
			if err := j.value(part); err != nil {
				return err
			}
		}
		j.end(n, '}')
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return j.standard(v) // base64
		}
		if v.Kind() == reflect.Slice && v.IsNil() {
			return j.value(reflect.Value{})
		}
		n := 0
		j.begin('[')
		for i := range v.Len() {
			if err := j.item(&n); err != nil {
				return err
			}
			if err := j.value(v.Index(i)); err != nil {
				return err
			}
		}
		j.end(n, ']')
	case reflect.Map:
		if t.Key().Kind() != reflect.String || jsonTypeOf(t.Key()).own {
			return j.standard(v)
		}
		if v.IsNil() {
			return j.value(reflect.Value{})
		}
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return cmp.Compare(a.String(), b.String()) })
		n := 0
		j.begin('{')
		for _, k := range keys {
			if err := j.item(&n); err != nil {
				return err
			}
			j.name(k.String())
			if err := j.value(v.MapIndex(k)); err != nil {
				return err
			}
		}
		j.end(n, '}')
	default:
		return j.standard(v)
	}
	return nil
}

func (j *jsonWriter) items(l itemLister) error {
	n := 0
	j.begin('[')
	err := l.each(func(item any) error {
		if err := j.item(&n); err != nil {
			return err
		}
		return j.value(reflect.ValueOf(item))
	})
	if err == nil {
		j.end(n, ']')
	}
	return err
}

// standard writes v as encoding/json has it.
func (j *jsonWriter) standard(v reflect.Value) error {
	x := v.Interface()
	if v.CanAddr() {
		x = v.Addr().Interface() // a method of the pointer counts
	}
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	if !j.compact && len(b) > 0 && (b[0] == '{' || b[0] == '[') {
		var in bytes.Buffer
		if err := json.Indent(&in, b, strings.Repeat("  ", j.depth), "  "); err != nil {
			return err
		}
		b = in.Bytes()
	}
	_, _ = j.w.Write(escapeJSON(b))
	return nil
}

// stringPart is how much of a string is encoded at once.
const stringPart = 4 << 10

func (j *jsonWriter) string(s string) {
	_ = j.w.WriteByte('"')
	for len(s) > 0 {
		n := partOf(s, stringPart)
		if part := s[:n]; plainJSON(part) {
			_, _ = j.w.WriteString(part)
		} else {
			b, _ := json.Marshal(part) // a string always has a JSON
			_, _ = j.w.Write(escapeJSON(b[1 : len(b)-1]))
		}
		s = s[n:]
	}
	_ = j.w.WriteByte('"')
}

// plainJSON tells whether s stands in a JSON string as it is.
func plainJSON(s string) bool {
	for i := range len(s) {
		switch c := s[i]; {
		case c < ' ', c >= 0x7F, c == '"', c == '\\', c == '<', c == '>', c == '&':
			return false
		}
	}
	return true
}

// jsonField is a field that encoding/json writes for a struct.
type jsonField struct {
	name      string
	index     []int
	tagged    bool
	omitEmpty bool
}

// of returns the field of v, and false when it is in an embedded pointer that is nil.
func (f *jsonField) of(v reflect.Value) (reflect.Value, bool) {
	for i, n := range f.index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return v, false
			}
			v = v.Elem()
		}
		v = v.Field(n)
	}
	return v, true
}

func empty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		return false
	default:
		return v.IsZero()
	}
}

// fieldsOf returns the fields of t as encoding/json writes them, and false for a struct with
// something that it is left to: an option other than omitempty, or a type embedded in itself.
func fieldsOf(t reflect.Type) ([]jsonField, bool) {
	all, ok := addFields(nil, t, nil, nil)
	var out []jsonField
	for i := range all {
		if dominant(all, i) {
			out = append(out, all[i])
		}
	}
	return out, ok
}

// dominant tells whether all[i] is the field of its name: the one that is embedded least, and
// then the one with a tag. Without one such field there is none of that name.
func dominant(all []jsonField, i int) bool {
	f := &all[i]
	for k := range all {
		g := &all[k]
		if k == i || g.name != f.name || len(g.index) > len(f.index) || len(g.index) == len(f.index) && f.tagged && !g.tagged {
			continue
		}
		return false
	}
	return true
}

func addFields(all []jsonField, t reflect.Type, index []int, in []reflect.Type) ([]jsonField, bool) {
	if slices.Contains(in, t) {
		return all, false
	}
	in = append(slices.Clip(in), t)
	for i := range t.NumField() {
		sf := t.Field(i)
		ft := sf.Type
		if sf.Anonymous && ft.Kind() == reflect.Pointer && ft.Name() == "" {
			ft = ft.Elem()
		}
		if !sf.IsExported() && (!sf.Anonymous || ft.Kind() != reflect.Struct) {
			continue
		}
		tag := sf.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, options, _ := strings.Cut(tag, ",")
		if options != "" && options != "omitempty" {
			return all, false
		}
		at := append(slices.Clip(index), i)
		if name == "" && sf.Anonymous && ft.Kind() == reflect.Struct {
			var ok bool
			if all, ok = addFields(all, ft, at, in); !ok {
				return all, false
			}
			continue
		}
		f := jsonField{name: name, index: at, tagged: name != "", omitEmpty: options != ""}
		if name == "" {
			f.name = sf.Name
		}
		all = append(all, f)
	}
	return all, true
}

// partOf is how many octets of s the next part has: n, or less where a character stands across
// that end. Octets that are of no character may be parted: each is encoded by itself.
func partOf(s string, n int) int {
	if len(s) <= n {
		return len(s)
	}
	for back := 1; back < utf8.UTFMax; back++ {
		if !utf8.RuneStart(s[n-back]) {
			continue
		}
		if _, size := utf8.DecodeRuneInString(s[n-back:]); size > back {
			return n - back
		}
		break
	}
	return n
}
