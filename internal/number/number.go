// SPDX-License-Identifier: MIT

// Package number reads the integers of the command line, of the environment and of the
// adapter's files.
//
// An integer is decimal, or hex with the prefix 0x. Digits after a leading zero stay
// decimal: 0100 is one hundred, and not the octal 64 that Go's own syntax makes of it. What
// other forms Go's syntax has (0b, 0o, digits separated by "_") are no numbers here.
package number

import (
	"errors"
	"strconv"
	"strings"
)

// Uint reads an unsigned integer of at most bits bits. Its errors are those of
// [strconv.ParseUint].
func Uint(s string, bits int) (uint64, error) {
	digits, base := prefix(s)
	v, err := strconv.ParseUint(digits, base, bits)
	return v, named(err, s)
}

// Int reads an integer of at most bits bits, with an optional sign before its digits or its
// prefix (-5, -0x5). Its errors are those of [strconv.ParseInt].
func Int(s string, bits int) (int64, error) {
	sign, rest := "+", s
	if s != "" && (s[0] == '-' || s[0] == '+') {
		sign, rest = s[:1], s[1:]
	}
	digits, base := prefix(rest)
	v, err := strconv.ParseInt(sign+digits, base, bits)
	return v, named(err, s)
}

// Ambiguous tells whether s is a number that readers disagree about: one that Go's syntax
// takes for another number than this package does, or that it takes and this package does
// not. go-ethernetip reads the numbers of a path and of a route by Go's syntax.
func Ambiguous(s string) bool {
	if len(s) > 1 && s[0] == '0' && strings.Trim(s, "0123456789") == "" {
		return true
	}
	theirs, err := strconv.ParseUint(s, 0, 64)
	if err != nil {
		return false
	}
	ours, err := Uint(s, 64)
	return err != nil || ours != theirs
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
