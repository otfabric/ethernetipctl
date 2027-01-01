// SPDX-License-Identifier: MIT

package types

import (
	"sort"

	"github.com/otfabric/ethernetipctl/internal/format"
)

func sortStrings(s []string) { sort.Strings(s) }

// printable is [format.Printable], for what a device or a file named.
func printable(s string) string { return format.Printable(s) }

// writeList writes the text of each of n items with sep between them. A long list is not one
// string first.
func writeList(b format.TextWriter, n int, sep string, item func(i int) string) {
	for i := range n {
		if i > 0 {
			_, _ = b.WriteString(sep)
		}
		_, _ = b.WriteString(item(i))
	}
}
