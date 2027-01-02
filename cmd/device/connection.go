// SPDX-License-Identifier: MIT

package device

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/otfabric/ethernetipctl/internal/cli"
	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/runner"
	"github.com/otfabric/ethernetipctl/internal/types"
)

func newSessionCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "session " + hostUse,
		Aliases: []string{"connect"},
		Short:   "Open a session (and a Class 3 connection) and show it",
		Long: `Open a TCP connection and register an encapsulation session, and with --connected also
open a connected (Class 3) messaging connection to the Message Router with Forward_Open.
Show the session handle and the connection's IDs, triad and actual packet intervals, keep
them for --hold, then close them (Forward_Close, UnRegisterSession). "connect" is an alias.

Use it to check that a device accepts sessions and connections, and how many: run several
with --hold. A Class 3 connection ends with its session. --route, --large and --size are
about that connection: without --connected they are refused.`,
		Example: `
  ethernetipctl session 192.168.1.10
  ethernetipctl session 192.168.1.10 --connected --large --hold 30s
`,
		Args: cobra.ExactArgs(1),
	}
	cfg := config.SessionConfig{}
	runner.RegisterCommandCfg(cmd, &cfg)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := Env(cmd, g)
		return Formatted(cmd, g, func() error {
			if cfg.Connected {
				return nil
			}
			return needsConnected(cmd, "route", "large", "size")
		}, func(ctx context.Context) (any, error) { return e.Session(ctx, args[0], cfg) }, runner.WithDone())
	}
	return cmd
}

// needsConnected refuses the flags of a Class 3 connection on the command line of a session
// without one: they would do nothing.
func needsConnected(cmd *cobra.Command, flags ...string) error {
	for _, f := range flags {
		if cmd.Flags().Changed(f) {
			return errs.InvalidInput(errs.CodeInvalidFlagCombination, "--"+f+" is for the connection of --connected: a session alone does not use it", nil)
		}
	}
	return nil
}

const ioPathHelp = `The connection path names the assemblies: --config (the configuration instance, sent as
instance 0 when it is 0), --output (the O->T connection point: the output assembly, or a
heartbeat point for input-only and listen-only connections) and --input (the T->O point:
the input assembly).
--output-size and --input-size are the data sizes without sequence count and run/idle
header; the connection sizes of Forward_Open add them (O->T carries the 32-bit run/idle
header, T->O is modeless; an output size of 0 is a heartbeat). --rpi is the requested
packet interval of both directions.
--config-data is configuration data in the connection path: the target writes it to the
configuration assembly when it accepts the connection. THAT CHANGES THE DEVICE, so it
needs --yes: without it nothing is sent and the exit code is 2.`

func newForwardOpenCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forward-open " + hostUse + " --output N --input N --rpi D [--config N] [--output-size N] [--input-size N] [--config-data HEX --yes]",
		Short: "Test a Forward_Open of an I/O connection, then close it again",
		Long: `Send a Forward_Open of a Class 1 cyclic I/O connection and show the target's answer: the
connection IDs, the actual packet intervals and the connection triad. No I/O data is
exchanged ("io" does that). Unless --keep, the connection is closed again with
Forward_Close at once.

With --keep the connection stays open on the target until it times out for lack of data
(RPI x 4 << --timeout-multiplier) or "forward-close" closes it with the triad shown and
the same path flags. Some targets keep it after the timeout too, and refuse every other
originator with 0x0106 until it is closed. Give the triad with --connection-serial and --originator-serial to
choose it.

` + ioPathHelp + `

A refusal is reported with the Connection Manager's extended status (for example 0x0106
ownership conflict, 0x0109 invalid connection size, 0x0127 invalid O->T size): exit code 6.`,
		Example: `
  # OpENer's sample application: exclusive owner 151/150/100 of 32 octets
  ethernetipctl forward-open 192.168.1.10 --config 151 --output 150 --input 100 --output-size 32 --input-size 32 --rpi 10ms

  # Input only (heartbeat 152), kept open for a later forward-close
  ethernetipctl forward-open 192.168.1.10 --config 151 --output 152 --input 100 --input-size 32 --rpi 1s --timeout-multiplier 4 --keep
`,
		Args: cobra.ExactArgs(1),
	}
	cfg := config.ForwardOpenConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, cli.RouteFromFlagOnly)
	runner.Changes(cmd, "config-data")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := Env(cmd, g)
		return Formatted(cmd, g, func() error { return eip.CheckForwardOpen(cfg) },
			func(ctx context.Context) (any, error) { return e.ForwardOpen(ctx, args[0], cfg) },
			runner.WithChange(func() bool { return cfg.ConfigData != "" }), runner.WithDone())
	}
	return cmd
}

func newForwardCloseCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forward-close " + hostUse + " --connection-serial N --originator-serial N --output N --input N [--config N] --yes",
		Short: "Close a connection with Forward_Close",
		Long: `Send a Forward_Close for the connection the triad names (--connection-serial,
--originator-vendor, --originator-serial, as "forward-open --keep" showed them) with its
connection path (--config, --output, --input). Targets accept the Forward_Close of a
connection from the host that opened it. Whoever uses the connection loses it, and what the
device then does with outputs it was driven over is the device's choice: it needs --yes;
without it nothing is sent and the exit code is 2.`,
		Example: `
  ethernetipctl forward-close 192.168.1.10 --connection-serial 4711 --originator-serial 305419896 --config 151 --output 152 --input 100 --yes
`,
		Args: cobra.ExactArgs(1),
	}
	cfg := config.ForwardCloseConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, cli.RouteFromFlagOnly)
	runner.Changes(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := Env(cmd, g)
		return Formatted(cmd, g, func() error { _, err := eip.CheckForwardClose(cfg); return err },
			func(ctx context.Context) (any, error) { return e.ForwardClose(ctx, args[0], cfg) }, runner.WithChange(runner.Always))
	}
	return cmd
}

func newIOCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "io " + hostUse + " --output N --input N --rpi D [--output-size N] [--input-size N] [--duration D]",
		Short: "Open an I/O connection and stream its input data",
		Long: `Open a Class 1 I/O connection with the scanner of go-ethernetip and write every input
(T->O) sample as it arrives: one line of text, one JSON object per line (JSON Lines) or one
table row. It runs until interrupted (Ctrl-C), --duration, --count samples, or the end of
the connection (a timeout of the target exits 5). A sample is input data with a new
sequence count: a device that sends the same data again with the old one adds none, so that
--count may never be reached while an input does not change. Connection state and a summary go to
stderr. The first line there has the triad of the connection, before the target is asked for
it: "forward-close" needs it when this process is killed and the target keeps the connection
(0x0106 ownership conflict). Ctrl-C, SIGTERM and a terminal that closes end it in order, with
the connection closed; "nohup" keeps it going without its terminal. Up to 1024 samples, with
at most 4 MiB of data as hex, wait for stdout: when stdout is slower than the target, the
oldest are dropped, the summary counts them and "seq" shows the gap. After Ctrl-C only the
samples already waiting are written.

--timeout bounds connecting and the Forward_Open, each by itself. Closing the connection adds
at most --timeout once more, and a second besides when the Forward_Open had no answer: the
target may have opened the connection all the same, and it is closed again.

` + ioPathHelp + `

A connection with output data (--output-size above 0) WRITES THE OUTPUTS OF THE DEVICE at
every interval: zeros, or --output-data. It needs --yes; without it nothing is sent and the
exit code is 2. --idle sends the output in idle mode, which most devices answer by holding
their outputs in their idle state. An input-only connection (--output the heartbeat point,
--output-size 0) without --config-data writes nothing and needs no --yes.

The I/O endpoint listens on UDP --io-address (default :2222, the port targets send to); a
port other than 2222 is announced to the target in the Forward_Open. With --multicast the
group is joined on the system's choice of interface, or on --multicast-interface. --key
puts an electronic key first in the connection path: a target that is another device
refuses the connection. --route reaches a device behind the target (a module in its
chassis), and is taken only from the command line, as for the other commands that change
a device.`,
		Example: `
  # Input only: watch input assembly 100 through heartbeat point 152
  ethernetipctl io 192.168.1.10 --config 151 --output 152 --input 100 --input-size 32 --rpi 50ms

  # Exclusive owner, writing outputs, for 10 seconds, only changes, as JSON Lines
  ethernetipctl io 192.168.1.10 --config 151 --output 150 --input 100 --output-size 32 --input-size 32 \
      --rpi 10ms --output-data 0102030405060708091011121314151617181920212223242526272829303132 --yes \
      --duration 10s --changes --format json
`,
		Args: cobra.ExactArgs(1),
	}
	cfg := config.IOConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, cli.RouteFromFlagOnly)
	runner.Changes(cmd, "config-data", "output-data", "output-size")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		e := Env(cmd, g)
		return runner.RunStream(cmd, g.OutputFormat,
			func() error {
				if err := CheckCommand(cmd, g); err != nil {
					return err
				}
				_, err := eip.CheckIO(cfg)
				return err
			},
			func(ctx context.Context, out *format.StreamWriter) (int, error) {
				return e.IO(ctx, args[0], cfg, func(r any) error {
					if _, ok := r.(*types.IOLeft); ok && !out.JSON() {
						return nil // stderr has it
					}
					return out.Write(r)
				}, cmd.ErrOrStderr())
			}, runner.WithChange(func() bool { return cfg.OutputSize > 0 || cfg.OutputData != "" || cfg.ConfigData != "" }))
	}
	return cmd
}
