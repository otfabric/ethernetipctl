// SPDX-License-Identifier: MIT

package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
)

// keys is a mapping with n different keys.
func keys(n int) string {
	var b strings.Builder
	b.WriteByte('{')
	for i := range n {
		_, _ = fmt.Fprintf(&b, "k%d,", i)
	}
	return b.String() + "}\n"
}

// A file with more keys or values than any model has is refused before it is decoded, as the first
// document and as a second one. The time and memory of the decoder follow from what is let in.
func TestModelIsBoundedBeforeItIsDecoded(t *testing.T) {
	head := "identity: {vendor_id: 1, product_code: 1, revision: '1.1', product_name: x}\n"
	over := maxParts + 1
	for name, c := range map[string]struct{ ext, file, want string }{
		"keys":                    {"yaml", keys(200_000), "a mapping with 200000 keys: at most 64"},
		"keys, second document":   {"yaml", head + "---\n" + keys(200_000), "a file holds one"},
		"keys below":              {"yaml", head + "assemblies:\n- " + keys(maxKeys+1), "line 3: a mapping with 65 keys: at most 64"},
		"elements":                {"yaml", head + "assemblies: [" + strings.Repeat("0,", over) + "0]", "more than 262144 values"},
		"entries":                 {"yaml", head + "assemblies:\n" + strings.Repeat("-\n", over), "more than 262144 values"},
		"comments":                {"yaml", head + strings.Repeat("#\n", over), "more than 262144 values"},
		"elements, second":        {"yaml", head + "---\n[" + strings.Repeat("0,", over) + "0]", "more than 262144 values"},
		"objects":                 {"json", `{"assemblies":[` + strings.Repeat("{},", over) + "{}]}", "more than 262144 values"},
		"a second JSON document":  {"json", `{}{}`, "a file holds one"},
		"aliases":                 {"yaml", "a: &a [" + strings.Repeat("x,", 1000) + "]\nb: [" + strings.Repeat("*a,", 1000) + "]", "with each alias written out, the file has more than 262144 values"},
		"aliases of aliases":      {"yaml", "a: &a [x,x,x,x,x,x,x,x]\n" + aliased(8), "with each alias written out, the file has more than 262144 values"},
		"what contains itself":    {"yaml", head + "echo: &a [*a]", "line 2: cannot unmarshal"},
		"errors without an end":   {"yaml", "assemblies: [" + strings.Repeat("0,", 1000) + "]", "and 990 more"},
		"an error of great width": {"yaml", "assemblies: [!<" + strings.Repeat("t", 100_000) + "> a]", "... (1000"},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "m."+c.ext)
			if err := os.WriteFile(p, []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
			m, err := Resolve(t.Context(), &config.AdapterConfig{Config: p})
			wantInvalidConfig(t, name, err)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("model %v, %.300v; want %q", m, err, c.want)
			} else if len(err.Error()) > 8000 {
				t.Errorf("a message of %d octets", len(err.Error()))
			}
		})
	}
}

// aliased is n levels of a list with eight times the one before.
func aliased(n int) string {
	var b strings.Builder
	for i := range n {
		_, _ = fmt.Fprintf(&b, "%c: &%c [%s]\n", 'b'+i, 'b'+i, strings.Repeat(fmt.Sprintf("*%c,", 'a'+i), 8))
	}
	return b.String()
}

// A large model in order is taken: the bound is on the values of the file, and not its size.
func TestLargeModelIsTaken(t *testing.T) {
	var b strings.Builder
	b.WriteString("identity: {vendor_id: 1, product_code: 1, revision: '1.1', product_name: x}\nlogix:\n  tags:\n")
	for i := range maxModelTags - 1 {
		_, _ = fmt.Fprintf(&b, "    - name: Tag_%d\n      type: DINT\n      dims: [10]\n      value: \"0,1,-2,3,4,5,6,7,8,9\"\n", i)
	}
	_, _ = fmt.Fprintf(&b, "    - {name: Long, type: SINT, dims: [100000], value: \"%s0\"}\n", strings.Repeat("-1,", 99_999))
	m, err := Resolve(t.Context(), &config.AdapterConfig{Config: writeModel(t, b.String())})
	if err != nil || len(m.Logix.Tags) != maxModelTags {
		t.Fatal(err)
	}
}

func writeModel(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "m.yaml")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// endsAfter is a reader that ends ctx once it has given some of its text.
type endsAfter struct {
	io.Reader
	cancel func()
}

func (e endsAfter) Read(p []byte) (int, error) {
	n, err := e.Reader.Read(p)
	e.cancel()
	return n, err
}

// The first interrupt ends the reading of a model or scenario, and is no mistake of the file.
func TestReadingAModelEndsWithTheCommand(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	text := strings.Repeat("- a\n", 1<<20)
	if err := checkYAML(eip.UntilDone(ctx, endsAfter{strings.NewReader(text), cancel})); err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
		t.Errorf("in the middle: %v", err)
	}
	model := writeModel(t, "identity: {vendor_id: 1}\n")
	for name, f := range map[string]func() error{
		"model": func() error { _, err := Resolve(ctx, &config.AdapterConfig{Config: model}); return err },
		"scenario": func() error {
			_, err := Prepare(ctx, &config.AdapterConfig{Project: "../../testdata/adapter.L5X", Scenario: model, AllowAnyClient: true})
			return err
		},
	} {
		err := f()
		if e, ok := errs.As(err); !ok || e.Kind != errs.KindInterrupted || !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// parts is what bounds the memory of the YAML parser: it makes no more than two nodes of each, and
// two beside.
func FuzzPartsBoundTheNodes(f *testing.F) {
	for _, s := range []string{"a: b", "{a,b}", "{{a},{b}}", "[[],{}]", "- - a\n- ? b\n-\n", "? a\n? b\n: c", "{a: {b: {c}}}", "- a: b\r- c: d", "a: [b: c, d: e]",
		"-\u0085- a", "\xff\xfe-\x00 \x00a\x00\n\x00-\x00\n\x00", "&a [*a]", "--- a\n--- b", "\"a\":b", "- -1\n- -a\n- - -", "{? , ? }", "a:\n- b\nc:", "!!map {a}", "|\n a"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			return
		}
		dec, got := yaml.NewDecoder(bytes.NewReader(data)), 0
		for docs := 1; ; docs++ {
			var n yaml.Node
			if dec.Decode(&n) != nil {
				return
			}
			got += count(&n)
			if most := 2*parts(data) + 2*docs; got > most {
				t.Fatalf("%q: %d nodes in %d parts", data, got, parts(data))
			}
		}
	})
}

func count(n *yaml.Node) int {
	sum := 1
	for _, c := range n.Content {
		sum += count(c)
	}
	return sum
}
