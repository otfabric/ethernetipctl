// SPDX-License-Identifier: MIT

// Package snapshot holds `ethernetipctl snapshot …`: the values of Logix tags in a file.
package snapshot

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/otfabric/ethernetipctl/cmd/device"
	"github.com/otfabric/ethernetipctl/internal/cli"
	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/runner"
)

// NewCmd returns the `snapshot` command with its subcommands.
func NewCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Args:  cli.GroupArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		Short: "Save the values of Rockwell Logix tags in a file, and compare them",
		Long: `Save the values of the tags you name, with their types, in a file, and compare two such
files or a file with a controller. Every value comes back with the same bits: 64-bit
integers, NaN and infinity, arrays and nested structures. The file is JSON; its format is
documented in go-ethernetip (docs/SNAPSHOT.md).

A snapshot is not of one instant: the controller's program runs while the tags are read, and
each tag has its own time. It is no backup of a project, and no command here or elsewhere
writes one back to a controller. It names the device it was read from; that does not show
which project the device runs.`,
	}
	cmd.AddCommand(newTakeCmd(g), newCompareCmd(g), newInspectCmd(g))
	return cmd
}

func newTakeCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "take <host[:port]> <tag> [<tag>...] --output <file>",
		Short: "Read the tags you name and save them in a file",
		Long: `Read tags of a Logix controller, with the definitions of their types, and save them in a
file. A name is a tag, a tag of a program (Program:Main.Step), an element (Fans[2]) or a
member (Pump.Speed), each once; an array or a structure is saved as a whole. There is no
"all tags".

A tag, or a member, that cannot be read has the reason in its place and holds back no other:
the file is written, and the exit code is 7. When the tags of the controller, its identity or
the connection change during the reading, no file is written (exit code 6).

--project notes the fingerprint of an L5X file, and for each tag how its declaration compares
with the controller, as "project compare" does. It changes nothing of what is read, and does
not show that the controller runs that project.

An existing file is replaced only with --force, and only after everything was read. With
--output - the snapshot goes to stdout whatever --format says. Nothing is written to the
controller.`,
		Example: `
  ethernetipctl snapshot take 192.168.1.10 LineSpeed Pump Program:Main.Step --route 1/0 --output before.json
  ethernetipctl snapshot take 192.168.1.10 Fans --route 1/0 --project line1.L5X --output fans.json --force
`,
		Args: cobra.MinimumNArgs(2),
	}
	cfg := config.SnapshotTakeConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, func(c *cobra.Command) { _ = c.MarkFlagRequired("output") })
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		check := func() error { return eip.CheckSnapshotTake(args[1:], cfg) }
		if cfg.Output != "-" {
			return device.Formatted(cmd, g, check,
				func(ctx context.Context) (any, error) { return e.SnapshotTakeFile(ctx, args[0], args[1:], cfg) }, runner.WithSuccessExit(eip.ManyExit))
		}
		if _, err := runner.AttachOutputFormat(cmd, g.OutputFormat); err != nil {
			return err
		}
		if err := device.CheckGlobal(g); err != nil {
			return errs.WrapValidation(err)
		}
		if err := check(); err != nil {
			return errs.WrapValidation(err)
		}
		data, r, err := e.SnapshotTake(cmd.Context(), args[0], args[1:], cfg)
		if err != nil {
			return err
		}
		if _, err := cmd.OutOrStdout().Write(data); err != nil {
			return errs.Output(errs.CodeOutputWriteFailed, err)
		}
		if inv := runner.InvocationFrom(cmd.Context()); inv != nil {
			inv.SetSuccessExit(eip.ManyExit(r))
		}
		return nil
	}
	return cmd
}

func newCompareCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "compare <before.json> (<after.json> | --controller <host[:port]>)",
		Short: "Compare two snapshots, or a snapshot with a controller",
		Long: `Report what differs between two snapshots, or between a snapshot and the same tags of a
controller, which are read now. Two questions are answered, each by itself:

  schema   do the data types, dimensions, members and external access agree?
           compatible, incompatible or indeterminate
  values   do the values that both have agree, bit for bit? There is no tolerance.
           equal, changed or indeterminate

Each tag has one outcome: equal, changed (a value differs), incompatible (the type differs),
missing or added (the controller lists it in one of the two only), unreadable (one of them
could not read a value) or indeterminate (nothing to compare with, such as a tag that only
one of them took).

The report also says whether the identity of the device and the fingerprint of the project
are the same. That changes no outcome, and equal values do not show that it is the same
controller or the same project.

The exit code is 0 only when every tag is equal, and 1 for every other outcome. A process
that runs changes its values: with --schema-only the exit code is for the types alone.
Nothing is written to a controller.`,
		Example: `
  ethernetipctl snapshot compare before.json after.json
  ethernetipctl snapshot compare before.json --controller 192.168.1.10 --route 1/0 --schema-only --format json
`,
		Args: cobra.RangeArgs(1, 2),
	}
	cfg := config.SnapshotCompareConfig{}
	runner.RegisterCommandCfg(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		routed := cmd.Flags().Changed("route") || cmd.Flags().Changed("connected")
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { return eip.CheckSnapshotCompare(args, cfg, routed) },
			func(ctx context.Context) (any, error) { return e.SnapshotCompare(ctx, args, cfg) }, runner.WithSuccessExit(eip.SnapshotCompareExit(cfg)))
	}
	return cmd
}

func newInspectCmd(g *config.Global) *cobra.Command {
	return &cobra.Command{
		Use:   "inspect <file.json>",
		Short: "Check a snapshot, and show what is in it",
		Long: `Check a snapshot in full, and show when and from which device it was taken, and each tag
with its type, external access and state: read, partial (some members could not be read),
unreadable or not-listed (the controller does not list it). The values are in the file.

A file that is not a snapshot, or not in the one form of its version, has exit code 3.`,
		Example: `
  ethernetipctl snapshot inspect before.json
  ethernetipctl snapshot inspect before.json --format json
`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return device.Formatted(cmd, g, func() error { return nil }, func(context.Context) (any, error) { return eip.SnapshotInspect(args[0]) })
		},
	}
}
