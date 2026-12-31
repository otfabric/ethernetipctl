// SPDX-License-Identifier: MIT

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/otfabric/go-ethernetip/server"
)

// A leading zero does not make a number octal: 0100 is one hundred wherever a number is
// given, and what is written is what a reader of the command line sees.
func TestLeadingZerosAreDecimal(t *testing.T) {
	f := startFixture(t)
	for _, c := range []struct {
		typ, value, want string
	}{{"DINT", "0100", "100"}, {"DINT", "-0100", "-100"}, {"DINT", "0x0100", "256"}} {
		f.run(t, "tag", "write", "ADDR", "Count", "--type", c.typ, "--value", c.value, "--yes").want(t, 0)
		f.run(t, "tag", "read", "ADDR", "Count").want(t, 0).has(t, "[0] "+c.want+"\n")
	}
	f.run(t, "tag", "write", "ADDR", "Big", "--type", "ULINT", "--value", "010", "--yes").want(t, 0)
	f.run(t, "tag", "read", "ADDR", "Big").want(t, 0).has(t, "[0] 10\n")
	f.run(t, "tag", "write-many", "ADDR", "Count=DINT:0200", "--yes").want(t, 0).has(t, "200")
	f.run(t, "write", "ADDR", "@0xF5/1/8", "--type", "USINT", "--value", "010", "--yes").want(t, 0).has(t, "0a")

	// Instances, classes, template IDs, counts and sizes.
	_, err := f.srv.AddAssembly(64, server.AssemblyInput, 1) // what 0100 is in octal
	must(t, err)
	f.run(t, "assembly", "read", "ADDR", "0100").want(t, 0).has(t, "Read @4/100/3")
	f.run(t, "object", "ADDR", "0x01", "01").want(t, 0)
	f.run(t, "tag", "types", "ADDR", "0291").want(t, 0).has(t, "Motor") // 0x123
	f.run(t, "tag", "read", "ADDR", "Values", "--count", "010").want(t, 0).has(t, "[9]")
	f.run(t, "forward-open", "ADDR", "--config", "0151", "--output", "0150", "--input", "0100", "--output-size", "032", "--input-size", "0x20",
		"--rpi", "10ms", "--key", "01/012/042/3.7").want(t, 0).has(t, "[point 150] [point 100]")

	eds := run(t, "eds", "generate", "--vendor-id", "010", "--product-name", "x", "--assembly", "0100:010", "--assembly", "0152:0", "--connection", "0:0152:0100:0:010").want(t, 0)
	eds.has(t, "VendCode = 10;", "Assem100")
	if strings.Contains(eds.stdout, "Assem64") {
		t.Error("an octal instance")
	}
}

// The other notations of Go's syntax are no numbers, and a path or a route with a number that
// is read in two ways is refused: always before a connection.
func TestNumbersThatAreNotClear(t *testing.T) {
	f := startFixture(t)
	before := f.metrics.connects.Load()
	for _, v := range []string{"0b11", "0o17", "1_000", "0x_1"} {
		f.run(t, "tag", "write", "ADDR", "Count", "--type", "DINT", "--value", v, "--yes").want(t, 3)
		f.run(t, "assembly", "read", "ADDR", v).want(t, 3)
		f.run(t, "tag", "read", "ADDR", "Values", "--count", v).want(t, 2)
		f.run(t, "forward-open", "ADDR", "--output", v, "--input", "100", "--rpi", "10ms").want(t, 2)
	}
	for _, args := range [][]string{
		{"read", "ADDR", "@1/01/7"}, {"read", "ADDR", "@01/1/7"}, {"read", "ADDR", "@1/1/0b111"},
		{"write", "ADDR", "@4/0100/3", "--data", "00", "--yes"},
		{"read", "ADDR", "@1/1/7", "--route", "1/010"}, {"read", "ADDR", "@1/1/7", "--route", "01/0"},
		{"read", "ADDR", "@1/1/7", "--route", "1/0, 1/00"},
	} {
		r := f.run(t, append(args, "--format", "json")...).want(t, 3).has(t, "is not clear")
		if _, code := r.errorCode(t); code != "invalid_path" {
			t.Errorf("%v: %s", args, code)
		}
	}
	if n := f.metrics.connects.Load() - before; n != 0 {
		t.Errorf("%d connections", n)
	}
	// The octets of a path in hex, addresses and names are no such numbers.
	f.run(t, "read", "ADDR", "20 01 24 01 30 07").want(t, 0)
	f.run(t, "read", "ADDR", "@0x01/0x1/7", "--route", "1/0").want(t, 0)
}

// The numbers of an adapter's file and of its --assembly are read the same way. A bare
// number in YAML is YAML's to read, a text is not.
func TestModelNumbers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.yaml")
	must(t, os.WriteFile(p, []byte(`identity: {vendor_id: 1, product_code: 1, revision: "1.1", serial_number: 1, product_name: x}
logix:
  tags:
    - {name: A, type: DINT, value: 0600}
    - {name: B, type: UDINT, value: "0600,0x10", dims: [2]}
`), 0o600))
	a := startAdapter(t, "--config", p)
	run(t, "tag", "read", a.addr, "A").want(t, 0).has(t, "[0] 600\n")
	run(t, "tag", "read", a.addr, "B", "--count", "2").want(t, 0).has(t, "[0] 600", "[1] 16")

	b := startAdapter(t, "--assembly", "0100:input:010")
	run(t, "assembly", "read", b.addr, "100").want(t, 0).has(t, "10 octets")
}

// The environment is read as the flags are.
func TestEnvironmentNumbers(t *testing.T) {
	t.Setenv("ETHERNETIPCTL_PORT", "0xAF12")
	run(t, "identify", "127.0.0.1:0").want(t, 3)
	run(t, "version").want(t, 0)
	t.Setenv("ETHERNETIPCTL_PORT", "0b11")
	run(t, "version").want(t, 3).errHas(t, `ETHERNETIPCTL_PORT="0b11"`)
}
