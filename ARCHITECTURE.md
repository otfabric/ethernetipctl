# Architecture

ethernetipctl is a command line over [go-ethernetip](https://github.com/otfabric/go-ethernetip). The protocol is the library's; the tool turns flags into calls, results into output, and errors into exit codes. The directories are listed in the README's [Project structure](README.md#project-structure).

## A command, from flags to exit code

1. **`main` → `cmd.Execute` → `cmd.Run`.** `Execute` installs the signal context (SIGINT, SIGTERM, SIGHUP) and calls `Run(ctx, args, stdout, stderr)`, which builds the Cobra tree and returns the exit code. The tests drive `Run` directly; `make e2e` drives the built binary.
2. **Flags and environment → configuration.** Each command registers a configuration struct (`internal/config`) whose fields carry their flag, environment variable and description (`runner.RegisterCommandCfg`). `--yes` has no variable, and a command that changes a device takes a route only from `--route`.
3. **Validate, then connect.** `runner.RunFormattedChecked` and `runner.RunStream` take a `validate` function that runs before anything is sent: invalid input exits 3, a change without `--yes` exits 2 (`confirmation_required`), and no connection is opened.
4. **The work.** `internal/eip` does what a command does with go-ethernetip (`client`, `scanner`, `logix`, `eds`, `l5x`, `logixproject`, `logixsnapshot`), with the timeout and route of the global flags, and returns a result from `internal/types`. `internal/adapter` builds and runs a go-ethernetip `server` from a model.
5. **Output.** `internal/format` writes the result as text, JSON or a table, or, for `io` and `adapter`, one record per sample or event (`StreamWriter`). A result is written in parts of 64 KiB while it is made, and a list that can be long is a `format.Items`, which makes each item when it is written: no result stands in memory a second time. An output that fails or is interrupted after its first part ends there (`UntilDone`), and is an error of the command.
6. **Errors.** Library errors are classified once, in `eip.WrapError`, into an `*errs.Error` with a kind and a stable code; `errs.ExitCodeForKind` gives the exit code and `runner.RenderFatal` writes the one `error:` line or JSON error object. The contract is [docs/exitcodes.md](docs/exitcodes.md), which a test keeps complete.

## Concurrency

The tool starts at most three goroutines of its own in the adapter, and one at a time in `tag watch`, and in `io` one that waits for the end beside one that writes; the rest belong to go-ethernetip, which the tool closes once per object.

- **The adapter's emitter** (`internal/adapter/run.go`) writes events to stdout. The server's callbacks never wait for it: `emit` queues up to 1024 events and counts the rest. At the end it gets 1 s to drain, then is left to finish with the output.
- **The adapter's `Serve`** runs on a goroutine that `Run` joins after `Server.Close`. Close waits at most 5 s for goroutines in the tool's code; the count of those it stopped waiting for is reported as the `abandoned` event.
- **The scenario** of `adapter --project` is played on a goroutine that `Run` ends and joins before the events are drained.
- **`io`** receives inputs on the scanner's delivery goroutine. The sampler copies each input (the data is the scanner's, valid only during the call) into a bounded queue. A goroutine that is joined before the command returns waits for the end of the connection, which ends the writing too.
- **`io` and `tag watch` write each record on a goroutine** that the command waits for (`internal/eip/stream.go`). Only when the command is to end does it stop waiting, after 1 s, for an output that nobody reads; that goroutine is then left with the output. `io` closes its connection before it says so.

The first SIGINT or SIGTERM ends the context of the command; a second one ends the process. SIGHUP, of a terminal that closes, ends the context too, unless it is ignored from the start (`nohup`), and never the process: the system and the shell can both send it, and the connections are closed meanwhile. On Windows the runtime of Go makes a SIGTERM of a console that closes, and the system ends the process after about five seconds. SIGPIPE is ignored: a reader that went away is a write that fails, so that the connections are closed before the process ends (exit 10).

Every test package that starts goroutines checks that none outlives its tests (`internal/leakcheck`).

## What stays out

- **Protocol logic.** Encodings, state machines and device behaviour belong in go-ethernetip; a change there is a change of the library, released and then used here.
- **Hidden state.** No configuration file, no cache: every invocation is described by its flags and environment.
