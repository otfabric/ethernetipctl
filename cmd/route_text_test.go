// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/format"
)

// A result whose JSON has the route names it in its text too, and in its table when that is
// one of attributes and values: what answered is the device behind the route.
func TestTextNamesTheRoute(t *testing.T) {
	n := 0
	for name, results := range resultTypes {
		for _, r := range results {
			v := reflect.New(reflect.TypeOf(r))
			route := v.Elem().FieldByName("Route")
			if m := v.Elem().FieldByName("Messaging"); m.IsValid() && m.Kind() == reflect.Struct {
				route = m.FieldByName("Route")
			}
			if !route.IsValid() {
				continue
			}
			n++
			route.SetString("1/7,2/9")
			var text bytes.Buffer
			must(t, format.Write(&text, format.FormatText, v.Interface()))
			if !strings.Contains(text.String(), "1/7,2/9") {
				t.Errorf("%s: %s", name, text.String())
			}
			table, ok := v.Interface().(format.TableMarshaler)
			if !ok || table.TableHeaders()[0] != "ATTRIBUTE" {
				continue
			}
			text.Reset()
			must(t, format.Write(&text, format.FormatTable, v.Interface()))
			if !strings.Contains(text.String(), "1/7,2/9") {
				t.Errorf("%s: %s", name, text.String())
			}
		}
	}
	if n < 15 {
		t.Errorf("only %d results with a route", n)
	}
}

// A --format that is none is told of as text, exit 3: nothing says which form an error
// object would have.
func TestUnknownFormatIsToldOfAsText(t *testing.T) {
	for _, args := range [][]string{{"identify", "h"}, {"io", "h"}, {"tag", "watch", "h", "T"}, {"version"}, {"eds", "inspect", "x"}} {
		r := run(t, append(args, "--format", "xml")...).want(t, 3).errHas(t, "error: invalid output format: ")
		if r.stdout != "" || strings.Contains(r.stderr, "{") {
			t.Errorf("%v: %q, %q", args, r.stdout, r.stderr)
		}
	}
}
