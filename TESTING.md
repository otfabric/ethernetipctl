# Testing

How ethernetipctl is tested, where each part runs, and what a failure on `main` means. How to write a test (fixtures, golden files, prerequisite switches) is in [CONTRIBUTING.md](CONTRIBUTING.md#testing).

The tests need no hardware: they run the command tree and the built binary against go-ethernetip's own server, adapter and Logix tag server on loopback. What that shows, and what it does not, is in the README's [What is verified](README.md#what-is-verified).

## Commands

| Command | What it runs |
|---|---|
| `make check` | The local gate, as CI runs it: format, lint, vet, the 32-bit typecheck, govulncheck, the tests with and without the race detector, the flood tests and both coverage gates |
| `make test` | The tests with the race detector. Some that repeat work on much data in one goroutine repeat it less often then (`raceDetector` in `cmd`) |
| `make test-whole` | The tests without the race detector, each with all its rounds |
| `make coverage` | Whole-module coverage; fails below 90% (`COVERAGE_MIN`) |
| `make coverage-pkg-check` | Fails when a package is below 85% (`COVER_PKG_MIN`) |
| `make fuzz` | Every fuzz target for `FUZZTIME` (10 s by default; targets are discovered, never listed) |
| `make flood` | The tests of `discover` among datagrams without end (build tag `flood`), by themselves: they fill the loopback of the host |
| `make e2e` | Builds the binary and runs [`e2e/`](e2e) (build tag `e2e`) against it: `main`, exit codes and signals |
| `make interop` | Builds the container image and runs [`interop/`](interop) (build tag `interop`, needs Docker): the image as a simulated Logix controller against ten independent clients |
| `make cross` | Typechecks the module, tests included, for the 32-bit release target linux/arm/v7 |

## Tiers

| Tier | Trigger | Workflow | Contents |
|---|---|---|---|
| Pull request | every pull request | `pr.yml` → `ci.yml`, `docs.yml` | The shared Go CI on Go 1.26 and 1.27 (race tests, coverage gate 90%, fuzz 10 s per target, govulncheck), the per-package floor with the prerequisite switches set, the 32-bit typecheck, the e2e suite, the flood tests on a runner of their own, the interop suite on amd64 and arm64 (`interop.yml`), and the documents against the code (docsync, otfabric-policy) |
| Main | every push to `main` | `ci.yml`, `docs.yml` | The same without the interop suite, on the merged result |
| Nightly | 03:17 UTC, or by hand | `nightly.yml` | Every fuzz target for 10 minutes (a job each, failing inputs uploaded), the tests with `GOARCH=386` (a 32-bit `int`, executed and not only typechecked), and the race tests five times on 1, 2 and 4 CPUs |

The chaos tests (`cmd/chaos_test.go`: a proxy that delays or cuts the traffic, an adapter that vanishes during `io`, an interrupt) run in every tier with the other tests.

The interop suite covers three things: `adapter --project`, in its container image, read and written by clients of other authors; the snapshot commands and `tag watch` against the published image; and the guides. All other interoperability evidence is go-ethernetip's.

### Independent clients and the simulated controller

The images of [ethernetip-interop](https://github.com/otfabric/ethernetip-interop) v0.11.0, by digest. Each client has a simulated controller of its own, made of [`interop/testdata/plant.L5X`](interop/testdata/plant.L5X).

| Client | Read | Tag list | Write | Refused where the project says so | Only when named | What it does after a lost answer to a write |
|---|---|---|---|---|---|---|
| pycomm3, pylogix, gologix, eip-rs, node-ethernet-ip, cB-Sigma enip | yes | yes | yes | yes | yes | reports a failure; the write was done |
| libplctag | yes | yes | yes | yes | yes | **sends the write again by itself** and reports success; it was done twice ([known difference](#known-difference-libplctag-repeats-a-write)) |
| cpppo, etherip | yes | has none | yes | yes | yes | reports a failure; the write was done |
| go-ethernet-ip (loki-os) | yes | yes | its image has no write | yes (read) | yes | not tested |

The code of `generate go` for the same project reads and writes the same simulated controller, and each client sees what it wrote, and it what they wrote.

This suite is a required check of every pull request that changes code, on amd64 and arm64, with the image of that architecture. `TestGeneratedCode` in it, the generated code and the independent clients on one controller, stays: it is what shows that the code we generate and other implementations agree.

Read and written are tags of the controller and of a program, a member of a structure, and an alias. This shows that these clients work with the simulated controller, and not that it behaves as a real one, which is not tested.

#### Known difference: libplctag repeats a write

`TestLostAnswer`: the controller does a write, and its answer does not arrive. libplctag 2.7.3 closes the connection after 2 s without an answer, opens another, sends the request again and reports the result of the second one. The controller did the write twice (two `tag-write` events, over two connections) and the caller is told of one success. For a value that is set this is harmless; for a write that is not the same when done twice it is not.

- **The resend is deliberate, and there is no option to turn it off.** The request goes back to the queue whether it reads or writes ([`session.c` of v2.7.4](https://github.com/libplctag/libplctag/blob/7e02de4638ae9f2e41dad425a5f74154d1583371/src/libplctag/protocols/ab/session.c#L2187-L2202)), since v2.6.6. Whether that is meant for writes, we do not know; it is asked upstream in [libplctag/libplctag#705](https://github.com/libplctag/libplctag/issues/705).
- **A shorter timeout is no solution.** With a timeout of 1 s, `plc_tag_write` of 2.7.4 sent the write once and returned `PLCTAG_ERR_TIMEOUT` (one run against its own `ab_server`). The caller then still does not know whether the write was done, and a controller that needs longer to answer makes it fail.
- **Documented for the creation of a tag** ([wiki](https://github.com/libplctag/libplctag/wiki/Tag-Creation)), not for `plc_tag_write`.
- The test expects this of the pinned image of libplctag 2.7.3 only, exactly two writes over two connections, and the contrary of every other client. When a new version changes it, the test fails, and this section is due.

### Snapshots and the published simulator

`TestSnapshots` and `TestSnapshotValues` run `snapshot` and `tag watch` of the image under test against the simulated controller of the released image v0.16.0, by digest, so that a mistake which the two sides of one checkout would share shows. An independent client changes a tag, and the comparison names that tag and its alias and no other; the values that a careless format loses (the largest LINT, `-0`, infinities, the bits of a NaN, a STRING with control characters, two dimensions, nested structures) have the text that is documented. Both are required, and stay. They do not show how a real controller answers.

### The guides

`TestGuides` runs every command of [docs/guides](docs/guides/README.md) as it is written there, against the image that the guides name, and compares what is printed. The tool is that of the checkout; `ETHERNETIPCTL_GUIDES_TOOL` names a released one. It uses port 44818 and a container named `plc`, and does not start when there is one.

## Failures on main

A test that fails on `main`, in a push run or a nightly run, is a finding, not noise:

- It is recorded in an issue. `scheduled-failure.yml` does that: a nightly run, or a run of CI or Docs on a push to `main`, that does not succeed opens an issue titled "<workflow> failed on main" with the label `bug`, or comments on the one still open.
- A rerun may unblock work, but "it passed on rerun" is not a cause. The issue stays open until the failure has been reproduced (repeated under CPU contention if it is rare: `go test -race -count=20 -cpu=1,2,8 -run 'TestX' ./pkg`) and the code or the test fixed.
- A failing fuzz input is kept: the nightly job uploads `testdata/fuzz/`, and the input is committed with the fix as a regression case.
