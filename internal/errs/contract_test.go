// SPDX-License-Identifier: MIT

package errs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// docExitCodes is the public contract of the exit codes and error codes.
const docExitCodes = "../../docs/exitcodes.md"

// constants returns the string constants of a file of this package whose names start
// with prefix, as name → value.
func constants(t *testing.T, file, prefix string) map[string]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if !strings.HasPrefix(n.Name, prefix) || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Fatalf("%s: %s is not a string literal", file, n.Name)
				}
				v, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				out[n.Name] = v
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s: no %s constants found", file, prefix)
	}
	return out
}

// tableRows returns the rows of the Markdown tables of doc, as cells.
func tableRows(doc string) [][]string {
	var rows [][]string
	for _, line := range strings.Split(doc, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "|--") || strings.HasPrefix(line, "| --") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), " | ")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	return rows
}

// docs/exitcodes.md is a public contract: every error code the tool can return, and
// every kind with the exit code it maps to, is documented there. A code or a kind
// added without its documentation fails here.
func TestExitCodesDocumentCoversEveryCodeAndKind(t *testing.T) {
	raw, err := os.ReadFile(filepath.FromSlash(docExitCodes))
	if err != nil {
		t.Fatal(err)
	}
	rows := tableRows(string(raw))

	// The kind table: | `kind` | `code` values |.
	kindRow := map[string]string{}
	for _, r := range rows {
		if len(r) == 2 && strings.HasPrefix(r[0], "`") && strings.HasSuffix(r[0], "`") {
			kindRow[strings.Trim(r[0], "`")] = r[1]
		}
	}
	var codeCells strings.Builder
	for _, v := range kindRow {
		codeCells.WriteString(v)
	}
	for name, code := range constants(t, "codes.go", "Code") {
		if !strings.Contains(codeCells.String(), "`"+code+"`") {
			t.Errorf("%s (%q) is not in the kind table of %s", name, code, docExitCodes)
		}
	}

	// The exit-code table: | code | meaning naming (`KindX`) |.
	for name, kind := range constants(t, "kind.go", "Kind") {
		if _, ok := kindRow[kind]; !ok {
			t.Errorf("kind %q has no row in the kind table of %s", kind, docExitCodes)
		}
		want := strconv.Itoa(ExitCodeForKind(Kind(kind)))
		found := false
		for _, r := range rows {
			if len(r) == 2 && strings.Contains(r[1], "`"+name+"`") {
				found = true
				if r[0] != want {
					t.Errorf("%s is documented with exit code %s, ExitCodeForKind gives %s", name, r[0], want)
				}
			}
		}
		if !found {
			t.Errorf("%s is not named in the exit-code table of %s", name, docExitCodes)
		}
	}
}

// tableRows skips separator rows and splits cells.
func TestTableRows(t *testing.T) {
	rows := tableRows("| Code | Meaning |\n|------|---|\n| 2 | Usage (`KindUsage`) |\ntext\n")
	if len(rows) != 2 || rows[1][0] != "2" || rows[1][1] != "Usage (`KindUsage`)" {
		t.Fatalf("rows %q", rows)
	}
}
