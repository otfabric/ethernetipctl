// SPDX-License-Identifier: MIT

// Package cmd is the command tree of ethernetipctl.
package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/otfabric/ethernetipctl/cmd/adapter"
	"github.com/otfabric/ethernetipctl/cmd/device"
	"github.com/otfabric/ethernetipctl/cmd/eds"
	"github.com/otfabric/ethernetipctl/cmd/generate"
	"github.com/otfabric/ethernetipctl/cmd/project"
	"github.com/otfabric/ethernetipctl/cmd/snapshot"
	"github.com/otfabric/ethernetipctl/cmd/tag"
	"github.com/otfabric/ethernetipctl/internal/buildinfo"
	clihelp "github.com/otfabric/ethernetipctl/internal/cli"
	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/runner"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// SetBuildMeta is called from main before Execute; values come from ldflags -X main.*.
func SetBuildMeta(version, tag, commit, buildDate string) {
	buildinfo.Set(version, tag, commit, buildDate)
}

// NewRootCmd builds the command tree. Every call returns a fresh tree, with the flags of
// every command at the defaults the environment gives them. A malformed variable panics. Cobra
// keeps the flags of a tree with completions until the process ends.
func NewRootCmd() *cobra.Command {
	root := newRoot()
	registerCompletions(root)
	if err := runner.EnvironmentError(root); err != nil {
		panic("ethernetipctl: " + err.Error())
	}
	return root
}

// newRoot builds the command tree also when a variable is malformed, without the value of that
// one: [runner.EnvironmentError] tells of it. It has no completions.
func newRoot() *cobra.Command {
	g := config.NewGlobal()
	root := &cobra.Command{
		Use:   "ethernetipctl",
		Short: "EtherNet/IP and CIP command-line originator, diagnostics and adapter simulator",
		Long: `ethernetipctl speaks EtherNet/IP, the industrial Ethernet protocol of ODVA with the Common
Industrial Protocol (CIP) on top, used by programmable controllers, I/O adapters, drives
and sensors.

As an originator it finds devices (discover, one ListIdentity request; it never scans),
identifies them, reads and writes attributes with explicit messages (unconnected, routed
through a backplane, or over Class 3 connections), opens and closes connections, exchanges
I/O data, and diagnoses a device step by step. "tag" reads and writes the tags of Rockwell
Logix controllers (vendor specific). "eds" inspects, validates, generates and turns into Go
code Electronic Data Sheets. "project" inspects, validates and compares Logix projects (L5X),
and "generate go" turns one into Go code. "snapshot" saves the values of chosen Logix tags
in a file and compares them. "adapter" simulates a device.

A device is named as host[:port]: an IPv4 address or a host name, port 44818 unless
--port or the host says otherwise. Commands that change a device (write, reset, assembly
write, tag write, tag write-many, forward-close, io with output data, io and forward-open
with --config-data) need --yes and send nothing without it. Their errors say whether the
change was sent.

Results go to stdout as text, a table or JSON (--format); progress and diagnostics go to
stderr. Exit codes are stable: see docs/exitcodes.md.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	runner.RegisterPersistentCfg(root, g)
	runner.RegisterStdoutFormatCompletion(root)
	root.AddCommand(device.Commands(g)...)
	root.AddCommand(
		eds.NewCmd(g),
		tag.NewCmd(g),
		project.NewCmd(g),
		generate.NewCmd(g),
		snapshot.NewCmd(g),
		adapter.NewCmd(g),
		newCompletionCmd(),
		newVersionCmd(g),
	)
	return root
}

func newVersionCmd(g *config.Global) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print the version of ethernetipctl",
		Long: `Print the version of ethernetipctl on one line: version, tag, commit, build date, Go
version and platform. --json, or --format json, prints it as one JSON object.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := runner.AttachOutputFormat(cmd, g.OutputFormat)
			if err != nil {
				return err
			}
			info := buildinfo.Get("ethernetipctl")
			line := info.String()
			if asJSON || f == format.FormatJSON {
				line = info.JSON()
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), line); err != nil {
				return errs.Output(errs.CodeOutputWriteFailed, err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the version as one JSON object")
	return cmd
}

// Execute runs the root command and returns the process exit code (main should call os.Exit).
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, hungUp := context.WithCancel(ctx)
	defer hungUp()
	onHangup(ctx, hungUp)
	// The first signal ends a command in order. A second one ends the process, also when the
	// command waits for something that no signal interrupts, such as a pipe.
	context.AfterFunc(ctx, stop)
	// A reader of stdout or stderr that went away (a closed pipe) is a write that fails, and
	// the command ends in order: it closes its connections, and exits 10.
	signal.Ignore(syscall.SIGPIPE)
	return Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

// onHangup calls end when the terminal of the process closes, or its ssh session ends (SIGHUP; of
// Windows the runtime makes a SIGTERM), unless the signal is ignored already, as by nohup. A second
// SIGHUP does not end the process, as a second signal otherwise does: one terminal that closes can
// give two, of the system and of the shell.
func onHangup(ctx context.Context, end func()) {
	if signal.Ignored(syscall.SIGHUP) {
		return
	}
	hangups := make(chan os.Signal, 1)
	signal.Notify(hangups, syscall.SIGHUP)
	go func() {
		select {
		case <-hangups:
			end()
		case <-ctx.Done():
		}
	}()
}

// Run executes ethernetipctl with args, writing to stdout and stderr, and returns the exit
// code. It is Execute without the process: what the tests drive.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	stdout = format.NewOutput(stdout)
	notes := format.NewNotes(stderr)
	inv := &runner.Invocation{}
	code := execute(ctx, inv, args, stdout, notes)
	if inv.Stream {
		// A stream ends at its time, also when nobody reads what it says of itself.
		ended, cancel := context.WithCancel(ctx)
		cancel()
		ctx = ended
	}
	notes.End(ctx)
	return code
}

// execute is Run with the writers of one invocation.
func execute(ctx context.Context, inv *runner.Invocation, args []string, stdout, stderr io.Writer) int {
	root := newRoot()
	if err := runner.EnvironmentError(root); err != nil {
		// The configuration of every command is read when the tree is built.
		cmd, _, ferr := root.Find(args)
		if ferr != nil {
			cmd = root
		}
		if f, ok := runner.RequestedFormat(cmd, args); ok {
			inv.SetOutputFormat(f)
		}
		return runner.RenderFatal(inv, runner.NotRun(cmd, args, err), stdout, stderr, false)
	}
	if slices.Contains(args, cobra.ShellCompRequestCmd) || slices.Contains(args, cobra.ShellCompNoDescRequestCmd) {
		registerCompletions(root)
	}
	root.SetArgs(append([]string{}, args...)) // never nil, for which cobra takes those of the process
	root.SetOut(stdout)
	root.SetErr(stderr)

	ctx = runner.WithInvocation(ctx, inv)
	cmd, err := root.ExecuteContextC(ctx)
	trace, _ := root.PersistentFlags().GetBool("debug")
	if err != nil {
		if !inv.HasOutputFormat {
			// Cobra failed before the command recorded its format: honour --format (or
			// ETHERNETIPCTL_FORMAT) all the same.
			if f, ok := runner.RequestedFormat(cmd, args); ok {
				inv.SetOutputFormat(f)
			}
		}
		err = usageError(unknownSubcommand(cmd, args, err))
		if !inv.Started {
			err = runner.NotRun(cmd, args, err)
		}
		return runner.RenderFatal(inv, err, stdout, stderr, trace)
	}
	if err := format.Failed(stdout); err != nil { // of a help text
		return runner.RenderFatal(inv, errs.Output(errs.CodeOutputWriteFailed, err), stdout, stderr, trace)
	}
	if inv.SuccessExitSet {
		return inv.SuccessExitCode
	}
	return errs.ExitOK
}

// unknownSubcommand returns the error for an unknown subcommand of a group command
// ("ethernetipctl tag nope --format json") in place of the error about the first flag:
// Cobra stops at the group, which has none of its subcommands' flags, and reports that
// flag. Any other error is returned as it is.
func unknownSubcommand(cmd *cobra.Command, args []string, err error) error {
	if cmd == nil || !cmd.HasSubCommands() || !strings.HasPrefix(err.Error(), "unknown flag") {
		return err
	}
	depth := len(strings.Fields(cmd.CommandPath())) - 1 // the words after "ethernetipctl"
	words := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") {
			if takesValue(cmd, a) {
				i++ // its value is the next argument
			}
			continue
		}
		words++
		if words <= depth {
			continue
		}
		for _, sub := range cmd.Commands() {
			if sub.Name() == a || sub.HasAlias(a) {
				return err
			}
		}
		return clihelp.UnknownCommand(cmd, a)
	}
	return err
}

// takesValue reports whether the flag arg ("--format", "-o", not "--format=json") names a
// flag of cmd or of one of its subcommands that takes a value, so that the next argument
// is that value rather than a command.
func takesValue(cmd *cobra.Command, arg string) bool {
	if strings.Contains(arg, "=") {
		return false
	}
	name := strings.TrimLeft(arg, "-")
	if !strings.HasPrefix(arg, "--") && len(name) != 1 {
		return false // a group of short flags, or a negative number
	}
	lookup := func(c *cobra.Command) *pflag.Flag {
		if strings.HasPrefix(arg, "--") {
			return c.Flags().Lookup(name)
		}
		return c.Flags().ShorthandLookup(name)
	}
	for _, c := range append([]*cobra.Command{cmd}, cmd.Commands()...) {
		if f := lookup(c); f != nil {
			return f.NoOptDefVal == ""
		}
	}
	return false
}

// usageError classifies what Cobra itself rejects (an unknown command or flag, a missing
// required flag, a value a flag cannot hold) as a usage error: exit code 2.
func usageError(err error) error {
	if _, ok := errs.As(err); ok {
		return err
	}
	return errs.New(errs.KindUsage, errs.CodeInvalidInput, err.Error(), err)
}
