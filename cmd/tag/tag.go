// SPDX-License-Identifier: MIT

// Package tag holds `ethernetipctl tag …`: the Rockwell Logix tag services.
package tag

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/otfabric/ethernetipctl/cmd/device"
	"github.com/otfabric/ethernetipctl/internal/cli"
	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/runner"
	"github.com/otfabric/ethernetipctl/internal/types"
)

const vendorNote = `These are Rockwell Automation Logix services (ControlLogix, CompactLogix and compatible
controllers): vendor specific, not part of CIP. Other EtherNet/IP devices refuse them.`

// NewCmd returns the `tag` command with its subcommands.
func NewCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tag",
		Args:  cli.GroupArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
		Short: "Rockwell Logix (vendor-specific): read, watch, write and list controller tags",
		Long: `Read, write and list the tags of a Logix controller by name, and read its structure
templates (UDTs).

` + vendorNote + `

The controller is usually reached through the EtherNet/IP module of its chassis: --route
1/0 for the controller in slot 0. --connected uses a Class 3 connection (Large_Forward_Open,
4000 octets), as Logix programming tools do; requests are otherwise unconnected. Tag names
are controller-scoped (Count), program-scoped (Program:Main.Count), array elements
(Values[3], Grid[1,2]), structure members (Motor.Speed), bits of an integer (Flags.5) or the
tags of I/O modules (Local:1:I.Data[0], one controller-scoped name with colons).`,
	}
	cmd.AddCommand(newReadCmd(g), newReadManyCmd(g), newWatchCmd(g), newWriteCmd(g), newWriteManyCmd(g), newListCmd(g), newTypesCmd(g), newDecodeCmd(g))
	return cmd
}

func newReadCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "read " + "<host[:port]> <tag>",
		Short: "Read a tag (Read Tag; Rockwell Logix)",
		Long: `Read --count elements of a tag with Read Tag, continued with Read Tag Fragmented for
large values. Atomic values and STRINGs are decoded; a structure is shown as hex (use
"tag decode" or --decode to decode it with its templates, one element at a time). A single
bit of a tag (Flags.5) is not read: read the tag.

` + vendorNote,
		Example: `
  ethernetipctl tag read 192.168.1.10 Count --route 1/0
  ethernetipctl tag read 192.168.1.10 Values[2] --count 5 --route 1/0 --format json
  ethernetipctl tag read 192.168.1.10 Program:Main.Speed --route 1/0 --connected
`,
		Args: cobra.ExactArgs(2),
	}
	cfg := config.TagReadConfig{Count: 1}
	runner.RegisterCommandCfg(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { return eip.CheckTagRead(args[1], cfg) },
			func(ctx context.Context) (any, error) { return e.TagRead(ctx, args[0], args[1], cfg) })
	}
	return cmd
}

func newReadManyCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "read-many <host[:port]> <tag> [<tag>...]",
		Short: "Read several tags, with one outcome each (Rockwell Logix)",
		Long: `Read one element of each tag, packed in as few messages as fit (Multiple Service Packet).
Each tag has its own outcome: read, refused (the controller answered with a CIP status, as
for a tag it does not have) or failed (no usable answer). A tag that fails does not hold
back the others; the exit code is then 7.

The values are not of one instant: the controller's program may run between two of them.

` + vendorNote,
		Example: `
  ethernetipctl tag read-many 192.168.1.10 Count Speed Values[2] --route 1/0
  ethernetipctl tag read-many 192.168.1.10 Count Program:Main.Step --route 1/0 --format json
`,
		Args: cobra.MinimumNArgs(2),
	}
	cfg := config.MessagingConfig{}
	runner.RegisterCommandCfg(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { return eip.CheckTagReadMany(args[1:]) },
			func(ctx context.Context) (any, error) { return e.TagReadMany(ctx, args[0], args[1:], cfg) }, runner.WithSuccessExit(eip.ManyExit), runner.WithDone())
	}
	return cmd
}

func newWatchCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "watch <host[:port]> <tag> [<tag>...]",
		Short: "Read chosen tags at an interval and write each round (Rockwell Logix)",
		Long: `Read one element of each tag at once and then every --interval, and write one record per
round, until --count, --duration, a signal or the end of the connection. Each tag has its
own outcome in each round, as in "tag read-many": read, refused or failed.

This is polling: the controller sends nothing on its own, and a value that changed and
changed back between two rounds is not seen. The values of a round are not of one instant.
Rounds do not overlap: one that would begin before the last one ended is left out, and
counted in the next record ("missed"). At most 100 tags, and 100ms or more between rounds.
There is no "all tags": name the tags.

--changes writes the first round in full, and then only the tags whose value or outcome is
another than in the round before; a round without any is not written. A record says when the
controller reports that its tags changed (class 0xAC), such as after a download.

--duration keeps further rounds from beginning; one that began is finished, or fails in
--timeout. A controller that stops to answer is therefore an error, not the end of the time.

A tag that is refused does not end the watch; the exit code is then 7. When an exchange as a
whole fails, the watch ends with that error: it does not connect again. Nothing is written
to the controller. JSON output is one object per line.

` + vendorNote,
		Example: `
  ethernetipctl tag watch 192.168.1.10 Count Program:Main.Step --route 1/0 --interval 500ms
  ethernetipctl tag watch 192.168.1.10 Count --route 1/0 --changes --duration 1m --format json
`,
		Args: cobra.MinimumNArgs(2),
	}
	cfg := config.TagWatchConfig{Interval: time.Second}
	runner.RegisterCommandCfg(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		return runner.RunStream(cmd, g.OutputFormat,
			func() error {
				if err := device.CheckGlobal(g); err != nil {
					return err
				}
				return eip.CheckTagWatch(args[1:], cfg)
			},
			func(ctx context.Context, out *format.StreamWriter) (int, error) {
				return e.TagWatch(ctx, args[0], args[1:], cfg, func(r *types.TagWatchRound) error { return out.Write(r) })
			})
	}
	return cmd
}

func newWriteManyCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "write-many <host[:port]> <tag>=<TYPE>:<value>[,<value>...] [...] --yes",
		Short: "Write several tags, with one outcome each (Rockwell Logix); needs --yes",
		Long: `Write several tags in the order given, packed in as few messages as fit (Multiple Service
Packet). The types and values are those of "tag write"; a single bit is written with
"tag write". Each tag has its own outcome:

  written    the controller confirmed it
  refused    the controller answered with a CIP status that refuses it
  not_sent   nothing was sent for it
  unknown    it was sent and no answer came: it may or may not have been written

The exit code is 7 when a tag is not written. This is not a transaction: a tag that is
refused does not undo or hold back the others, and the controller's program may run between
two of them. A write is never sent twice: after unknown, read the tag and decide.

THIS CHANGES THE CONTROLLER'S DATA, which its program acts on. It needs --yes: without it
nothing is sent and the exit code is 2. All arguments are checked before the first write.
The controller alone decides about the external access of a tag.

` + vendorNote,
		Example: `
  ethernetipctl tag write-many 192.168.1.10 Count=DINT:42 Speed=REAL:12.5 --route 1/0 --yes
  ethernetipctl tag write-many 192.168.1.10 Values[0]=INT:1,2,3 "Name=STRING:line 2" --route 1/0 --yes --format json
`,
		Args: cobra.MinimumNArgs(2),
	}
	cfg := config.TagWriteManyConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, cli.RouteFromFlagOnly)
	runner.Changes(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { _, _, err := eip.CheckTagWriteMany(args[1:], cfg.Yes); return err },
			func(ctx context.Context) (any, error) { return e.TagWriteMany(ctx, args[0], args[1:], cfg) }, runner.WithSuccessExit(eip.ManyExit), runner.WithChange(runner.Always))
	}
	return cmd
}

func newDecodeCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "decode <host[:port]> <tag>",
		Short: "Read a structure tag and decode it with its templates (Rockwell Logix)",
		Long: `Read a structure tag (a UDT, or an element of an array of them) and decode its members
with the templates the controller reports: "tag read --decode".

` + vendorNote,
		Example: `
  ethernetipctl tag decode 192.168.1.10 Motors[1] --route 1/0
`,
		Args: cobra.ExactArgs(2),
	}
	cfg := config.TagReadConfig{Count: 1, Decode: true}
	runner.RegisterCommandCfg(cmd, &cfg.MessagingConfig)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { return eip.CheckTagRead(args[1], cfg) },
			func(ctx context.Context) (any, error) { return e.TagRead(ctx, args[0], args[1], cfg) })
	}
	return cmd
}

func newWriteCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "write <host[:port]> <tag> --type T --value V[,V...] --yes",
		Short: "Write a tag (Write Tag; Rockwell Logix); needs --yes",
		Long: `Write a tag with Write Tag (Write Tag Fragmented for large values): --value encoded as
--type, which must be the tag's type; several comma-separated values write consecutive
array elements from the one named. A name that ends in a bit number (Flags.5) sets or
clears that bit with Read-Modify-Write: --type is then the integer type of the tag and
--value 0 or 1.

THIS CHANGES THE CONTROLLER'S DATA, which its program acts on. It needs --yes: without it
nothing is sent and the exit code is 2.

` + vendorNote,
		Example: `
  ethernetipctl tag write 192.168.1.10 Count --type DINT --value 42 --route 1/0 --yes
  ethernetipctl tag write 192.168.1.10 Values[0] --type INT --value 1,2,3 --route 1/0 --yes
  ethernetipctl tag write 192.168.1.10 Flags.5 --type DINT --value 1 --route 1/0 --yes
  ethernetipctl tag write 192.168.1.10 Name --type STRING --value "line 2" --route 1/0 --yes
`,
		Args: cobra.ExactArgs(2),
	}
	cfg := config.TagWriteConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, func(c *cobra.Command) { _ = cli.RegisterEnumFlagCompletion(c, "type", eip.TagTypes) }, cli.RouteFromFlagOnly)
	runner.Changes(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		cfg.ValueGiven = cmd.Flags().Changed("value")
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { _, _, _, err := eip.CheckTagWrite(args[1], cfg); return err },
			func(ctx context.Context) (any, error) { return e.TagWrite(ctx, args[0], args[1], cfg) }, runner.WithChange(runner.Always))
	}
	return cmd
}

func newListCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <host[:port]>",
		Short: "List the tags of a controller (Rockwell Logix)",
		Long: `List the controller-scoped tags, or with --program the tags of a program, from the
Symbol object, with their types, array dimensions and instances, and the controller's
project name. System tags and the names of programs are left out unless --system.

` + vendorNote,
		Example: `
  ethernetipctl tag list 192.168.1.10 --route 1/0
  ethernetipctl tag list 192.168.1.10 --route 1/0 --program Main --format table
`,
		Args: cobra.ExactArgs(1),
	}
	cfg := config.TagListConfig{}
	runner.RegisterCommandCfg(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { return nil },
			func(ctx context.Context) (any, error) { return e.TagList(ctx, args[0], cfg) })
	}
	return cmd
}

func newTypesCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "types <host[:port]> <template-id>",
		Short: "Show a structure template and its members (Rockwell Logix)",
		Long: `Read a structure template (Template object instance: the "template" of a structure tag
in the JSON of "tag list") and list its members with their types, offsets and array lengths.
Members the compiler generates (the hosts of BOOL members) are marked hidden.

` + vendorNote,
		Example: `
  ethernetipctl tag types 192.168.1.10 0x123 --route 1/0
`,
		Args: cobra.ExactArgs(2),
	}
	cfg := config.MessagingConfig{}
	runner.RegisterCommandCfg(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := device.Env(cmd, g)
		return device.Formatted(cmd, g, func() error { return nil },
			func(ctx context.Context) (any, error) { return e.TagTemplate(ctx, args[0], args[1], cfg) })
	}
	return cmd
}
