// SPDX-License-Identifier: MIT

package cmd

import (
	"slices"
	"strings"
	"testing"
)

// Every result names the route it was had through, in JSON as `route` and in the text; a
// result without a route has no such field.
func TestEveryResultNamesItsRoute(t *testing.T) {
	f := startFixture(t)
	path := []string{"--config", "151", "--output", "152", "--input", "100"}
	for _, args := range [][]string{
		{"identify", "ADDR"},
		{"read", "ADDR", "@1/1/7"},
		{"write", "ADDR", "@0xF5/1/8", "--type", "USINT", "--value", "5", "--yes"},
		{"objects", "ADDR"},
		{"object", "ADDR", "identity"},
		{"connections", "ADDR"},
		{"reset", "ADDR", "--yes"},
		{"assembly", "read", "ADDR", "100"},
		{"assembly", "write", "ADDR", "150", "--data", strings.Repeat("07", 32), "--yes"},
		slices.Concat([]string{"forward-open", "ADDR", "--input-size", "32", "--rpi", "100ms", "--timeout-multiplier", "7"}, path),
		{"tag", "list", "ADDR"},
		{"tag", "read", "ADDR", "Count"},
		{"tag", "read-many", "ADDR", "Count", "Speed"},
		{"tag", "decode", "ADDR", "Motors[0]"},
		{"tag", "types", "ADDR", "0x123"},
		{"tag", "write", "ADDR", "Count", "--type", "DINT", "--value", "42", "--yes"},
		{"tag", "write-many", "ADDR", "Count=DINT:42", "--yes"},
	} {
		if m := f.run(t, append(args, "--format", "json")...).want(t, 0).json(t); m["route"] != nil {
			t.Errorf("%v: route %v without --route", args, m["route"])
		}
		routed := append(slices.Clone(args), "--route", "1/0")
		if m := f.run(t, append(routed, "--format", "json")...).want(t, 0).json(t); m["route"] != "1/0" {
			t.Errorf("%v: JSON route %v", args, m["route"])
		}
		if args[0] == "forward-open" {
			continue // its text has the connection, not the route
		}
		if r := f.run(t, routed...).want(t, 0); !strings.Contains(r.stdout, "1/0") {
			t.Errorf("%v: no route in the text:\n%s", args, r.stdout)
		}
	}
}
