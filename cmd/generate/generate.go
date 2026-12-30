// SPDX-License-Identifier: MIT

// Package generate holds `ethernetipctl generate …`: code from engineering files.
package generate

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

// NewCmd returns the `generate` command with its subcommands.
func NewCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "generate",
		Args:  cli.GroupArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		Short: "Generate Go code from a Rockwell Logix project",
		Long: `Generate code from a Logix project. For the code of a device that an EDS describes, see
"eds codegen".`,
	}
	cmd.AddCommand(newGoCmd(g))
	return cmd
}

func newGoCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "go --project <file.L5X> [--tag NAME ...] [--package NAME] [--output FILE]",
		Short: "Generate Go types and checked tag bindings from an L5X file",
		Long: `Generate Go source from an L5X file, with go-ethernetip's generator: a struct per data type,
a constant per tag, and a function that binds the tag to its Go type where the project
permits it. The output is gofmt-formatted and deterministic, and has the fingerprint of the
declarations it was made from.

The generated code keeps to the project and to the controller, whichever is stricter. A
binding compares the types with the controller's, checks the external access and notices a
change of the controller, at run time. It can write only when the project declares
Read/Write for the tag and every member in it and says that it is no constant. An alias, a
constant and a consumed tag are read only. What is hidden, unknown, a parameter of a
program, or a structure with a STRING or a TIMER in it has a constant and no binding, and a
comment says why. No flag changes this.

--tag selects tags, with the data types they need; repeat it for several. A part of a tag
("Pump.Speed") selects that part. Without it the code has every tag.

Without --output, or with --output -, the source goes to stdout whatever --format says. An
existing file is replaced only with --force, and only after the code was generated.`,
		Example: `
  ethernetipctl generate go --project line1.L5X --package line1 --output line1/tags.go
  ethernetipctl generate go --project line1.L5X --tag LineSpeed --tag Program:Main.Step
`,
		Args: cobra.NoArgs,
	}
	cfg := config.GenerateGoConfig{Package: "project", Output: "-"}
	runner.RegisterCommandCfg(cmd, &cfg, func(c *cobra.Command) { _ = c.MarkFlagRequired("project") })
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := device.CheckGlobal(g); err != nil {
			return errs.WrapValidation(err)
		}
		if _, err := runner.AttachOutputFormat(cmd, g.OutputFormat); err != nil {
			return err
		}
		src, result, err := eip.ProjectGo(cfg)
		if err != nil {
			return err
		}
		if cfg.Output == "" || cfg.Output == "-" {
			if _, err := cmd.OutOrStdout().Write(src); err != nil {
				return errs.Output(errs.CodeOutputWriteFailed, err)
			}
			return nil
		}
		return device.Formatted(cmd, g, func() error { return nil }, func(context.Context) (any, error) {
			f, err := eip.WriteOutput(cfg.Output, "go", src, cfg.Force)
			if err != nil {
				return nil, err
			}
			result.FileResult = *f
			return result, nil
		})
	}
	return cmd
}
