// SPDX-License-Identifier: MIT

// Package number reads the numbers of the command line, of the environment and of the
// adapter's files.
//
// An integer is decimal, or hex with the prefix 0x. A decimal number with a leading zero is
// refused: 0100 is one hundred to one reader and the octal 64 to another, Go's own syntax and
// ethernetipctl before v0.18.0 among them. So are the other forms of Go's syntax (0b, 0o,
// digits separated by "_").
//
// A floating-point number is decimal: an optional sign, digits, and a fraction and an exponent
// where there are any (5, -1.5, 2.5e-3). A leading zero changes nothing there. The other
// forms of Go's syntax are refused: hex, "_", "inf", "nan", no digit on a side of the point.
package number

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// ErrAmbiguous is the error of a number that readers disagree about.
var ErrAmbiguous = errors.New("not clear: write it in decimal without a leading zero, or as 0x hex")

// ErrNotation is the error of a floating-point number in another notation than the one of this
// package.
var ErrNotation = errors.New("not a decimal number such as 5, -1.5 or 2.5e-3")

var decimal = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// Float reads a floating-point number, rounded once to the nearest one of bits bits (32 or
// 64), to even in the middle. Its errors are ErrNotation, and that of [strconv.ParseFloat]
// for a number beyond the largest.
func Float(s string, bits int) (float64, error) {
	if !decimal.MatchString(s) {
		return 0, ErrNotation
	}
	return strconv.ParseFloat(s, bits)
}

// Uint reads an unsigned integer of at most bits bits. Its errors are ErrAmbiguous and those
// of [strconv.ParseUint].
func Uint(s string, bits int) (uint64, error) {
	if Ambiguous(s) {
		return 0, ErrAmbiguous
	}
	digits, base := prefix(s)
	v, err := strconv.ParseUint(digits, base, bits)
	return v, named(err, s)
}

// Int reads an integer of at most bits bits, with an optional sign before its digits or its
// prefix (-5, -0x5). Its errors are ErrAmbiguous and those of [strconv.ParseInt].
func Int(s string, bits int) (int64, error) {
	if Ambiguous(s) {
		return 0, ErrAmbiguous
	}
	sign, rest := split(s)
	digits, base := prefix(rest)
	v, err := strconv.ParseInt(sign+digits, base, bits)
	return v, named(err, s)
}

// Ambiguous tells whether s, with or without a sign, is a number that readers disagree
// about: one in decimal digits with a leading zero, or one that only Go's syntax has.
func Ambiguous(s string) bool {
	_, s = split(s)
	if len(s) > 1 && s[0] == '0' && strings.Trim(s, "0123456789") == "" {
		return true
	}
	if _, err := strconv.ParseUint(s, 0, 64); err != nil {
		return false
	}
	digits, base := prefix(s)
	_, err := strconv.ParseUint(digits, base, 64)
	return err != nil
}

// Hint is what to add to a message that refuses one of parts as a number: why, when it is
// ambiguous, and nothing otherwise.
func Hint(parts ...string) string {
	for _, p := range parts {
		if p = strings.TrimSpace(p); Ambiguous(p) {
			return ": " + strconv.Quote(p) + " is " + ErrAmbiguous.Error()
		}
	}
	return ""
}

// split returns the sign of s, "+" without one, and the rest.
func split(s string) (sign, rest string) {
	if s != "" && (s[0] == '-' || s[0] == '+') {
		return s[:1], s[1:]
	}
	return "+", s
}

func prefix(s string) (digits string, base int) {
	if len(s) > 1 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		return s[2:], 16
	}
	return s, 10
}

// named makes an error name the text as it was given.
func named(err error, s string) error {
	if e, ok := errors.AsType[*strconv.NumError](err); ok {
		e.Num = s
	}
	return err
}
