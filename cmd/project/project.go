// SPDX-License-Identifier: MIT

// Package project holds `ethernetipctl project …`: Logix projects from L5X files.
package project

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/otfabric/ethernetipctl/cmd/device"
	"github.com/otfabric/ethernetipctl/internal/cli"
	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/runner"
)

// NewCmd returns the `project` command with its subcommands.
func NewCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Args:  cli.GroupArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		Short: "Inspect, validate and compare Rockwell Logix projects (L5X)",
		Long: `Commands for L5X files, the XML in which Studio 5000 Logix Designer exports a controller
project or a part of one.

"project inspect" shows what a file declares, "project validate" what it leaves open or out,
and "project compare" whether another project, or a controller, has what a project declares.
"generate go --project" turns a project into Go code. ACD files are not read.

None of them writes to a controller, and only "project compare --controller" connects to one.`,
	}
	cmd.AddCommand(newInspectCmd(g), newValidateCmd(g), newCompareCmd(g))
	return cmd
}

func newInspectCmd(g *config.Global) *cobra.Command {
	return &cobra.Command{
		Use:   "inspect <file.L5X>",
		Short: "Show the data types, tags, aliases and access of a project",
		Long: `Show what an L5X file declares: the controller, the data types with their members, the tags
of the controller and of each program with type, usage, external access and constant, what
an alias stands for, what is excluded or not read, and the fingerprint of the declarations.

The external access is shown as declared for the name, and where it is less, as what is left
of it through aliases ("effective access") and with every member of the value ("as a
whole"). What the file does not say is "unknown", which permits nothing. All of it is what
the project declares: a controller is not asked. Values are not shown.`,
		Example: `
  ethernetipctl project inspect line1.L5X
  ethernetipctl project inspect line1.L5X --format json
`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return device.Formatted(cmd, g, func() error { return nil }, func(ctx context.Context) (any, error) { return eip.ProjectInspect(ctx, args[0]) })
		},
	}
}

func newValidateCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate <file.L5X>",
		Short: "Check a project, and list what it leaves open or out",
		Long: `Check an L5X file. Three things are told apart:

  invalid     the file is no L5X file, contradicts itself or is above a limit: an error with
              the line, exit code 3
  unresolved  the file is valid and leaves a declaration open: a type or the target of an
              alias that it does not describe, an access it does not give: exit code 1
  excluded    safety programs and tags, and those of a class or kind without a known
              meaning, are left out on purpose: listed, exit code 0

Predefined types such as TIMER are never described in an L5X file, so most projects are
unresolved. --accept says what the caller answers for: the exit code leaves it out, and the
report keeps it. Give the name with the code, as in type-not-described=TIMER: the code alone
is for every declaration, and covers a type that is missing by mistake as well. A name is for
all that have it: a data type and a tag can share one.`,
		Example: `
  ethernetipctl project validate line1.L5X
  ethernetipctl project validate line1.L5X --accept type-not-described=TIMER --format json
`,
		Args: cobra.ExactArgs(1),
	}
	cfg := config.ProjectValidateConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, acceptCompletion(eip.ProjectProblemCodes()))
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return device.Formatted(cmd, g, func() error { return eip.CheckProjectValidate(cfg) },
			func(ctx context.Context) (any, error) { return eip.ProjectValidate(ctx, args[0], cfg) }, runner.WithSuccessExit(eip.ValidateExit))
	}
	return cmd
}

func newCompareCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "compare <required.L5X> (<actual.L5X> | --controller <host[:port]>)",
		Short: "Compare a project with another one or with a controller",
		Long: `Report whether another project, or a controller, has the data types, programs and tags that
a project declares. Each declaration, and the comparison as a whole, has an outcome:

  compatible     it is there and agrees
  incompatible   a difference is certain
  indeterminate  something that counts cannot be verified; this is no kind of compatible
  excluded       outside what is compared, such as a safety part

The exit code is 0 only when the whole is compatible, and 1 for every other outcome, which
is in the report. What only the other side has is listed as additional and changes nothing.

With --controller the tag list and the templates are read, and nothing is written. A
controller does not tell everything a project declares: constants, the access of members,
what an alias stands for. That is indeterminate, so a comparison with a controller hardly
ever is compatible as a whole. --accept says what the caller answers for, a code for every
declaration or code=name for all of that name, a data type and a tag alike: the exit code
leaves it out, while the report keeps it. A certain difference cannot be accepted. What is
accepted is an assumption: it permits no write.`,
		Example: `
  ethernetipctl project compare released.L5X line1.L5X
  ethernetipctl project compare released.L5X --controller 192.168.1.10 --route 1/0
  ethernetipctl project compare released.L5X --controller 192.168.1.10 --route 1/0 \
      --accept constant,member-access,type-not-described=TIMER --format json
`,
		Args: cobra.RangeArgs(1, 2),
	}
	cfg := config.ProjectCompareConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, acceptCompletion(eip.ProjectReasonCodes()))
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		routed := cmd.Flags().Changed("route") || cmd.Flags().Changed("connected")
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { return eip.CheckProjectCompare(args, cfg, routed) },
			func(ctx context.Context) (any, error) { return e.ProjectCompare(ctx, args, cfg) }, runner.WithSuccessExit(eip.CompareExit))
	}
	return cmd
}

func acceptCompletion(codes []string) func(*cobra.Command) {
	return func(cmd *cobra.Command) { _ = cli.RegisterEnumFlagCompletion(cmd, "accept", codes) }
}
