# Process exit codes

`ethernetipctl` uses stable exit codes for scripting. A fatal error is rendered once: as one `error:` line on stderr (an error of several lines is joined with `; `), or as a single JSON `error` object on stdout when `--format json` is active. A usage error (exit code 2: an unknown command or flag, a missing argument, a value a flag cannot hold) follows `--format` as well: ethernetipctl reads `--format` from the command line, or `ETHERNETIPCTL_FORMAT`, even when the rest of the invocation cannot be parsed, and writes `{"error": {"kind": "usage", "code": "invalid_input", "message": ...}}` on stdout, with `outcome` `"not_sent"` for a command that changes a device.

| Code | Meaning |
|------|---------|
| 0 | Success (`ExitOK`) |
| 1 | Findings (`ExitFindings`): the report was written and it is not clean: `diagnose` with a failed or skipped check, `project compare` whose outcome is not compatible (incompatible, indeterminate or excluded), `project validate` of a valid file that leaves a declaration open, `adapter --check` of a project of which something is left out, `snapshot compare` when a tag is not equal |
| 2 | Usage (`KindUsage`): unknown command or flag, a missing or extra argument, a value a flag cannot hold, a command that changes a device without `--yes` |
| 3 | Invalid input (`KindInvalidInput`): a target, path, value, flag combination, environment variable, adapter model, scenario, EDS file, L5X file or snapshot that does not make sense. Nothing was sent, with two exceptions, which come after reads: `snapshot_limit_exceeded` can depend on the types that the controller has, and comes before a file is written; `read --type` with a type that does not fit the data that the device answered is `invalid_value`. Also `eds validate` of a file with errors (after the report) |
| 4 | Transport (`KindTransport`): the TCP connection cannot be made (refused, unreachable), is lost, or the adapter or the I/O endpoint cannot listen |
| 5 | Timeout (`KindTimeout`): the target did not answer RegisterSession or a request in `--timeout`, or an I/O connection's input stopped arriving |
| 6 | Refused or protocol error (`KindRefused`, `KindProtocol`): the target answered with a CIP general status other than success (the JSON error carries `cip_status` and `extended_status`), refused a Forward_Open, or violated the protocol, such as a structure whose value and template do not go together (`tag decode`) |
| 7 | Partial (`ExitPartial`): a valid result was written and some items failed: `tag read-many` and `tag write-many` when a tag has another outcome than read or written, `tag watch` when a tag had no value in some round, `snapshot take` when a tag was not read in full |
| 8 | Unsupported (`KindUnsupported`): the target does not support the command or service: code `unsupported` |
| 10 | Output / internal (`KindOutput`, `KindInternal`): the result, a help text or `version` could not be written, or something unexpected happened |
| 130 | Interrupted (`KindInterrupted`): Ctrl-C, SIGTERM or the end of the terminal (SIGHUP) before a one-shot command had its result, or while it was written. This goes for commands without a network too (`snapshot compare`, `project inspect`, `generate go`, `eds`, `adapter --check`): nothing is written then, to stdout or to a file. What was done and stays is told of all the same, with the exit code that it has: a file that was written, a change, a connection |

**A `--format` that is none** (`--format xml`) exits `3` with a text error on stderr and nothing on stdout: there is no format for an error object. The code `invalid_format` is the name of that error inside the tool only.

**Kind vs code:** `kind` drives the exit code; `code` in the JSON error object is stable for machines. Do not parse the human `message`.

| `kind` | `code` values |
|--------|---------------|
| `usage` | `invalid_input`, or `confirmation_required` (a change without `--yes`) |
| `invalid_input` | `invalid_input`, `invalid_format` (never in a JSON object: see above), `invalid_address`, `invalid_path`, `invalid_value`, `invalid_flag_combination`, `invalid_config`, `invalid_eds`, `invalid_l5x` (no L5X file, or one that contradicts itself), `unsupported_l5x` (a schema revision that is not read), `l5x_limit_exceeded`, `tag_not_declared` (a `--tag` that the project does not have), `tag_not_described` (a `--tag` that the project excludes, or a part of what the file does not describe), `invalid_snapshot` (no snapshot, or not in the one form of its version), `unsupported_snapshot` (another version of the format), `snapshot_limit_exceeded`, `input_file_open_failed`, `output_file_create_failed` (an `--output` file exists without `--force`) |
| `transport` | `transport_connect_failed`, `connection_lost`, `listen_failed` |
| `timeout` | `request_timeout` |
| `refused` | by CIP general status: `connection_failure` (0x01, a Forward_Open or Forward_Close refused by the Connection Manager; `extended_status` holds its extended status such as 0x0107 connection not found or 0x0106 ownership conflict), `resource_unavailable` (0x02), `path_segment_error` (0x04), `path_destination_unknown` (0x05, also an unknown Logix tag), `service_not_supported` (0x08), `invalid_attribute_value` (0x09), `state_conflict` (0x0C, 0x10), `attribute_not_settable` (0x0E), `privilege_violation` (0x0F), `not_enough_data` (0x13), `attribute_not_supported` (0x14), `too_much_data` (0x15), `cip_error` (any other status) |
| `protocol` | `protocol_violation`, `request_busy`, `controller_changed` (the tags of a Logix controller changed while they were read: there is no result, run the command again), `session_refused` (encapsulation status: invalid session handle, unsupported protocol version) |
| `output` | `output_write_failed` (always text on stderr, never in a JSON object: nothing is written to a stdout that did not take all of the result), `json_encode_failed` (a value without JSON: a defect of ethernetipctl), `output_file_write_failed`, `output_file_create_failed` |
| `unsupported` | `unsupported` (an encapsulation command or service the target does not support) |
| `internal` | `internal_unexpected` |
| `interrupted` | `context_canceled` |

**Commands that change a device:** `write`, `reset`, `assembly write`, `tag write`, `tag write-many`, `forward-close`, `io` with output data (`--output-size` above 0), and `forward-open` and `io` with `--config-data` need `--yes`. Without it they validate the invocation, open no connection, send nothing and exit `2` with code `confirmation_required`. Requests are never repeated.

The exit code of a change that failed does not tell whether the target carried it out; the error does, in its text and as `outcome` in the JSON error object:

| `outcome` | Meaning | Exit codes |
|-----------|---------|------------|
| `not_sent` | The change was not sent: a mistake in the invocation or in an environment variable, no `--yes`, no connection, or an interrupt before it | `2`, `3`, `4`, `5`, `6`, `8`, `10`, `130` |
| `refused` | The target answered that it did not do it | `6` |
| `unknown` | It was sent, and there is no answer that settles it: a timeout, a lost connection, an interrupt, an answer that cannot be read, or an error status with which the target may have done it all the same. Read back before you repeat it | `4`, `5`, `6`, `8`, `10`, `130` |
| `written` | The target confirmed it, and something after it failed, such as writing the result | `4`, `5`, `6`, `8`, `10`, `130` |

`tag write-many` has the same words for each tag in its result (exit `7`).

**Findings exit:** `1` always comes after a report. `diagnose`: a check failed or was skipped. A device that refuses to talk at all still gets a report (the failed `tcp-connect` or `register-session` check and the skipped rest), so `diagnose` never exits `4` or `5`. Ctrl-C ends it without a report (`130`).

`project compare` exits `0` only when the comparison is **compatible**. Incompatible, indeterminate (something that counts cannot be verified) and excluded (nothing was compared) all exit `1`; `outcome` in the report tells them apart. `project validate` tells three things apart: a file that is **not valid** is an error (exit `3`, no report), a valid one that leaves a declaration **unresolved** exits `1`, and what is **excluded** on purpose is listed and changes nothing. In both, `--accept <code>` or `--accept <code>=<name>` leaves what the caller answers for out of the exit code, for every declaration or for all of that name, whatever their kind; the report keeps it, and a certain difference is never left out.

`adapter --check` exits `0` when the simulated controller has everything that the project reader took, and `1` when a tag or a type is left out; safety parts, which are never served, are listed with the code `safety`, counted by themselves, and do not change the exit code. A project, a scenario or a client that is not valid is an error (exit `3`), with `--check` and without it, before anything listens.

`snapshot compare` exits `0` only when every tag is **equal**, and `1` otherwise; `outcome` tells `different` and `indeterminate` apart, and each tag has its own. With `--schema-only` it exits `0` when `schema` is `compatible`, whatever the values are; the report stays the same. The identity of the device and the fingerprint of the project change no exit code.

**Partial result:** `tag read-many` and `tag write-many` write one outcome for each tag and exit `7` when one of them failed, also when all of them did. In JSON, `failed` counts them, and each has its `outcome` and `error`. When the exchange ended before the last tag (a timeout, a lost connection, an interrupt, or an answer of the controller that leaves a write open), `exchange_error` says why, and nothing more is sent. They exit with that error's own code (`4`, `5`, `6`, `130`), without a result, only when it left nothing to report: no tag was answered (`read-many`), or nothing was sent (`write-many`). A write whose outcome is `unknown` may or may not have been carried out; it is not sent again.

`snapshot take` writes its file and exits `7` when a tag, or a member of one, could not be read; `failed` counts the tags, and `unreadable` has each reason. When the tags of the controller, its identity or the connection change during the reading it exits `6` (`controller_changed`) and leaves the output as it was.

**`eds validate`:** writes the report in every case; exits `0` when the file has no error (warnings are allowed) and `3` when it has one. A file that cannot be read or parsed at all is a fatal `3` (`input_file_open_failed`, `invalid_eds`) without report.

**Streaming commands:** `io`, `tag watch` and `adapter` write one record at a time. Stopping them with Ctrl-C (SIGINT), SIGTERM or the end of the terminal (SIGHUP; not under `nohup`), `--duration` or `--count` ends the stream normally: exit `0`. For `io`, `--duration` ends the connection. For `tag watch`, `--duration` keeps further rounds from beginning; one that began is finished, or fails in `--timeout`, so that a controller which stopped to answer is exit `5` and not the end of the time. When the output of `io` or `tag watch` does not take a record within a second after a signal, the end of `--duration` or, for `io`, the end of the connection, the command exits `10` with a line on stderr and no error object; `io` has closed its connection by then: it does so as soon as the stream ends, before the last records and messages are written, and `tag watch` closes its own before its summary. A second Ctrl-C or SIGTERM ends any command at once, as the system does. `tag watch` exits `7` when a tag had no value in some round, and with the code of the error (`4`, `5`, `6`) when an exchange as a whole fails: the last record has it as `exchange_error`, and the connection is not opened again. `io` exits `5` when the target stops producing (the connection times out) and `4` when the I/O endpoint cannot listen. `adapter` exits `4` when it cannot listen on its port.

**Nobody reads stderr:** what a command says there waits for its reader and holds nothing else up; a connection is closed at its time all the same. A streaming command does not wait for that reader at its end for longer than a second, and no command does after a signal.

**A connection that may be left at the device** is told of. `forward-open` closes what it opened also after a signal, and waits `--timeout` at most for the answer: then it exits `130` (`the connection was opened, and closed again`), or with the error of the close. When its Forward_Open had no answer that settles it, the error says that the connection may be open at the device, and which `forward-close` closes it. `io` closes the connection then, and the error says what came of that: the device should not hold the connection when the close was answered, or the connection may be open, as with `forward-open`. Both have the `forward-close` that closes it, as a close can arrive before its open over a new session or a route. Its closing takes at most `--timeout`, and a second more after such a Forward_Open. When the close at its end failed or had no answer, after a timeout of the connection too, that is a line on stderr and, with `--format json`, a last record on stdout, and the exit code is what it is without it. A device can keep such a connection until it is closed: see [A device that keeps a connection](../README.md#a-device-that-keeps-a-connection-0x0106-after-a-timeout).

**A reader that goes away** (`ethernetipctl io … | head -1`) is an output that fails: exit `10` (`output_write_failed`), after the connections were closed. The process does not end by SIGPIPE.

**A result that is not complete** is never taken for one that is, in any format: a large result is written in parts, and when the output fails (`10`) or an interrupt comes (`130`, `context_canceled`, `interrupted: the output is not complete`) after the first of them, the command ends with that code and a text error on stderr, also with `--format json`, and writes nothing more on stdout. A part is 64 KiB: a smaller result is always written whole, and has its own exit code.

**An optional part that a device refuses** is no error of a command that has a result without it: it stands in the result (`identity_error` of `identify`, `instance_error` of `object`, the `error` of a counter of `connections` or of a class attribute), and the exit code is `0`. A missing answer, a lost connection or an interrupt ends these commands with its own code (`5`, `4`, `130`). In `diagnose`, a refusal is a finding (`1`).

**`--debug`:** adds go-ethernetip's protocol log and, after a fatal error, the chain of causes (`cause: …` lines) on stderr. It does not change stdout or the exit code.

**Organisation table:** these codes follow the OT Fabric CLI exit-code table. ethernetipctl does not return `9` (permission), and has no protocol-specific codes (11–12, 14–63) and no `13` (safety): a change without `--yes` is a usage error, `2`, as the organisation table has it. Unused codes keep their organisation meaning and are not reused for anything else.

**Format variable:** `ETHERNETIPCTL_FORMAT` is the name to use; `ETHERNETIPCTL_OUTPUT_FORMAT` stays accepted. When both are set, `ETHERNETIPCTL_FORMAT` wins.
