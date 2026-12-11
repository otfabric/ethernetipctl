// SPDX-License-Identifier: MIT

package eip

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/otfabric/go-ethernetip/cip"
)

// FuzzDecode feeds Decode what a device answers. Data decoded as a named type
// must reach the output: JSON has no NaN, and a value that cannot be encoded
// would turn a good answer into a failure.
func FuzzDecode(f *testing.F) {
	for _, name := range ValueTypes {
		t, err := ParseType(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(uint16(t), []byte{1, 2, 3, 4, 5, 6, 7, 8})
		f.Add(uint16(t), []byte{0xFF, 0xFF, 0xFF, 0x7F})
		f.Add(uint16(t), []byte{})
	}
	f.Fuzz(func(t *testing.T, typ uint16, data []byte) {
		dt, err := ParseType(ValueTypes[int(typ)%len(ValueTypes)])
		if err != nil {
			t.Fatal(err)
		}
		v, err := Decode(dt, data)
		if err != nil {
			return
		}
		if _, err := json.Marshal(v); err != nil {
			t.Fatalf("%s % x: %v does not encode: %v", dt, data, v, err)
		}
	})
}

// FuzzDecodeAnyType feeds Decode a type a device named on the wire, which
// need not be one ethernetipctl knows.
func FuzzDecodeAnyType(f *testing.F) {
	f.Add(uint16(0xC3), []byte{1, 2})
	f.Add(uint16(0), []byte{1})
	f.Add(uint16(0xFFFF), []byte{1, 2, 3})
	f.Fuzz(func(t *testing.T, typ uint16, data []byte) {
		dt := cip.DataType(typ)
		_, err := Decode(dt, data)
		if err == nil && (!Decodable(dt) || dt.Size() == 0 && !dt.IsString()) {
			t.Fatalf("type 0x%04X (%s) decoded % x", typ, dt, data)
		}
	})
}

// A type outside ValueTypes used to be decoded as 8-octet values: with fewer octets the
// read failed, the reader did not advance, and Decode appended values without end
// (ITIME, 0xD8, with 4 octets: the nightly fuzz run of 2026-12-11).
func TestDecodeUnsupportedTypeIsRefused(t *testing.T) {
	for _, dt := range []cip.DataType{cip.TypeITIME, 0xCF, 0xD7} { // ITIME, DATE_AND_TIME, LTIME
		if v, err := Decode(dt, []byte{0, 0, 0, 0, 0, 0, 0, 0}); err == nil {
			t.Errorf("%s decoded as %v", dt, v)
		}
	}
	for _, name := range ValueTypes {
		dt, err := ParseType(name)
		if err != nil || !Decodable(dt) {
			t.Errorf("%s: %v, decodable %v", name, err, Decodable(dt))
		}
	}
}

// Every fixed-size type of ValueTypes decodes k values from k*size octets: decodeOne reads
// exactly one value's size, which is what Decode's bounded loop relies on.
func TestDecodeReadsWholeValues(t *testing.T) {
	for _, name := range ValueTypes {
		dt, err := ParseType(name)
		if err != nil {
			t.Fatal(err)
		}
		size := dt.Size()
		if dt.IsString() {
			continue
		}
		if size == 0 {
			t.Fatalf("%s has no fixed size: Decode would divide by zero", name)
		}
		for _, k := range []int{1, 3} {
			v, err := Decode(dt, make([]byte, k*size))
			if err != nil {
				t.Fatalf("%s, %d value(s): %v", name, k, err)
			}
			if vs, ok := v.([]any); k > 1 && (!ok || len(vs) != k) {
				t.Errorf("%s: %d octets decoded as %v, want %d values", name, k*size, v, k)
			}
		}
		// The reader's position after one value is its size.
		r := cip.NewReader(make([]byte, size+1))
		decodeOne(dt, r)
		if r.Err() != nil || r.Offset() != size {
			t.Errorf("%s: decodeOne read %d octets (%v), want %d", name, r.Offset(), r.Err(), size)
		}
	}
}

// A type without a size used to divide by zero.
func TestDecodeTypeWithoutSize(t *testing.T) {
	if v, err := Decode(cip.DataType(0xFF), []byte{1, 2}); err == nil {
		t.Fatalf("decoded %v", v)
	}
}

// FuzzParseHex: the octets survive a round trip through Hex.
func FuzzParseHex(f *testing.F) {
	for _, s := range []string{"0a00", "0a 00", "0x0a00", "0a:00", "0", "zz", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		b, err := ParseHex(s)
		if err != nil {
			return
		}
		again, err := ParseHex(Hex(b))
		if err != nil || !bytes.Equal(b, again) {
			t.Fatalf("%q: % x, then % x, %v", s, b, again, err)
		}
	})
}

// FuzzParsePaths feeds the path, route and class syntaxes.
func FuzzParsePaths(f *testing.F) {
	for _, s := range []string{"@1/1/7", "@0x04/100/3", "20 04 24 64", "1,0", "backplane/0", "identity", "@1", "@/", "0x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = ParseAttributePath(s)
		_, _ = ParseRoute(s)
		_, _ = ParseClass(s)
	})
}
