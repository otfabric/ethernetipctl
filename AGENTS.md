# AGENTS.md — ethernetipctl

## What this is

Command-line toolkit for EtherNet/IP and CIP built on [go-ethernetip](https://github.com/otfabric/go-ethernetip): discover, identify, attributes, I/O connections, Logix tags and projects (L5X), EDS files and an adapter simulator. Pure Go, one binary. Profile: **cli**.

## Organisation standards

This repository follows **otfabric/engineering policy 1.11**, profile **cli** (`.otfabric/policy.yaml`, mode `enforce`). Where this file and the organisation standards disagree, this file wins here — say so in your report.

## Where the truth lives

| Question | Source |
|---|---|
| Exit codes (script-facing API) | docs/exitcodes.md |
| JSON output contract | docs/json-output.md |
| Commands and usage | README.md |
| How to contribute | CONTRIBUTING.md |
| How to test, CI tiers, failures on main | TESTING.md |
| What is not supported, and the bounds | LIMITATIONS.md |
| How a command flows, which goroutines run | ARCHITECTURE.md |
| Protocol behaviour | go-ethernetip |
| Release history | RELEASE.md (`## vX.Y.Z` … `---`) |

## Hard rules

1. Exit codes and JSON output are a public contract: a change is called out in RELEASE.md and documented in docs/exitcodes.md or docs/json-output.md.
2. Never lower `COVERAGE_MIN` or the CI `coverage-min`, add lint suppressions without a reason, or skip or delete tests to make CI pass.
3. Never invent protocol semantics or claim interoperability or conformance beyond recorded evidence; protocol questions go to go-ethernetip.
4. `github.com/otfabric/*` dependencies are pinned to released tags; no committed `replace` directives.
5. A command that changes a device needs `--yes`, validated before any connection is opened; `--yes` never has an environment variable.
6. Protocol logic belongs in go-ethernetip: the CLI parses flags, calls the library and renders results.
7. An error that reaches the user is an `*errs.Error` with a kind and a stable code (`internal/errs`, `eip.WrapError`); a new code goes into docs/exitcodes.md.

## Commands

| When you change… | Run |
|---|---|
| anything | `make check` |
| the command line, exit codes or `main` | `make e2e` (builds the binary and runs it) |
| `adapter --project`, `generate go`, the image or `packaging/` | `make interop` (Docker); its tests are a required check and are not removed |
| 32-bit relevant code (linux/arm/v7 is a release target) | `make cross` |
| documented commands | `make examples` (regenerates docs/examples.md) |

## Definition of Done

`make check` green; tests for new commands, error paths included; exit codes and JSON documented; RELEASE.md section for user-visible changes.

## Git and releases

Branches and PRs. Do not push to `main`, tag or run the Release workflow unless the maintainer asks in the session.
