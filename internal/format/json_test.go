// SPDX-License-Identifier: MIT

package format

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

type Base struct {
	Name   string `json:"name"`
	Hidden string `json:"-"`
	Both   int    `json:"both"`
	secret int
}

type Other struct {
	Both  int `json:"both"`
	Plain *Base
}

type inner struct {
	Deep []int `json:"deep"`
	Name string
}

type everything struct {
	Base
	*Other
	inner
	Title    string          `json:"name"` // hides that of Base
	Any      any             `json:"any"`
	None     any             `json:"none"`
	Omitted  any             `json:"omitted,omitempty"`
	Zero     uint8           `json:"zero,omitempty"`
	False    bool            `json:"false,omitempty"`
	Struct   Base            `json:"struct,omitempty"`
	Array    [2]bool         `json:"array"`
	Empty    []string        `json:"empty"`
	Nil      []string        `json:"nil"`
	NoStruct struct{}        `json:"no_struct"`
	Octets   []byte          `json:"octets"`
	Floats   []float64       `json:"floats"`
	Small    float32         `json:"small"`
	Map      map[string]any  `json:"map"`
	NilMap   map[string]int  `json:"nil_map"`
	EmptyMap map[string]int  `json:"empty_map"`
	Numbers  map[int]string  `json:"numbers"`
	Time     time.Time       `json:"time"`
	Times    []*time.Time    `json:"times"`
	Raw      json.RawMessage `json:"raw"`
	Number   json.Number     `json:"number"`
	Uints    []uint64        `json:"uints"`
	Ints     []any           `json:"ints"`
	Option   struct {
		N int `json:"n,string"`
	} `json:"option"`
	Self []everything `json:"self,omitempty"`
}

type loop struct {
	*loop
	N int
}

// Each value is written as encoding/json writes it: the kinds, the fields that are embedded or
// left out, and the strings at every length around the part that is encoded at once.
func TestJSONIsThatOfTheStandardLibrary(t *testing.T) {
	when := time.Date(2027, 1, 1, 2, 3, 4, 5000, time.UTC)
	full := everything{
		Base: Base{Name: "base", Hidden: "h", Both: 1, secret: 2}, Other: &Other{Both: 2, Plain: &Base{Name: "p"}}, inner: inner{Deep: []int{1, -2}, Name: "n"},
		Title: "<&>\"\\\u2028\x1b\u202e\U000e0001é漢\xff", Any: Base{Name: "x"}, Array: [2]bool{true, false}, Empty: []string{}, Octets: []byte("octets"),
		Floats: []float64{0, 1.5, 1e21, 1e-7, math.MaxFloat64, -0.1}, Small: 0.1, Map: map[string]any{"b": 1, "a\n": []any{nil, "s", map[string]any{}}, "B": Other{}},
		EmptyMap: map[string]int{}, Numbers: map[int]string{2: "two", 10: "ten"}, Time: when, Times: []*time.Time{nil, &when},
		Raw: json.RawMessage(`{"a": [1, {}], "b": []}`), Number: "1.50", Uints: []uint64{math.MaxUint64}, Ints: []any{int8(-128), uint16(65535), int64(math.MinInt64), true},
	}
	full.Self = []everything{full, {Raw: json.RawMessage("null"), Number: "0"}}
	values := []any{nil, 1, "s", "", []int{}, []int(nil), &full, full, []any{full, &full}, map[string]everything{"k": full}, (*everything)(nil), loop{N: 1}, &loop{loop: &loop{}}, json.Number("7"), &when}
	for _, n := range []int{stringPart - 1, stringPart, stringPart + 1, stringPart + 2, 3*stringPart + 1, 2 * partSize} {
		for _, s := range []string{"a", "é", "漢", "\U0001F600", "\xff", "\x80", "\xe6\xbc", "<", "a\u202e"} {
			for _, first := range []string{"", "x", "xy", "xyz"} {
				values = append(values, first+strings.Repeat(s, n/len(s)+1))
			}
		}
	}
	for i, v := range values {
		for _, compact := range []bool{false, true} {
			var want, got bytes.Buffer
			enc := json.NewEncoder(&want)
			if !compact {
				enc.SetIndent("", "  ")
			}
			if err := enc.Encode(v); err != nil {
				t.Fatal(err)
			}
			if err := WriteJSON(&got, v, compact); err != nil || !bytes.Equal(got.Bytes(), escapeJSON(want.Bytes())) {
				t.Errorf("value %d, compact %t: %v\n%.3000s\nwant\n%.3000s", i, compact, err, got.String(), want.String())
			}
		}
	}
}

// A value without a JSON writes nothing, however much comes before the part that has none, and
// has the error of encoding/json.
func TestValueWithoutJSONWritesNothing(t *testing.T) {
	long := strings.Repeat("a", 3*partSize)
	for _, bad := range []any{math.NaN(), math.Inf(1), make(chan int), func() {}, badJSON{}, map[string]any{"x": math.NaN()}, map[bool]int{true: 1}, struct {
		N float64 `json:",string"`
	}{math.NaN()}} {
		for _, before := range []string{"", long} {
			var w bytes.Buffer
			err := WriteJSON(&w, []any{before, bad}, false)
			var typ *json.UnsupportedTypeError
			var value *json.UnsupportedValueError
			var own *json.MarshalerError
			if !errors.As(err, &typ) && !errors.As(err, &value) && !errors.As(err, &own) || w.Len() != 0 {
				t.Errorf("%T after %d: %v, %d octets written", bad, len(before), err, w.Len())
			}
		}
	}
}

type badJSON struct{}

func (badJSON) MarshalJSON() ([]byte, error) { return nil, errors.New("none") }

// A long string is encoded in parts, and is what it is in one: whatever octets stand at the end of
// a part, those of no character included.
func TestStringInParts(t *testing.T) {
	rnd := rand.New(rand.NewPCG(27, 1))
	atoms := []string{"a", "b", "é", "漢", "\U0001F600", "\x80", "\xbf", "\xff", "\xe6", "\xe6\xbc", "\xf0\x9f\x98", "<", "\x7f", "\u009b", "\n", "\ufffd"}
	check := func(s string) {
		t.Helper()
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := WriteJSON(&got, s, true); err != nil || got.String() != string(escapeJSON(b))+"\n" {
			t.Fatalf("%q at the end of the first part", s[stringPart-8:stringPart+8])
		}
	}
	// The one that the rule is for: a whole character across the end, with stray octets after it.
	for back := range 8 {
		check(strings.Repeat("a", stringPart-back) + "\U0001F600\x80\x80\x80\x80" + strings.Repeat("a", stringPart))
	}
	for range 3000 {
		var b strings.Builder
		b.WriteString(strings.Repeat("a", stringPart-12+rnd.IntN(8)))
		for range 12 {
			b.WriteString(atoms[rnd.IntN(len(atoms))])
		}
		if b.Len() < stringPart+8 {
			b.WriteString("........")
		}
		check(b.String())
	}
	for range 50 { // and at every later end
		var b strings.Builder
		for b.Len() < 5*stringPart {
			b.WriteString(atoms[rnd.IntN(len(atoms))])
		}
		check(b.String())
	}
}

// What a terminal takes for a command is escaped wherever it stands in a document: in a string, a
// key and a value of a map, and what encoding/json alone encodes. The reader gets what was there.
func TestJSONEscapesControls(t *testing.T) {
	const odd = "a\x7fb\u009b2Jc\x1b"
	doc := map[string]any{"string": odd, "map": map[string]string{odd: odd}, "raw": json.RawMessage(`{"` + "a\x7f\u009b" + `": "` + "b\x7f\u009b" + `"}`), "list": []any{odd}}
	for _, compact := range []bool{false, true} {
		var b bytes.Buffer
		if err := WriteJSON(&b, doc, compact); err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(b.String(), "\x7f\u009b\x1b") {
			t.Errorf("%q", b.String())
		}
		var back map[string]any
		if err := json.Unmarshal(b.Bytes(), &back); err != nil || back["string"] != odd || back["map"].(map[string]any)[odd] != odd {
			t.Errorf("%v, %v", err, back)
		}
	}
}

// A part is as long as it can be: it is shorter only for a character that stands across its end.
func TestAPartOfAString(t *testing.T) {
	for s, want := range map[string]int{
		"": 0, "abcdef": 6, "abcdefgh": 8, "abcdefghi": 8,
		"abcdef\u00e9i": 8, "abcdefg\u00e9": 7, // two octets
		"abcde\u20aci": 8, "abcdef\u20ac": 6, "abcdefg\u20ac": 7, // three
		"abcd\U0001f600i": 8, "abcde\U0001f600": 5, "abcdefg\U0001f600": 7, // four
		"abcdefg\xf0\x9f": 8, "abcde\x80\x80\x80\x80": 8, // no characters
	} {
		if got := partOf(s, 8); got != want {
			t.Errorf("%q: %d, want %d", s, got, want)
		}
	}
}
