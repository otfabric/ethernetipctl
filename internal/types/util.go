// SPDX-License-Identifier: MIT

package types

import (
	"sort"

	"github.com/otfabric/ethernetipctl/internal/format"
)

func sortStrings(s []string) { sort.Strings(s) }

// printable is [format.Printable], for what a device or a file named.
func printable(s string) string { return format.Printable(s) }
