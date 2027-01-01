// SPDX-License-Identifier: MIT

package number

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestUint(t *testing.T) {
	for in, want := range map[string]uint64{
		"0": 0, "42": 42, "0x10": 16, "0X1f": 31, "0x0010": 16,
		"18446744073709551615": math.MaxUint64, "0xFFFFFFFFFFFFFFFF": math.MaxUint64,
	} {
		if got, err := Uint(in, 64); err != nil || got != want {
			t.Errorf("Uint(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0x", "+1", "-1", "0x+1", "0x-1", " 1", "1 ", "1.0", "1e3", "ten"} {
		if v, err := Uint(in, 64); !errors.Is(err, strconv.ErrSyntax) || !strings.Contains(err.Error(), strconv.Quote(in)) {
			t.Errorf("Uint(%q) = %d, %v, want a syntax error that names it", in, v, err)
		}
	}
	if _, err := Uint("0x100", 8); !errors.Is(err, strconv.ErrRange) || !strings.Contains(err.Error(), `"0x100"`) {
		t.Errorf("0x100 in 8 bits: %v", err)
	}
}

func TestInt(t *testing.T) {
	for in, want := range map[string]int64{
		"0": 0, "-0": 0, "-100": -100, "+7": 7, "-0x10": -16, "+0x10": 16,
		"-9223372036854775808": math.MinInt64, "-0x8000000000000000": math.MinInt64, "9223372036854775807": math.MaxInt64,
	} {
		if got, err := Int(in, 64); err != nil || got != want {
			t.Errorf("Int(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "-", "+", "--1", "+-1", "0x-5", "0x+5", "-0x", "-0x-5", "- 1"} {
		if v, err := Int(in, 64); !errors.Is(err, strconv.ErrSyntax) {
			t.Errorf("Int(%q) = %d, %v, want a syntax error", in, v, err)
		}
	}
	if _, err := Int("-129", 8); !errors.Is(err, strconv.ErrRange) {
		t.Errorf("-129 in 8 bits: %v", err)
	}
}

func TestAmbiguous(t *testing.T) {
	for in, want := range map[string]bool{
		"0": false, "7": false, "100": false, "0x10": false, "192.168.1.10": false, "plc_1": false, "": false,
		"00": true, "010": true, "08": true, "0b11": true, "0o17": true, "1_0": true, "0x1_0": true, "0x_1": true,
		"-010": true, "+01": true, "-0b1": true, "-1_0": true, "-10": false, "-0x10": false, "-": false, "1.010": false,
	} {
		if got := Ambiguous(in); got != want {
			t.Errorf("Ambiguous(%q) = %v, want %v", in, got, want)
		}
		_, uerr := Uint(in, 64)
		_, ierr := Int(in, 64)
		if errors.Is(uerr, ErrAmbiguous) != want || errors.Is(ierr, ErrAmbiguous) != want {
			t.Errorf("%q: Uint %v, Int %v", in, uerr, ierr)
		}
		if got := Hint("1", " "+in+" "); (got != "") != want || want && !strings.Contains(got, strconv.Quote(in)) {
			t.Errorf("Hint(%q) = %q", in, got)
		}
	}
}

// Float takes the notation of the document and no other, and rounds the text once.
func TestFloat(t *testing.T) {
	for in, want := range map[string]float64{
		"0": 0, "5": 5, "+5": 5, "-1.5": -1.5, "007.50": 7.5, "2.5e-3": 0.0025, "1E3": 1000, "1e+03": 1000, "0.1": 0.1,
		"1.7976931348623157e308": math.MaxFloat64, "1e-400": 0,
	} {
		if got, err := Float(in, 64); err != nil || got != want {
			t.Errorf("Float(%q) = %v, %v, want %v", in, got, err, want)
		}
	}
	if v, err := Float("-0", 64); err != nil || !math.Signbit(v) {
		t.Errorf("-0: %v, %v", v, err)
	}
	for _, in := range []string{"", "+", "-", ".", ".5", "5.", "-.5", "1e", "1e+", "e3", "1_0", "1_000.5", "0x10", "0x1p0", "0x1.8p1", "0b1", "0o7",
		"inf", "+Inf", "-inf", "infinity", "nan", "NaN", "--1", "1,5", "1.5.2", " 1", "1 ", "1.5f", "1.5\n", "\u0661"} {
		if v, err := Float(in, 64); !errors.Is(err, ErrNotation) {
			t.Errorf("Float(%q) = %v, %v, want ErrNotation", in, v, err)
		}
	}
	for _, c := range []struct {
		in   string
		bits int
	}{{"1e309", 64}, {"340282356779733661637539395458142568448", 32}, {"1e39", 32}} {
		if v, err := Float(c.in, c.bits); !errors.Is(err, strconv.ErrRange) {
			t.Errorf("Float(%q, %d) = %v, %v, want a range error", c.in, c.bits, v, err)
		}
	}
	// Just above the middle of 1 and the next float32, and just below the middle of the
	// largest and the first beyond it: a float64 holds neither.
	for in, want := range map[string]float32{
		"1.00000005960464477539062500001": math.Nextafter32(1, 2), "1.000000059604644775390625": 1,
		"3.40282356779733661637539395458e38": math.MaxFloat32,
	} {
		if got, err := Float(in, 32); err != nil || float32(got) != want || got != float64(want) {
			t.Errorf("Float(%q, 32) = %v, %v, want %v", in, got, err, want)
		}
	}
}
