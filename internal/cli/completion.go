// SPDX-License-Identifier: MIT

// Package cli holds small Cobra helpers shared by commands (e.g. generic enum flag completion).
package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// candidatesAnnotation is the annotation of a flag with the values that it completes to.
// [CompleteTree] makes the completion of it. Cobra keeps every flag with a function of its own, and
// the tree of it, until the process ends: only a tree that completes has these.
const candidatesAnnotation = "ethernetipctl_candidates"

// RegisterEnumFlagCompletion says that the value of a flag must be one of values, which it completes
// to in a tree of [CompleteTree]. Matches case-insensitively on the prefix of toComplete.
func RegisterEnumFlagCompletion(cmd *cobra.Command, flagName string, values []string) error {
	f := cmd.Flag(flagName)
	if f == nil {
		return fmt.Errorf("no flag --%s in %s", flagName, cmd.Name())
	}
	if f.Annotations == nil {
		f.Annotations = map[string][]string{}
	}
	f.Annotations[candidatesAnnotation] = slices.Clone(values)
	return nil
}

// RegisterEnumFlagCompletionWithDescriptions is [RegisterEnumFlagCompletion] where each candidate is
// "value\tdescription" (Cobra shows the description in the shell). Keys of descByValue are the legal
// flag values; values are short help. Output order is sorted by value for stable completions.
func RegisterEnumFlagCompletionWithDescriptions(cmd *cobra.Command, flagName string, descByValue map[string]string) error {
	var values []string
	for _, v := range slices.Sorted(maps.Keys(descByValue)) {
		if d := descByValue[v]; d != "" {
			v += "\t" + d
		}
		values = append(values, v)
	}
	return RegisterEnumFlagCompletion(cmd, flagName, values)
}

// enumCompletion completes to those of values that begin with what is there.
func enumCompletion(values []string) cobra.CompletionFunc {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		prefix := strings.ToLower(strings.TrimSpace(toComplete))
		out := make([]string, 0, len(values))
		for _, v := range values {
			if strings.HasPrefix(strings.ToLower(v), prefix) {
				out = append(out, v)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}
