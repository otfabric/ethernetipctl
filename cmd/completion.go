// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"

	"github.com/spf13/cobra"

	clihelp "github.com/otfabric/ethernetipctl/internal/cli"
	"github.com/otfabric/ethernetipctl/internal/errs"
)

const (
	completionBash       = "bash"
	completionZsh        = "zsh"
	completionFish       = "fish"
	completionPowerShell = "powershell"
)

var completionShells = []string{completionBash, completionZsh, completionFish, completionPowerShell}

func newCompletionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "completion [bash|zsh|fish|powershell]",
		Short: "Generate shell completion script",
		Long: `Output a completion script for the given shell.

  Bash:        source <(ethernetipctl completion bash)
  Zsh:         source <(ethernetipctl completion zsh)
  Fish:        ethernetipctl completion fish | source
  PowerShell:  ethernetipctl completion powershell | Out-String | Invoke-Expression

Flags with a fixed set of values (--format, --type) complete to those values;
EDS and L5X files, snapshots, the adapter model and the --output of the generators complete files of
their type.`,
		ValidArgs: completionShells,
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := cmd.Root()
			// Into a buffer: not every generator of cobra reports that its writer failed.
			var out bytes.Buffer
			var err error
			switch args[0] {
			case completionBash:
				err = root.GenBashCompletionV2(&out, true)
			case completionZsh:
				err = root.GenZshCompletion(&out)
			case completionFish:
				err = root.GenFishCompletion(&out, true)
			default:
				err = root.GenPowerShellCompletion(&out)
			}
			if err != nil {
				return errs.Internal(err)
			}
			if _, err := cmd.OutOrStdout().Write(out.Bytes()); err != nil {
				return errs.Output(errs.CodeOutputWriteFailed, err)
			}
			return nil
		},
	}
}

// registerCompletions completes what no command completes itself: the flags and arguments
// that take a file complete files of its type, every other flag that takes a value (an
// address, a number, a path) and every other argument (a host, a path) nothing.
func registerCompletions(root *cobra.Command) {
	eds, l5x, snap := []string{"eds"}, []string{"L5X", "l5x"}, []string{"json"}
	clihelp.CompleteTree(root, clihelp.Completion{
		Files: map[string][]string{
			"adapter --config":        {"yaml", "yml", "json"},
			"eds generate --output":   {"eds"},
			"eds codegen --output":    {"go"},
			"generate go --project":   l5x,
			"generate go --output":    {"go"},
			"snapshot take --output":  snap,
			"snapshot take --project": l5x,
		},
		Args: map[string][]string{"eds inspect": eds, "eds validate": eds, "eds codegen": eds,
			"project inspect": l5x, "project validate": l5x, "project compare": l5x, "snapshot inspect": snap, "snapshot compare": snap},
	})
}
