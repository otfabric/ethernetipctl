// SPDX-License-Identifier: MIT

package eip

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
)

// FuzzProject feeds L5X files to the project commands: each gives a typed error of invalid
// input or a result whose text has no control character, a project is never incompatible
// with itself, and the generated code parses.
func FuzzProject(f *testing.F) {
	for _, name := range []string{"line.L5X", "adapter.L5X", "garbage.eds"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "x.L5X")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		inspect, err := ProjectInspect(t.Context(), path)
		if err != nil {
			if e, ok := errs.As(err); !ok || e.Kind != errs.KindInvalidInput {
				t.Fatalf("%v", err)
			}
			return
		}
		validate, err := ProjectValidate(t.Context(), path, config.ProjectValidateConfig{})
		if err != nil {
			t.Fatal(err)
		}
		if inspect.Unresolved != validate.Unresolved || (validate.Unresolved == 0) != (ValidateExit(validate) == errs.ExitOK) {
			t.Fatalf("%d and %d unresolved, exit %d", inspect.Unresolved, validate.Unresolved, ValidateExit(validate))
		}
		compare, err := Env{}.ProjectCompare(t.Context(), []string{path, path}, config.ProjectCompareConfig{})
		if err != nil {
			t.Fatal(err)
		}
		if compare.Outcome == "incompatible" || len(compare.Additional) != 0 || (compare.Outcome == "compatible") != (CompareExit(compare) == errs.ExitOK) {
			t.Fatalf("with itself: %s, exit %d, %v", compare.Outcome, CompareExit(compare), compare.Additional)
		}
		for _, r := range []format.TextMarshaler{inspect, validate, compare} {
			var b strings.Builder
			r.WriteText(&b)
			text := b.String()
			for _, c := range text {
				if c != '\n' && !strconv.IsPrint(c) {
					t.Fatalf("%q in %q", c, text)
				}
			}
		}
		src, _, err := ProjectGo(t.Context(), config.GenerateGoConfig{Project: path, Package: "x"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0); err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
	})
}
