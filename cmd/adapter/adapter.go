// SPDX-License-Identifier: MIT

// Package adapter holds `ethernetipctl adapter`: the simulated EtherNet/IP adapter.
package adapter

import (
	"context"
	"fmt"
	"sync"

	"github.com/spf13/cobra"

	"github.com/otfabric/ethernetipctl/cmd/device"
	"github.com/otfabric/ethernetipctl/internal/adapter"
	"github.com/otfabric/ethernetipctl/internal/cli"
	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/runner"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// NewCmd returns the `adapter` command.
func NewCmd(g *config.Global) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "adapter",
		Aliases: []string{"server"},
		Short:   "Run a simulated EtherNet/IP adapter (target) and stream its events",
		Long: `Serve a simulated EtherNet/IP adapter with go-ethernetip's server: sessions on TCP,
ListIdentity and ListServices on UDP (at the same port), the Identity, Message Router,
Assembly, Connection Manager, Port, TCP/IP Interface and Ethernet Link objects, explicit
messages unconnected and over Class 3 connections, and Class 0/1 I/O connections to its
assemblies. "server" is an alias.

The adapter is described by a model file (--config, YAML or JSON; see docs/adapter-config.md)
or by flags: the identity flags, --assembly instance:kind[:size] (default: input 100 and
output 150 of 32 octets, configuration 151 of 10, heartbeat points 152 input-only and 153
listen-only), --echo (output data copied to the input assembly of the same size) and
--logix (an emulated Rockwell Logix tag database with demo tags, for the "tag" commands).
Flags given with --config override the model's identity. --max-io-timeout and
--max-io-production set how slow an I/O connection may be and how much all of them produce.

--project serves a Rockwell Logix project (L5X) as a simulated controller, in place of a
model: its tags, data types, access and values. No logic runs, and what cannot be simulated is
left out; --check lists it and does not listen. --scenario is a file with values to set at
given times, and with faults: requests that are refused, late or lose their answer. With
--project only the clients that --allow-client names are let in, unless --allow-any-client is
given.

Every event (listening, connected, disconnected, connection-opened, connection-closed,
assembly-write, tag-write, reset, with --requests every request, stopping) is written to
stdout as it happens: a line of text, a JSON object per line, or a table row. Up to 1024
events wait for stdout; while stdout does not keep up the adapter goes on serving, the
events beyond those are left out, and a "dropped" event counts them. With --debug, a
"log-dropped" event after "stopping" counts the trace entries go-ethernetip left out, and
an "abandoned" event the server goroutines still writing it after 5 s.
It runs until interrupted (Ctrl-C) or for --duration. It listens on 127.0.0.1 (loopback)
by default: to serve a scanner or a PLC on the network, give --listen an interface
address, or 0.0.0.0 for every interface. Without --project it accepts every client. "connections" against the adapter shows its connection counters.`,
		Example: `
  # The default adapter on 127.0.0.1:44818, I/O on UDP 2222, outputs echoed to inputs
  ethernetipctl adapter --echo

  # On every interface, for a scanner or a PLC on the network
  ethernetipctl adapter --listen 0.0.0.0 --echo

  # I/O connections that time out after up to 30 minutes
  ethernetipctl adapter --echo --max-io-timeout 30m

  # A free I/O port, with Logix tags, events as JSON Lines
  ethernetipctl adapter --io-address 127.0.0.1:0 --logix --format json

  # From a model
  ethernetipctl adapter --config adapter.yaml --duration 60s

  # A Logix project as a simulated controller: what is served, then serve it to this computer
  ethernetipctl adapter --project line.L5X --allow-client 127.0.0.1 --check
  ethernetipctl adapter --project line.L5X --allow-client 127.0.0.1 --scenario scenario.yaml
`,
		Args: cobra.NoArgs,
	}
	cfg := config.AdapterConfig{}
	runner.RegisterCommandCfg(cmd, &cfg, func(c *cobra.Command) {
		_ = c.MarkFlagFilename("config", "yaml", "yml", "json")
		_ = c.MarkFlagFilename("scenario", "yaml", "yml", "json")
		_ = c.MarkFlagFilename("project", "L5X", "l5x")
	})
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if cfg.Check {
			return device.Formatted(cmd, g, func() error { _, err := adapter.ListenAddress(cfg.Listen, g.Port); return err },
				func(ctx context.Context) (any, error) { return adapter.Check(ctx, &cfg) }, runner.WithSuccessExit(adapter.CheckExit))
		}
		var prepared *adapter.Prepared // read once: a file may be a pipe
		return runner.RunStream(cmd, g.OutputFormat,
			func() error {
				if err := device.CheckGlobal(g); err != nil {
					return err
				}
				if _, err := adapter.ListenAddress(cfg.Listen, g.Port); err != nil {
					return err
				}
				var err error
				prepared, err = adapter.Prepare(cmd.Context(), &cfg)
				return err
			},
			func(ctx context.Context, out *format.StreamWriter) (int, error) {
				// log runs on the adapter's event goroutine, which may outlive Run when
				// stdout does not take the last events.
				var mu sync.Mutex
				var writeErr error
				log := func(e types.AdapterEvent) {
					err := out.Write(&e)
					mu.Lock()
					defer mu.Unlock()
					if err != nil && writeErr == nil {
						writeErr = err
					}
				}
				if v := cli.FromVariable(cmd, "listen", "ETHERNETIPCTL_LISTEN"); v != "" && !adapter.Loopback(cfg.Listen) {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "listening beyond this computer: the address %s is that of %s\n", cfg.Listen, v)
				}
				// The trace of the server has a goroutine and a count of its own.
				trace := cmd.ErrOrStderr()
				if n, ok := trace.(*format.Notes); ok {
					trace = n.Unwrap()
				}
				env := eip.Env{Global: g, Stderr: trace}
				if err := prepared.Run(ctx, g, env.Logger(), log); err != nil {
					return 0, err
				}
				mu.Lock()
				defer mu.Unlock()
				if writeErr != nil {
					return 0, errs.Output(errs.CodeOutputWriteFailed, writeErr)
				}
				return errs.ExitOK, nil
			})
	}
	return cmd
}
