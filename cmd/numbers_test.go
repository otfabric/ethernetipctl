// SPDX-License-Identifier: MIT

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A number that readers disagree about is refused wherever a number is given, before a
// connection: v0.17.0 read 0100 as the octal 64, another reader sees one hundred, and a
// command must do neither in silence.
func TestAmbiguousNumbersAreRefused(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	f.run(t, "tag", "write", "ADDR", "Count", "--type", "DINT", "--value", "0x0100", "--yes").want(t, 0)
	before := f.metrics.connects.Load()
	const hint = "without a leading zero, or as 0x hex"
	for _, n := range []string{"0100", "01", "00", "08", "0b11", "0o17", "1_000", "0x_1"} {
		for _, c := range []struct {
			code string
			args []string
		}{
			{"invalid_value", []string{"tag", "write", "ADDR", "Count", "--type", "DINT", "--value", n, "--yes"}},
			{"invalid_value", []string{"tag", "write", "ADDR", "Count", "--type", "DINT", "--value=-" + n, "--yes"}},
			{"invalid_value", []string{"tag", "write", "ADDR", "Big", "--type", "ULINT", "--value", n, "--yes"}},
			{"invalid_value", []string{"tag", "write", "ADDR", "Count", "--type", "DINT", "--value", "1," + n, "--yes"}},
			{"", []string{"tag", "write-many", "ADDR", "Count=DINT:" + n, "--yes"}},
			{"invalid_value", []string{"write", "ADDR", "@0xF5/1/8", "--type", "USINT", "--value", n, "--yes"}},
			{"invalid_value", []string{"write", "ADDR", "@0xF5/1/8", "--type", "SINT", "--value=-" + n, "--yes"}},
			{"invalid_path", []string{"write", "ADDR", "@4/" + n + "/3", "--data", "00", "--yes"}},
			{"invalid_path", []string{"assembly", "write", "ADDR", n, "--data", "00", "--yes"}},
			{"invalid_path", []string{"assembly", "read", "ADDR", n}},
			{"invalid_path", []string{"object", "ADDR", n}},
			{"invalid_path", []string{"object", "ADDR", "1", n}},
			{"invalid_path", []string{"read", "ADDR", "@" + n + "/1/7"}},
			{"invalid_path", []string{"read", "ADDR", "@1/1/" + n}},
			{"invalid_path", []string{"read", "ADDR", "@1/1/7", "--route", "1/" + n}},
			{"invalid_path", []string{"read", "ADDR", "@1/1/7", "--route", n + "/0"}},
			{"invalid_path", []string{"read", "ADDR", "@1/1/7", "--route", "1/0, 1/" + n}},
			{"invalid_path", []string{"reset", "ADDR", "--route", "1/" + n, "--yes"}},
			{"invalid_value", []string{"tag", "types", "ADDR", n}},
			{"invalid_value", []string{"forward-open", "ADDR", "--output", "150", "--input", "100", "--rpi", "10ms", "--key", "1/" + n + "/42/3.7"}},
			{"invalid_value", []string{"eds", "generate", "--vendor-id", "1", "--product-name", "x", "--assembly", n + ":8"}},
			{"invalid_value", []string{"eds", "generate", "--vendor-id", "1", "--product-name", "x", "--assembly", "100:8", "--connection", "0:100:100:" + n + ":8"}},
		} {
			r := f.run(t, append(c.args, "--format", "json")...).want(t, 3).has(t, hint)
			if _, code := r.errorCode(t); c.code != "" && code != c.code {
				t.Errorf("%v: %s", c.args, code)
			}
		}
		// A flag that is a number is a usage error.
		for _, args := range [][]string{
			{"tag", "read", "ADDR", "Values", "--count", n},
			{"forward-open", "ADDR", "--output", n, "--input", "100", "--rpi", "10ms"},
			{"forward-open", "ADDR", "--output", "150", "--input", "100", "--rpi", "10ms", "--output-size", n},
			{"reset", "ADDR", "--type", n, "--yes"},
			{"identify", "ADDR", "--port", n},
		} {
			f.run(t, args...).want(t, 2).errHas(t, hint)
		}
	}
	if n := f.metrics.connects.Load() - before; n != 0 {
		t.Errorf("%d connections", n)
	}
	if n := f.resets.Load(); n != 0 {
		t.Errorf("%d resets", n)
	}
	f.run(t, "tag", "read", "ADDR", "Count").want(t, 0).has(t, "[0] 256\n")
	// A floating-point number never was octal.
	f.run(t, "write", "ADDR", "@1/1/7", "--type", "REAL", "--value", "0100", "--yes").want(t, 6)
	// The octets of a path in hex, addresses and names are no such numbers.
	f.run(t, "read", "ADDR", "20 01 24 01 30 07").want(t, 0)
	f.run(t, "read", "ADDR", "@0x01/0x1/7", "--route", "1/0").want(t, 0)
}

// The numbers of an adapter's file and of its --assembly are read the same way. A bare
// number in YAML is YAML's to read, a text is not.
func TestModelNumbers(t *testing.T) {
	const model = `identity: {vendor_id: 1, product_code: 1, revision: "1.1", serial_number: 1, product_name: x}
logix:
  tags:
    - {name: A, type: DINT, value: %s}
`
	write := func(value string) string {
		p := filepath.Join(t.TempDir(), "m.yaml")
		must(t, os.WriteFile(p, fmt.Appendf(nil, model, value), 0o600))
		return p
	}
	for _, v := range []string{`0600`, `"0600"`, `"1,010"`, `-010`} {
		run(t, "adapter", "--listen", "127.0.0.1:0", "--config", write(v)).want(t, 3).errHas(t, "without a leading zero")
	}
	a := startAdapter(t, "--config", write(`"0x10"`))
	run(t, "tag", "read", a.addr, "A").want(t, 0).has(t, "[0] 16\n")
	for _, v := range []string{"0100:input:10", "100:input:010"} {
		run(t, "adapter", "--listen", "127.0.0.1:0", "--assembly", v).want(t, 3).errHas(t, "without a leading zero")
	}
}

// The environment is read as the flags are.
func TestEnvironmentNumbers(t *testing.T) {
	t.Setenv("ETHERNETIPCTL_PORT", "0xAF12")
	run(t, "identify", "127.0.0.1:0").want(t, 3)
	run(t, "version").want(t, 0)
	t.Setenv("ETHERNETIPCTL_PORT", "0b11")
	run(t, "version").want(t, 3).errHas(t, `ETHERNETIPCTL_PORT="0b11"`)
	t.Setenv("ETHERNETIPCTL_PORT", "044818")
	run(t, "version").want(t, 3).errHas(t, `ETHERNETIPCTL_PORT="044818"`, "without a leading zero")
}

// A REAL or LREAL is written in one notation, the one of README.md, by every command and file
// that takes one, and all of them round the text in the same way.
func TestFloatingPointNotation(t *testing.T) {
	t.Parallel()
	f := startFixture(t)
	model := func(typ, v string) []string {
		p := filepath.Join(t.TempDir(), "m.yaml")
		must(t, os.WriteFile(p, fmt.Appendf(nil, "identity: {vendor_id: 1, product_code: 1, revision: \"1.1\", serial_number: 1, product_name: x}\nlogix: {tags: [{name: A, type: %s, value: %q}]}\n", typ, v), 0o600))
		return []string{"adapter", "--config", p, "--listen", "127.0.0.1:0", "--io-address", "127.0.0.1:0", "--duration", "1ms"}
	}
	scenario := func(typ, v string) []string {
		tag := map[string]string{"REAL": "Speed", "LREAL": "Speed"}[typ]
		return []string{"adapter", "--project", adapterL5X, "--allow-any-client", "--check",
			"--scenario", scenarioFile(t, fmt.Sprintf("steps: [{at: 1s, set: [{tag: %s, type: %s, value: %q}]}]\n", tag, typ, v))}
	}
	const hint = "not a decimal number such as 5, -1.5 or 2.5e-3"
	for _, v := range []string{"1_0", "0x10", "0x1p0", "inf", "+Inf", "-infinity", "nan", ".5", "5.", "1e", ""} {
		for _, typ := range []string{"REAL", "LREAL"} {
			value := "1," + v
			for _, args := range [][]string{
				{"write", "ADDR", "@1/1/7", "--type", typ, "--value", value, "--yes"},
				{"tag", "write", "ADDR", "Speed", "--type", typ, "--value", value, "--yes"},
				{"tag", "write-many", "ADDR", "Speed=" + typ + ":" + value, "--yes"},
				model(typ, value),
				scenario(typ, value),
			} {
				r := f.run(t, args...).want(t, 3)
				if v != "" {
					r.errHas(t, hint)
				}
			}
		}
	}
	if n := f.metrics.connects.Load(); n != 0 {
		t.Errorf("%d connections", n)
	}
	for v, data := range map[string]string{"1.00000005960464477539062500001": "0100803f", "1.000000059604644775390625": "0000803f", "-0": "00000080",
		"3.40282356779733661637539395458e38": "ffff7f7f", "+007.5e0": "0000f040"} {
		if got, err := encodeForTest("REAL", v); err != nil || got != data {
			t.Errorf("write %s: %s, %v, want %s", v, got, err, data)
		}
		for _, args := range [][]string{
			{"tag", "write", "ADDR", "Speed", "--type", "REAL", "--value", v, "--yes"},
			{"tag", "write-many", "ADDR", "Speed=REAL:" + v, "--yes"},
		} {
			f.run(t, args...).want(t, 0)
			if got := f.run(t, "tag", "read", "ADDR", "Speed", "--format", "json").want(t, 0).json(t)["data"]; got != data {
				t.Errorf("%v: %v, want %s", args[:2], got, data)
			}
		}
		run(t, model("REAL", v)...).want(t, 0)
	}
}
