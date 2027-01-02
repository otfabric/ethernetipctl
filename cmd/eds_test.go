// SPDX-License-Identifier: MIT

package cmd

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/otfabric/go-ethernetip/eds"
	"github.com/otfabric/go-ethernetip/server"
)

const adapterEDS = "../testdata/otfabric_adapter.eds"

func TestEDSInspectAndValidate(t *testing.T) {
	run(t, "eds", "inspect", adapterEDS).want(t, 0).has(t, `"e2e adapter" rev 3.7, vendor 65535 (OT Fabric)`, "catalog:        OTF-EIP-1",
		`Param2   "Speed setpoint"`, `Assem151 "Configuration"          instance 151  10 octets, 5 members`, `Connection1  "Exclusive owner"`)
	m := run(t, "eds", "inspect", adapterEDS, "--format", "json").want(t, 0).json(t)
	if len(m["params"].([]any)) != 5 || len(m["assemblies"].([]any)) != 5 || len(m["connections"].([]any)) != 3 {
		t.Errorf("inspect json: %v", m)
	}
	run(t, "eds", "inspect", adapterEDS, "--format", "table").want(t, 0).has(t, "KIND", "connection", "Exclusive owner")

	run(t, "eds", "validate", adapterEDS).want(t, 0).has(t, "valid, 0 error(s), 0 warning(s)")
	run(t, "eds", "validate", adapterEDS, "--format", "table").want(t, 0).has(t, "SEVERITY")
	// A file with errors: the report is written, and the exit code is 3.
	r := run(t, "eds", "validate", "../testdata/invalid.eds").want(t, 3).has(t, "INVALID, 4 error(s), 1 warning(s)", "ProdCode")
	if r.stderr != "" {
		t.Errorf("stderr: %s", r.stderr)
	}
	m = run(t, "eds", "validate", "../testdata/invalid.eds", "--format", "json").want(t, 3).json(t)
	if m["valid"] != false || m["errors"] != 4.0 {
		t.Errorf("validate json: %v", m)
	}
	run(t, "eds", "inspect", "../testdata/invalid.eds").want(t, 3).errHas(t, "run eds validate")
	r = run(t, "eds", "validate", "../testdata/garbage.eds", "--format", "json").want(t, 3)
	if kind, code := r.errorCode(t); kind != "invalid_input" || code != "invalid_eds" {
		t.Errorf("garbage: %s %s", kind, code)
	}
	r = run(t, "eds", "inspect", "no/such/file.eds", "--format", "json").want(t, 3)
	if _, code := r.errorCode(t); code != "input_file_open_failed" {
		t.Errorf("missing file: %s", code)
	}
	run(t, "eds", "inspect").want(t, 2)
}

func TestEDSCodegen(t *testing.T) {
	r := run(t, "eds", "codegen", adapterEDS, "--package", "adapter").want(t, 0).has(t, "package adapter", "DO NOT EDIT")
	dir := t.TempDir()
	out := filepath.Join(dir, "device.go")
	m := run(t, "eds", "codegen", adapterEDS, "--package", "adapter", "--output", out, "--format", "json").want(t, 0).json(t)
	if m["kind"] != "go" || m["output"] != out || int(m["bytes"].(float64)) != len(r.stdout) {
		t.Errorf("codegen file: %v", m)
	}
	data, err := os.ReadFile(out)
	if err != nil || string(data) != r.stdout {
		t.Errorf("the file is not the source: %v", err)
	}
	run(t, "eds", "codegen", adapterEDS, "--output", out).want(t, 3).errHas(t, "pass --force")
	run(t, "eds", "codegen", adapterEDS, "--output", out, "--force").want(t, 0).has(t, "wrote "+out, "sha256")
	run(t, "eds", "codegen", adapterEDS, "--output", out, "--force", "--format", "table").want(t, 0).has(t, "OUTPUT")
	run(t, "eds", "codegen", adapterEDS, "--output", filepath.Join(dir, "no", "dir.go")).want(t, 10)
	run(t, "eds", "codegen", adapterEDS, "--package", "9bad").want(t, 3)
	run(t, "eds", "codegen", adapterEDS, "--package", "").want(t, 3)
	run(t, "eds", "codegen", "../testdata/invalid.eds").want(t, 3)
	run(t, "eds", "codegen", "../testdata/garbage.eds").want(t, 3)
	run(t, "eds", "codegen", adapterEDS, "--format", "xml").want(t, 3)
	if code := Run(t.Context(), []string{"eds", "codegen", adapterEDS}, failingWriter{}, &syncBuffer{}); code != 10 {
		t.Errorf("unwritable stdout: %d", code)
	}
}

func TestEDSGenerate(t *testing.T) {
	flags := []string{"eds", "generate", "--vendor-id", "65535", "--vendor-name", "OT Fabric", "--product-name", "My adapter", "--product-code", "7",
		"--revision", "2.3", "--assembly", "100:32:Input", "--assembly", "150:32", "--assembly", "151:10:Config", "--assembly", "152:0:Heartbeat",
		"--connection", "151:150:100:32:32:20ms:Exclusive Owner", "--connection", "0:152:100:0:32", "--date", "2026-01-02", "--description", "test"}
	r := run(t, flags...).want(t, 0).has(t, "[Device]", `ProdName = "My adapter";`, "MajRev = 2;", "CreateDate = 01-02-2026;")
	f, err := eds.ParseString(r.stdout)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range eds.Validate(f) {
		if i.Severity == eds.Error {
			t.Errorf("the generated EDS has an error: %v", i)
		}
	}
	// The same flags give the same file.
	if again := run(t, flags...).want(t, 0); again.stdout != r.stdout {
		t.Error("eds generate is not deterministic with --date")
	}

	dir := t.TempDir()
	out := filepath.Join(dir, "device.eds")
	run(t, append(flags, "--output", out)...).want(t, 0).has(t, "wrote "+out+" (eds,")
	run(t, "eds", "validate", out).want(t, 0)
	run(t, append(flags, "--output", out)...).want(t, 3)

	// From a device: the identity of the fixture.
	fx := startFixture(t)
	r = run(t, "eds", "generate", "--from-device", fx.addr, "--assembly", "100:32", "--date", "2026-01-02T03:04:05Z").want(t, 0)
	r.has(t, `ProdName = "test adapter";`, "ProdCode = 42;", "MajRev = 3;", "MinRev = 7;", `VendName = "Rockwell Automation/Allen-Bradley";`)
	run(t, "eds", "generate", "--from-device", refusedAddr(t)).want(t, 4)
	run(t, "eds", "generate", "--from-device", "300.1.1.1").want(t, 3)

	for _, args := range [][]string{
		{},
		{"--vendor-id", "1"},
		{"--vendor-id", "1", "--product-name", "x", "--revision", "1"},
		{"--vendor-id", "1", "--product-name", "x", "--revision", "0.1"},
		{"--vendor-id", "1", "--product-name", "x", "--assembly", "100"},
		{"--vendor-id", "1", "--product-name", "x", "--assembly", "x:1"},
		{"--vendor-id", "1", "--product-name", "x", "--connection", "1:2:3"},
		{"--vendor-id", "1", "--product-name", "x", "--connection", "1:2:3:x:5"},
		{"--vendor-id", "1", "--product-name", "x", "--connection", "1:0:3:4:5"},
		{"--vendor-id", "1", "--product-name", "x", "--connection", "1:2:3:4:5:soon"},
		{"--vendor-id", "1", "--product-name", "x", "--date", "yesterday"},
		{"--vendor-id", "1", "--product-name", "x", "--timeout", "-1s"},
		{"--vendor-id", "1", "--product-name", "x", "--format", "xml"},
		{"--vendor-id", "1", "--product-name", strings.Repeat("x", 40), "--assembly", "100:32", "--connection", "0:150:100:32:32"},
	} {
		run(t, append([]string{"eds", "generate"}, args...)...).want(t, 3)
	}
}

// A device whose product name holds a newline gets no EDS that would not
// parse: the command fails with a protocol error (exit 6).
func TestEDSGenerateFromDeviceControlCharacter(t *testing.T) {
	id := testIdentity
	id.ProductName = "two\nlines"
	fx := startFixture(t, server.WithIdentity(id))
	run(t, "eds", "generate", "--from-device", fx.addr, "--date", "2026-01-02T03:04:05Z").want(t, 6)
}

// Whatever the EDS file is called, the generated code has a header of one comment line
// and parses: the file name is the only thing that differs.
func TestEDSCodegenFileName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file names cannot hold control characters")
	}
	src, err := os.ReadFile(adapterEDS)
	must(t, err)
	dir := t.TempDir()
	gen := func(name string) []string {
		t.Helper()
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, src, 0o600))
		r := run(t, "eds", "codegen", p, "--package", "adapter")
		if r.code != 0 {
			t.Errorf("%q: exit code %d: %s", name, r.code, r.stderr)
			return nil
		}
		if _, err := parser.ParseFile(token.NewFileSet(), "gen.go", r.stdout, parser.ParseComments); err != nil {
			t.Errorf("%q: the generated code does not parse: %v\n%s", name, err, r.stdout)
		}
		return strings.Split(r.stdout, "\n")
	}
	plain := gen("plain.eds")
	for name, shown := range map[string]string{
		"c\rd\x1b[2J.eds":                       "c_d_[2J.eds",
		"a\nb\rc\x1b[2J\x07\xe2\x80\xa8`x`.eds": "a_b_c_[2J__`x`.eds",
	} {
		odd := gen(name)
		if odd == nil {
			continue
		}
		if len(odd) != len(plain) {
			t.Errorf("%q: %d lines, %d with a plain name; header %q", name, len(odd), len(plain), odd[0])
			continue
		}
		if want := "// Code generated by go-ethernetip eds.GenerateGo from " + shown + ". DO NOT EDIT."; odd[0] != want {
			t.Errorf("%q: header %q, want %q", name, odd[0], want)
		}
		if strings.Join(odd[1:], "\n") != strings.Join(plain[1:], "\n") {
			t.Errorf("%q: the code differs beyond its header", name)
		}
	}
}

// The name of a section stands at each of its issues: one that is too long for that is cut there,
// which shows, and is whole in `eds inspect`.
func TestEDSValidateWithALongSection(t *testing.T) {
	t.Parallel()
	name := strings.Repeat("N", 100_000)
	var b strings.Builder
	b.WriteString("[File]\n Revision=1.0;\n[Device]\n VendCode=1;\n ProdType=12;\n ProdCode=1;\n MajRev=1;\n MinRev=1;\n[" + name + "]\n")
	for range 1000 {
		b.WriteString(" k=1;\n")
	}
	p := writeFile(t, t.TempDir(), "long.eds", []byte(b.String()))
	for _, fm := range []string{"text", "table", "json"} {
		r := run(t, "eds", "validate", p, "--format", fm).want(t, 3)
		if n := strings.Count(r.stdout, strings.Repeat("N", 256)+"... (100000 octets)"); n != 999 || len(r.stdout) > 1_000_000 {
			t.Errorf("%s: %d issues, %d octets", fm, n, len(r.stdout))
		}
	}
	run(t, "eds", "inspect", p).want(t, 0).has(t, name)
}
