# Testing

How ethernetipctl is tested, where each part runs, and what a failure on `main` means. How to write a test (fixtures, golden files, prerequisite switches) is in [CONTRIBUTING.md](CONTRIBUTING.md#testing).

The tests need no hardware: they run the command tree and the built binary against go-ethernetip's own server, adapter and Logix tag server on loopback. What that shows, and what it does not, is in the README's [What is verified](README.md#what-is-verified).

## Commands

| Command | What it runs |
|---|---|
| `make check` | The local gate, as CI runs it: format, lint, vet, the 32-bit typecheck, govulncheck, the race tests and both coverage gates |
| `make test` | The tests with the race detector |
| `make coverage` | Whole-module coverage; fails below 90% (`COVERAGE_MIN`) |
| `make coverage-pkg-check` | Fails when a package is below 85% (`COVER_PKG_MIN`) |
| `make fuzz` | Every fuzz target for `FUZZTIME` (10 s by default; targets are discovered, never listed) |
| `make e2e` | Builds the binary and runs [`e2e/`](e2e) (build tag `e2e`) against it: `main`, exit codes, signals, and a project compared with the simulated controller |
| `make cross` | Typechecks the module, tests included, for the 32-bit release target linux/arm/v7 |

## Tiers

| Tier | Trigger | Workflow | Contents |
|---|---|---|---|
| Pull request | every pull request | `pr.yml` → `ci.yml`, `docs.yml` | The shared Go CI on Go 1.26 and 1.27 (race tests, coverage gate 90%, fuzz 10 s per target, govulncheck), the per-package floor with the prerequisite switches set, the 32-bit typecheck, the e2e suite, the tests and the e2e suite on [Windows](#windows), and the documents against the code (docsync, otfabric-policy) |
| Main | every push to `main` | `ci.yml`, `docs.yml` | The same, on the merged result |
| Nightly | 03:17 UTC, or by hand | `nightly.yml` | Every fuzz target for 10 minutes (a job each, failing inputs uploaded), the tests with `GOARCH=386` (a 32-bit `int`, executed and not only typechecked), and the race tests five times on 1, 2 and 4 CPUs |

The chaos tests (`cmd/chaos_test.go`: a proxy that delays or cuts the traffic, an adapter that vanishes during `io`, an interrupt) run in every tier with the other tests.

There is no interop suite in this repository: the protocol is go-ethernetip's, and so is its interoperability evidence.

## Windows

The job `windows` of `ci.yml` runs on GitHub's own Windows machines, amd64 (`windows-2025`) and arm64 (`windows-11-arm`), without emulation: all unit and command tests, a build of the executable, and the e2e suite against it, which starts the simulated controller and compares a project with it. It is part of `ci`, and so of the required check of a pull request that changes code. `ETHERNETIPCTL_REQUIRE_UDP`, `_LINKS` and `_MULTICAST` are set: without the simulator's UDP port, links or multicast a test fails there and does not skip.

What differs from Linux, and why:

| On Windows | Why |
|---|---|
| No race detector on arm64 | Go's race detector does not support windows/arm64 |
| Ctrl-Break stands for SIGINT and SIGTERM in the e2e suite | There are no signals. Go reports Ctrl-C and Ctrl-Break both as an interrupt, and only Ctrl-Break can be sent to one process group. Closing the console window is not tested |
| No test of the mode `0600`, nor of a file without read permission | There are no POSIX file modes (`TestOutputFilesAreCreated0600`, and parts of the tests of hostile files) |
| No endless input from a FIFO | There is no `mkfifo` (`cmd/hostile_fifo_unix_test.go`) |
| No file names with control characters | The file system refuses them (`TestEDSCodegenFileName`) |
| No full device | `/dev/full` is of Linux (`TestWriteOutputWriteFails`) |
| `--force` refuses a link to a directory, and replaces one to a device | Tested as it is ([LIMITATIONS.md](LIMITATIONS.md#files-written-with---output)) |

The installer for Windows is tested in [otfabric/install](https://github.com/otfabric/install): every week it installs each published tool on Windows amd64 and arm64 and runs it.

## Failures on main

A test that fails on `main`, in a push run or a nightly run, is a finding, not noise:

- It is recorded in an issue. `scheduled-failure.yml` does that: a nightly run, or a run of CI or Docs on a push to `main`, that does not succeed opens an issue titled "<workflow> failed on main" with the label `bug`, or comments on the one still open.
- A rerun may unblock work, but "it passed on rerun" is not a cause. The issue stays open until the failure has been reproduced (repeated under CPU contention if it is rare: `go test -race -count=20 -cpu=1,2,8 -run 'TestX' ./pkg`) and the code or the test fixed.
- A failing fuzz input is kept: the nightly job uploads `testdata/fuzz/`, and the input is committed with the fix as a regression case.
