// SPDX-License-Identifier: MIT

package config

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/otfabric/ethernetipctl/internal/number"
)

var durationType = reflect.TypeFor[time.Duration]()

// uintFlag and intFlag are the numeric flags: they read decimal numbers and 0x hex as
// package number does. pflag's own flags take Go's syntax, in which 0150 is 104 and so
// another assembly instance than the 150 that a device's manual names.
type (
	uintFlag struct{ v reflect.Value }
	intFlag  struct{ v reflect.Value }
)

func (f uintFlag) Set(s string) error {
	v, err := number.Uint(s, f.v.Type().Bits())
	if err == nil {
		f.v.SetUint(v)
	}
	return err
}

func (f uintFlag) String() string {
	if !f.v.IsValid() {
		return "0" // the zero value, which pflag compares a default with
	}
	return strconv.FormatUint(f.v.Uint(), 10)
}

func (f uintFlag) Type() string { return f.v.Kind().String() }

// Set reads an int in 64 bits and keeps it within the range of int, which has 32 bits on
// some platforms: a value beyond it is then refused by the range check of its field, as on
// a 64-bit platform.
func (f intFlag) Set(s string) error {
	bits := f.v.Type().Bits()
	if f.v.Kind() == reflect.Int {
		bits = 64
	}
	v, err := number.Int(s, bits)
	if err != nil {
		return err
	}
	if f.v.Kind() == reflect.Int {
		v = max(min(v, math.MaxInt), math.MinInt)
	}
	f.v.SetInt(v)
	return nil
}

func (f intFlag) String() string {
	if !f.v.IsValid() {
		return "0"
	}
	return strconv.FormatInt(f.v.Int(), 10)
}

func (f intFlag) Type() string { return f.v.Kind().String() }

// RegisterFlags binds cobra flags to tagged fields on cfg (pointer to struct).
// Bool, string and duration fields use reflect.Value.Addr().Interface().(*T) with the matching
// pflag *Var function, numbers uintFlag and intFlag. Supported kinds: string, bool, []string,
// uint8–uint64, int, int8–int64, uint and time.Duration.
func RegisterFlags(cmd *cobra.Command, cfg any) {
	RegisterFlagSet(cmd.Flags(), cfg)
}

// RegisterFlagSet is [RegisterFlags] on a flag set: the root's persistent flags.
func RegisterFlagSet(fs *pflag.FlagSet, cfg any) {
	v := reflect.ValueOf(cfg).Elem()
	t := v.Type()

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		flagName := field.Tag.Get("flag")
		desc := field.Tag.Get("desc")
		envVar := field.Tag.Get("env")

		if field.Anonymous {
			RegisterFlagSet(fs, v.Field(i).Addr().Interface())
			continue
		}

		if flagName == "" {
			continue
		}

		if envVar != "" {
			desc = fmt.Sprintf("%s [env: %s]", desc, envVar)
		}

		fv := v.Field(i)
		if field.Type == durationType {
			fs.DurationVar(fv.Addr().Interface().(*time.Duration), flagName, time.Duration(fv.Int()), desc)
			continue
		}
		switch field.Type.Kind() {
		case reflect.String:
			fs.StringVar(fv.Addr().Interface().(*string), flagName, fv.String(), desc)
		case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uint:
			fs.Var(uintFlag{fv}, flagName, desc)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			fs.Var(intFlag{fv}, flagName, desc)
		case reflect.Bool:
			fs.BoolVar(fv.Addr().Interface().(*bool), flagName, fv.Bool(), desc)
		case reflect.Slice:
			if field.Type.Elem().Kind() != reflect.String {
				panic(fmt.Sprintf("config.RegisterFlags: field %s: flag %q only supports []string slices", field.Name, flagName))
			}
			var cur []string
			if !fv.IsNil() {
				cur = fv.Interface().([]string)
			}
			if field.Tag.Get("split") == "no" {
				fs.StringArrayVar(fv.Addr().Interface().(*[]string), flagName, cur, desc)
				continue
			}
			fs.StringSliceVar(fv.Addr().Interface().(*[]string), flagName, cur, desc)
		default:
			panic(fmt.Sprintf("config.RegisterFlags: field %s (%s) has flag %q but unsupported reflect.Kind %s — add a case or remove the flag tag",
				field.Name, field.Type.String(), flagName, field.Type.Kind()))
		}
	}
}
