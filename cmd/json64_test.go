// SPDX-License-Identifier: MIT

package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"
)

// at returns the value of r's JSON below keys, numbers as json.Number.
func at(t *testing.T, text string, keys ...any) any {
	t.Helper()
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		t.Fatalf("%v in %q", err, text)
	}
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k >= len(a) {
				t.Fatalf("no element %d of %v in %s", k, keys, text)
			}
			v = a[k]
		}
	}
	return v
}

// TestIntegersOf64BitsAreStrings: a value of a LINT, ULINT or LWORD is a decimal string in
// the JSON of every command that shows one, a small one too; one of a shorter type is a
// number, and so are the counters. Text and tables have the digits.
func TestIntegersOf64BitsAreStrings(t *testing.T) {
	f := startFixture(t)
	must(t, f.tags.AddTemplate(logix.Template{ID: 0x124, Name: "Wide", Handle: 0xBEE0, Size: 24, Members: []logix.Member{
		{Name: "L", Type: logix.NewAtomicType(cip.TypeLINT, 0, 0), Offset: 0},
		{Name: "D", Type: logix.NewAtomicType(cip.TypeDINT, 0, 0), Offset: 8},
		{Name: "A", Type: logix.NewAtomicType(cip.TypeDINT, 1, 0), Info: 2, Offset: 16},
	}}))
	must(t, f.tags.AddStructTag("W", 0x124))
	for _, tc := range []struct {
		typ   cip.DataType
		value string
		text  bool
	}{
		{cip.TypeLINT, "5", true},
		{cip.TypeLINT, "-9223372036854775808", true},
		{cip.TypeULINT, "5", true},
		{cip.TypeULINT, "18446744073709551615", true},
		{cip.TypeLWORD, "9007199254740993", true},
		{cip.TypeDINT, "-5", false},
		{cip.TypeUDINT, "4294967295", false},
	} {
		typ := tc.typ.String()
		tag := fmt.Sprintf("T_%s_%d", typ, len(tc.value))
		must(t, f.tags.AddTag(tag, tc.typ))
		want := any(json.Number(tc.value))
		if tc.text {
			want = tc.value
		}
		check := func(what, out string, keys ...any) {
			t.Helper()
			if got := at(t, out, keys...); got != want {
				t.Errorf("%s of %s %s: %#v, want %#v", what, typ, tc.value, got, want)
			}
		}
		check("tag write", f.run(t, "tag", "write", "ADDR", tag, "--type", typ, "--value", tc.value, "--yes", "--format", "json").want(t, 0).stdout, "values", 0)
		check("tag write-many", f.run(t, "tag", "write-many", "ADDR", tag+"="+typ+":"+tc.value, "--yes", "--format", "json").want(t, 0).stdout, "tags", 0, "values", 0)
		check("tag read", f.run(t, "tag", "read", "ADDR", tag, "--format", "json").want(t, 0).stdout, "values", 0)
		check("tag read-many", f.run(t, "tag", "read-many", "ADDR", tag, "--format", "json").want(t, 0).stdout, "tags", 0, "values", 0)
		watch := f.run(t, "tag", "watch", "ADDR", tag, "--count", "1", "--format", "json").want(t, 0).stdout
		check("tag watch", watch, "tags", 0, "values", 0)
		if got := at(t, watch, "round"); got != json.Number("1") {
			t.Errorf("round %#v, want a number", got)
		}
		f.run(t, "tag", "read", "ADDR", tag).want(t, 0).has(t, "[0] "+tc.value+"\n")
	}
	w := f.run(t, "tag", "decode", "ADDR", "W", "--format", "json").want(t, 0).stdout
	if l, d, a := at(t, w, "fields", 0, "value"), at(t, w, "fields", 1, "value"), at(t, w, "fields", 2, "value", 1); l != "0" || d != json.Number("0") || a != json.Number("0") {
		t.Errorf("fields of a structure: %#v, %#v, %#v", l, d, a)
	}

	// An attribute with several values.
	want := []string{"1", "2", "3", "18446744073709551615"}
	wrote := f.run(t, "write", "ADDR", "@4/150/3", "--type", "ULINT", "--value", strings.Join(want, ","), "--yes", "--format", "json").want(t, 0).stdout
	read := f.run(t, "read", "ADDR", "@4/150/3", "--type", "ULINT", "--format", "json").want(t, 0).stdout
	for i := range want {
		if w, r := at(t, wrote, "value", i), at(t, read, "value", i); w != want[i] || r != want[i] {
			t.Errorf("element %d: written %#v, read %#v, want %q", i, w, r, want[i])
		}
	}
}
