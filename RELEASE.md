# ethernetipctl Releases

## v0.20.0

**Status:** draft
**Date:** 2027-01-01
**Previous release:** v0.19.0

## Summary

The result of a hardening round, with go-ethernetip v0.28.0. A change to a device
that fails says whether it was carried out, large results are written in parts and
an incomplete one is an error, and the limits of the simulated adapter can be set.
Exit codes keep their meaning. Scripts that read `diagnose --format json` have to follow:
the table is below, and docs/json-output.md has it with an example for both versions.
Nothing here was used with a physical controller.

## Changes

### Breaking

- **`forward-close` needs `--yes`**, as the other commands that change a device: without it exit `2`, code `confirmation_required`, and nothing is sent. Before: it ran without. The command line that `forward-open --keep` prints, and the one in the error of a connection left open, have `--yes`.
- **REAL and LREAL values have one notation** (`--value`, `tag write-many`, adapter models and scenarios): an optional sign, decimal digits, then a fraction and an exponent where there are any. `0x1p4`, `1_000`, `inf`, `+Inf`, `NaN`, and a number without a digit before or after its point (`.5`, `5.`: write `0.5`, `5`) were taken before and are now `invalid_value` (exit `3`; `invalid_config` in a file). A REAL is rounded once from the decimal text; before, it was rounded to LREAL first, and a few values became the neighbouring REAL.
- **`diagnose --format json`: one name has one type, that of the other commands.** In `checks[].detail`:

  | Field | Before | Now |
  |---|---|---|
  | `session` | `"0x543DF9CE"` | `1413347790` |
  | `serial_number` | `"0x00000001"` | `1` |
  | `status` of `list-identity` | `"0x0000"`, or with flags `"0x0100 MINOR_RECOVERABLE_FAULT"` | `device_status`: `0`, and the flags in `status_flags` |
  | `status` of `tcpip-interface` | `1` | `interface_status`: `1` |
  | `state` | `"operational"` | `3`, with the name in the new `state_name` |
  | `services` | `"Communications"` | an array of objects, as `services` has them |

  New: `status_flags`. `checks[].status` stays the word `ok`, `error` or `skipped`, and no field of `detail` has that name any more. The text output has the new names, keeps hexadecimal for the session, the serial number and both status words (`device_status=0x0000`, `interface_status=0x00000001`, before `status=1`) and decimal for the rest, and has `state=3 state_name=operational`.
  A script that reads both versions (the table with every field is in docs/json-output.md, "Upgrading a script that reads `diagnose`"):

  ```sh
  ethernetipctl diagnose 192.168.1.10 --format json | jq '
    def num: if type == "string"
      then split(" ")[0] | ascii_downcase | ltrimstr("0x") | explode | reduce .[] as $c (0; . * 16 + $c - (if $c > 57 then 87 else 48 end))
      else . end;
    .checks[] | select(.name == "list-identity") | .detail | .device_status // .status | num'
  ```

  `.detail.session | num`, `.detail.serial_number | num`, `.detail | .state_name // .state`, `.detail | .interface_status // .status` for the others.
- **A counter or an attribute of a device that is no number of its size**: the failed check of `diagnose` has the kind `protocol`, code `protocol_violation` (before: `refused`). `object` gives a class attribute of another size an `error` (`protocol_violation`) beside its `data` (before: `data` alone).
- **Messages of a failed change** end in ` (the change was not sent)`, ` (the change may have been carried out)` or ` (the change was carried out)`. Where the outcome is `unknown` although the target answered, the message begins with `the target answered with an error: ` and no longer with `the target refused the request: `, also in `tags[].error` and `exchange_error` of `tag write-many`. Scripts that compare the whole `message` have to follow; `code` is the stable part.
- **`tag write-many` interrupted before its first packet** is an error: exit `130`, `interrupted`, `outcome` `not_sent`. Before: a result with every tag `unknown`, although nothing was sent.
- **After a write to stdout that failed or was taken in part, nothing more is written to stdout.** Before: with `--format json` an error object followed there when stdout took it, behind a part of the result. The error (`output_write_failed`, exit `10`) is text on stderr, with what became of a change.
- **`discover --max-devices` is at most 65536**; more is `invalid_value`, exit `3`. Before: no limit. A device needs at most 365 octets of memory and the output is written device by device: 65536 devices took the command at most 77 MB, in any format.
- **`discover` ends with a `--timeout` of the command line that is shorter than `--wait`.** Before: `--timeout` did nothing. `--timeout 0` is 5 s, as for every command. `ETHERNETIPCTL_TIMEOUT` is for requests and does not shorten it. `wait_ms` is the time that counted.
- **A result that is interrupted while it is written is an error**: exit `130`, `context_canceled`, text on stderr (`interrupted: the output is not complete`), nothing more on stdout, in every format. Before: a large result was written to its end after an interrupt. A result of at most 64 KiB is still written whole once it has begun.
- **An interrupt ends commands without a network too**, before their result and before a file is written: `snapshot compare` and `inspect`, `project inspect`, `validate` and `compare`, `generate go`, `eds`, and the reading of every file. Exit `130`, `interrupted`, nothing on stdout, as soon as the step that runs is done: the longest that was measured is 1.4 s for a snapshot of 33 MB, and 2.5 s for the source that `generate go` makes of 60000 tags (28 MB); a slower or busier computer takes longer. Before: they did all of their work and wrote it, with exit `0` or `1`. What was done and stays (a file, a change, a connection) is told of as before.
- **`generate go` and `eds codegen`: other identifiers for names that are in conflict.** When several names of a file would be one identifier in Go, each has an ending of its own now and none goes without. Before, the first kept the identifier and the others were numbered, so that a new tag could give an old identifier another meaning. The ending is made of the full name in a project, and is the number of the parameter, assembly or connection in an EDS file, or the value of an enumeration:

  | File | Before | Now |
  |---|---|---|
  | Project: the tag `Main_Speed`, and the tag `Speed` of the program `Main` | `TagMain_Speed`, `TagMain_Speed_2` | `TagMain_Speed_9e107fd8`, `TagMain_Speed_75ab6e58` |
  | EDS: the parameters 2 and 5, both `Speed setpoint` | `ParamSpeedSetpoint`, `ParamSpeedSetpoint5` | `ParamSpeedSetpoint_2`, `ParamSpeedSetpoint_5` |
  | EDS: the values 1 and 2 of `Mode`, both `Reserved` | `ModeValueReserved`, `ModeValueReserved2` | `ModeValueReserved_V1`, `ModeValueReserved_V2` |

  Generate again, and the compiler names every use that has to follow. No identifier that v0.19.0 gave has another meaning now. Names that are not in conflict give the same code.
- **Projects that are refused or judged in another way** (`project`, `generate go`, `adapter --project`, `snapshot take --project`): a tag whose name begins with `Program:`, an Add-On Instruction with the name `BOOL`, `SINT`, `INT`, `DINT`, `REAL` or `STRING`, a name space above 512 octets and an alias to a name above the limit are `invalid_l5x` or `l5x_limit_exceeded`, exit `3`; before, they were read. What has the type of an Add-On Instruction with the name of another predefined type (`TIME`) is not described. `project compare` compares members field by field and can find a difference that it overlooked; a project that needs encoded data types is `indeterminate`, and a data type that is missing beside encoded Add-On Instructions alone is `incompatible`. A project that gives more than 64 MiB of source is `l5x_limit_exceeded`, exit `3`, for `generate go`.
- **`eds validate` has other findings**, one for all numbers of an entry that look octal and one for all missing members of an assembly, and errors for a path that does not decode and for an entry number or a connection size out of range. A size, a descriptor or a number of bits that is written as a string is an error; it was read as 0.
- **`adapter`: a configuration assembly does not change while an I/O connection uses it.** Set_Attribute_Single is refused with 0x0C, and a Forward_Open with other configuration data with 0x01 and extended status 0x0106. Before: both succeeded.
- **`adapter` has limits for I/O connections.** One whose timeout (RPI x 4 << multiplier) is above 120 s is refused with 0x01 and extended status 0x0133 (0x0112 when no multiplier would do), and one with which the production would be above 40000 datagrams a second in all, or 10000 for one client host, with 0x01 and 0x0302. Before: no limit. `--max-io-timeout` and `--max-io-production` set others. The `--keep` example of `forward-open` uses `--timeout-multiplier 4` (64 s); the earlier one (7, 512 s) is refused.
- **`snapshot compare`: a tag or a member of which the type and the dimensions both differ has a difference for each** (before: `dimensions` alone).
- **Adapter models and scenarios**: aliases count written out. The texts of a file are at most 16 MiB in all and a scenario has at most 1048576 elements; more is `invalid_config`, exit `3`.
- **Adapter models and scenarios: at most 262144 values in a file and 64 keys in one mapping**, looked at before it is decoded; more is `invalid_config`, exit `3`. The values are counted by the characters `,` `:` `?` `[` `{` `-` and `#`, in a text and a comment too: a tag with an initial value for each of 300000 elements is refused, and one that starts at zero is not. Before: 16 MiB alone, for which the decoder took up to 6.5 GB and 44 seconds, and 5 seconds for 40000 keys in 0.5 MB, without an end at Ctrl-C. Now a file took at most 190 MB and a second, one above the limit 100 MB, and the first Ctrl-C ends it (exit `130`). Real files are far smaller: the largest model of this repository, with every kind of entry, has 142 values, no mapping of the format has more than 10 fields, and a model with the 4096 tags that are the limit, each with its type, dimensions and ten initial values, has 62000.
- **`tag decode`: exit `6`, `protocol_violation`, when the value of a structure and its template do not go together** (another handle, a member beyond the size). Before: exit `3`, `invalid_input`, although both come from the controller. The command line is not at fault.
- **An error on stderr is one line**, with what it consists of joined by `; `: the suggestions of an unknown command (`...; Did you mean this? inspect`), the errors of a YAML file, and a name from a device or a file with a line break in it. Before: several lines. Of a model with many errors the first 10 are shown, with at most 256 octets of each, and the number of the rest. JSON has the message as it was.
- **`tag decode`: exit `6`, `protocol_violation`, when members of the template stand over the same octets so often that the fields have more than the value and 65536 octets together**; no field is printed then. `tag types` shows such a template and `tag read` the value. BOOLs, which share the octets of their host, always fit.
- **`tag decode`: `name` of a field has at most 256 octets** of the member's name, then `... (N octets)`, in every format; in a table the names of the members around a field have at most 512 octets in all. `tag types` has every name whole. The same for `required` and `actual` of a reason in `project compare`. Names in Logix have at most 40 characters.
- **`tag list`: a structure type with a name longer than 256 octets is `struct 0x0123`**, in every format, as one whose template cannot be read; `tag types` has the name whole. Names in Logix have at most 40 characters. **`eds validate`: `section` of an issue has at most 256 octets** of the name, then `... (N octets)`; `eds inspect` has it whole. Before: both stood whole in every row, so that one long name could make a result of gigabytes.

### New

- **`error.outcome` of a command that changes a device**: `not_sent`, `refused`, `unknown` or `written`, in the JSON error object of `write`, `reset`, `assembly write`, `tag write`, `tag write-many`, `forward-close`, and of `forward-open` and `io` with configuration or output data. `unknown` means that the change may have been carried out: it is never sent again. Exit codes are as before. Table in docs/exitcodes.md, section "Outcome of a change" in docs/json-output.md. Also (`not_sent`) when such a command line cannot be parsed (exit `2`) or an environment variable is malformed (exit `3`). Absent for a command without a change.
- `adapter --max-io-timeout` and `--max-io-production`: the largest timeout of an I/O connection (default 2 minutes) and the datagrams a second that all of them produce (default 40000; one client host has a quarter). `0` is the default. They do not go with `--project`. Ranges: 0 to `512h`, and 0 to 1000000; anything else is `invalid_value`, exit `3`, and what is no duration or number exit `2`.
- `snapshot compare`: `omitted` of each tag in JSON, always there: how many values of it differ or were not read and are not listed, because the report would be too large (names and values of 32 MiB). In text and table a line `and N more values, not listed` of the tag. Each of `types` has an `omitted` too (differences of its members), and in text a line `and N more differences, not listed`; the table has no rows for types. `omitted` of the result is the sum of them all. The last line of the text output is `Omitted  N in all: …` (before: `and N more, left out: …`).
- `tag write-many`: `error` of a tag that is `not_sent` while the others were (a name too long for a message); before, nothing said why.
- On stderr: `the port N is that of ETHERNETIPCTL_PORT`, for a command that changes a device, when the host names no port and the variable gives another than 44818; `listening beyond this computer: ...` when `ETHERNETIPCTL_LISTEN` gives `adapter` an address that is not loopback.
- The archives of a release, and its file of checksums, have a build provenance attestation: [how to verify it](LIMITATIONS.md#releases).
- `object`: `instance_data` is `""` when the device answered with no data (before: the field was absent).
- `io`: a first line on stderr, `opening an I/O connection to <target>: triad serial N vendor N originator N`, before the device is asked for the connection. The line of the open connection has the triad too, before `path`, and with `--format json` the first record has `connection`, as `forward-open` has it. With them `forward-close` frees a device that keeps a connection for the run that is gone, and refuses others with 0x0106: [the steps](README.md#a-device-that-keeps-a-connection-0x0106-after-a-timeout).
- `io --format json`: a last record with `connection`, `close_error` and `closes_it`, and no `seq`, only when the connection may still be open at the device. The exit code is the same as without it.

### Fixed

- **`io` closes its connection the moment its stream ends**, before the last records, the summary or any other message is written: outputs of the device are not driven on because nobody reads stdout or stderr. `tag watch` and every other command close theirs in the same way, also with `--debug`. Messages for a stderr that is not read wait, up to 1 MiB, and hold nothing up; what is left out after that is counted. The end of a stream waits a second at most for that reader.
- **The end of a terminal or ssh session (SIGHUP) ends every command in order**, as Ctrl-C and SIGTERM do: `io` closes its connection, `adapter` stops, exit `0`; a one-shot command exits `130`. Before: the process ended at once, and a device could keep the connection. Under `nohup` the signal stays ignored. On Windows a console that closes already did so, within the five seconds or so that Windows gives.
- **`tag watch` writes no record for a round that an interrupt ended.** Before: when it came while the controller was asked whether its tags had changed, a last record had `exchange_error` with `context_canceled`, with exit `0` and no error object after it.
- **`tag watch` reports a failure also when an interrupt comes after it**, while the session is closed: its exit code and its error object. Before: exit `0` or `7` without the object.
- **`forward-open` closes what it opened after an interrupt too**, and waits `--timeout` at most for the answer: exit `130`, `interrupted: the connection was opened, and closed again`, `outcome` `written` where the error has one. Before: the connection was left open until the device timed it out.
- **A help text or `version` that stdout does not take is an error**: exit `10`, `output_write_failed`, as for every other output. Before: exit `0` without a word.
- **A connection that may be left at the device is told of**: by `forward-open` and `io` when their Forward_Open had no answer that settles it, with the `forward-close` command line; by `forward-open --keep` when its result could not be written; by `io`, in a line on stderr and in a last JSON record, when its close failed or had no answer. `io` waits `--timeout` for that answer, before 5 s at most. Nothing is said of it when the device answers that it has no such connection (0x0107). `close_error` says in words whether the Forward_Close was not sent, had no answer, or was refused.
- A column of a table is at most 256 characters wide. A longer cell is written whole and only its own row is out of line; before, every row was padded to its length. Tables without such a cell are the same, octet for octet.
- `tag decode`: a STRING member whose length is beyond its text shows its `data`, and an array of STRING its values; before, both had nothing.
- Characters that do not print (controls, direction marks, invalid UTF-8) are escaped in error messages and in JSON too (`\u202e`), as they were in text results; in text and table also the names of files, and every string of a result. A JSON reader gets the same strings as before.
- When the JSON error object cannot be written to stdout, the error is on stderr as text.
- `error.outcome` of a command line that cannot be parsed follows the last value of a repeated `--output-size`, `--output-data` or `--config-data`, compared as a number: `--output-size 4 --output-size 0` changes nothing and has none.
- The outcome of a failed request to a tag or an object is judged by its class: the write of a bit that a device on the way answered with a connection failure (0x01 and an extended status) is `unknown`, as that of a word, and not `refused`.
- A STRING of a scenario counts as one element, whatever commas its text has.
- docs/exitcodes.md: the outcomes `unknown` and `written` can come with exit `8` too. docs/json-output.md: a command line that cannot be parsed gives a JSON object with `--format json`, as it did.
- **Large results need no memory of their own.** Every result of every command is written in parts of 64 KiB, in text, table and JSON, while it is made. The octets are the same as before, but for what this version adds (`omitted` of `snapshot compare`, above). `snapshot compare` of two files at the limits (32 MiB, 262144 values, names of 32 MiB in the report) took at most 300 MB, before up to 2449 MB (a file of values that could not be read, as a table); files of 262140 numbers 120 MB, before up to 365 MB. `snapshot inspect` of a file at the limits: 210 MB. What was measured, and where, is in LIMITATIONS.md.
- `tag list` of 780,000 tags: text 436 to 205 MB, JSON 747 to 198 MB, table 376 to 229 MB.
- The text of `forward-open` and `forward-close`, and the tables of `identify`, `session`, `forward-open` and `forward-close`, name the route, as the JSON does; the tables of `identify` and `forward-open` have a row `target`.
- The help of `io --count`: a sample is input data with a new sequence count.
- docs/exitcodes.md: an unknown `--format` is a text error, exit `3`, never a JSON object (the behaviour is as before).
- LIMITATIONS.md has the bounds that were missing, the memory of `project inspect` and `project compare`, and says that `discover` asks once: a datagram that is lost can hide a device.
- docs/json-output.md: the `jq` expressions that read `diagnose` of v0.19.0 and of this version give the same of both, also for a device with a status flag and with several services. They are run by a test.

### With go-ethernetip v0.28.0

- **The outcome of a change is `unknown` for more general statuses**: 0x0A, 0x19, 0x1D, 0x1E, 0x1F, 0x27, 0x2B, 0xFF (but for the extended statuses 0x2104, 0x2105 and 0x2107, which refuse) and every code without a meaning of its own. They do not say that nothing was done. In `error.outcome`, and in `outcome` of `tag write-many`.
- **`tag write-many` sends nothing more once an answer leaves a write open**: the tags of the same message have what was answered to them, those after it are `not_sent`, and `exchange_error` is that of the open write. Before: the next messages were sent.
- **`discover` lists each IP address once.** Before: once for each address and port.
- `snapshot take` and `project compare --controller` end with their session: when it is lost between two requests the rest is not asked in another one.
- **`io` closes the connection when its Forward_Open had no usable answer**: the device may have opened it, and could keep it and refuse the next run with 0x0106. The error says `the Forward_Close after it was answered, so that the target should not hold the connection; if it refuses others with 0x0106, ...`, or, when the close had no success, that the connection may be open as before. Both have the `forward-close` command line: over a new session or a route the close can arrive before the open. `outcome` and the exit code are the same. The command ends later for it, by a second and `--timeout` at most; before, it ended at once. `forward-open` closes nothing then, as before.

---

## v0.19.0

**Date:** 2027-01-01
**Previous release:** v0.18.0

## Summary

The deliberate changes of the JSON output before it is frozen with v1.0.0, in one release ([ADR 0004](https://github.com/otfabric/go-ethernetip/blob/main/docs/adr/0004-api-and-cli-freeze.md) of go-ethernetip): one form for 64-bit integers, one name for one thing, one code for output that cannot be written. Text, tables and exit codes stay, except where noted. The format of snapshots does not change. Nothing was used with a physical controller.

## Changed behaviour

### Breaking: JSON

- **A LINT, ULINT or LWORD is a decimal string**, in `value` and `values` of `read`, `write`, `assembly read`, `assembly write`, `tag read`, `tag decode`, `tag read-many`, `tag watch`, `tag write` and `tag write-many`: `"5"`, where it was `5`. A small value too: the type decides. Many parsers rounded a number above 2^53. In `jq`, write `.values[0] | tonumber` where the value is known to be small. Integers of up to 32 bits stay numbers, and so do `seq`, `round` and `size`.
- **`eds inspect`**: `device.device_type_name` (was `type_name`), `params[].enum_count` (was `enum_values`), `assemblies[].member_count` (was `members`), and `connections[].classes`, an array of all transport classes that the file allows (was `class`, the lowest of them, or -1).
- **`project inspect`**: `types[].members[].dims`, an array, empty for a single value (was the number `dimension`, 0 for a single value). `tags[].dims` has that form already.
- **Output that cannot be written** has the code `output_write_failed` in every format. A table had `table_render_failed`, which is gone, and JSON had `json_encode_failed`, which is left for a value that has no JSON. The exit code stays 10.

### Generated code and text

- **`eds codegen`** writes two functions for a connection that allows the transport classes 0 and 1, `Connection...Class0` and `Connection...Class1`. It wrote one, for class 0, and did not say so.
- **`eds inspect`** shows `classes 0, 1` in text and tables where a connection allows several, and `no class` where it showed `class -1`.

## Changes

### Documentation

- [LIMITATIONS.md](LIMITATIONS.md#releases) says that the binary archives have checksums and no build provenance, and how to verify the provenance of the container image.

### Dependencies

- **go-ethernetip v0.26.0 → v0.27.0**, which changes its API before it is frozen. For the tool this means the transport classes of `eds inspect` and `eds codegen` above. Code that `eds codegen` of v0.18.0 wrote compiles with v0.27.0 too; write it again to get a function for each transport class.

---

## v0.18.0

**Date:** 2027-01-01
**Previous release:** v0.17.0

## Summary

Corrections from a review of every command: a number that readers disagree about is refused, a command that drives outputs ends when it is told to, and what cannot work is refused before a connection. Some invocations that were accepted are refused now, and some exit codes were wrong and changed: see Changed behaviour. The format of snapshots does not change.

## Changed behaviour

### Numbers

- **An ambiguous number is refused**, in every argument, flag, environment variable, adapter model text and EDS specification, before a connection: an integer with a leading zero (`0100`), and `0b11`, `0o17` and `1_000`. They were read by Go's syntax: `tag write --value 0100` wrote 64. Nothing is reinterpreted: what is still accepted has the value that it had. Write decimal without a leading zero, or `0x` hex. The exit code is 3, or 2 for a flag that is a number. A floating-point value may have leading zeros; it never was octal. A bare number in a YAML file is still YAML's to read ([docs/adapter-config.md](docs/adapter-config.md)).
- **Environment variables** take `0x` hex too. `ETHERNETIPCTL_PORT=044818`, which was decimal, is refused.

### Commands that change a device

- **A change needs a choice of route.** With `ETHERNETIPCTL_ROUTE` set and no `--route`, `write`, `reset`, `assembly write`, `tag write`, `tag write-many`, `forward-open`, `forward-close` and `io` are refused before a connection (exit 3, `invalid_flag_combination`). `forward-open` and `forward-close` took the variable before; the others went to the host itself, with a line on stderr. Give `--route 1/0`, or `--route=` for the host itself. A script that sets the variable and changes something has to say which.
- **`write` and `tag write` with a string type need `--value`.** Without it they wrote an empty string. `--value ""` does that now.

### Exit codes and errors

- **`io` ends when nobody reads its output**: after a signal, `--duration` or the end of the connection it waits 1 s, closes the connection and exits 10. It went on sending outputs before.
- **A reader that goes away** (`| head -1`) is exit 10 after the connections were closed. The process ended by SIGPIPE before (141 in a shell), and left its connections to time out.
- **`identify`** exits 5, 4 or 130 when its second request had no answer, the connection was lost, or it was interrupted. It exited 0.
- **`diagnose`** exits 130 without a report on Ctrl-C. A connection that cannot be made has the code of every other command (`transport_connect_failed`), and a refusal by the Connection Manager has its `cip_status`.
- **A malformed environment variable** follows `--format json`: the error is an object on stdout.
- **An `--io-address` that is no address** is exit 3 (`invalid_address`) before a connection, for `io` and `adapter`. It was exit 4 in `io`.
- **`version` and `completion`** exit 10 when they cannot write, and `version --format xml` exits 3. They exited 0.
- **Text that cannot be written** has the code `output_write_failed`, as a table has had `table_render_failed`. It was `json_encode_failed`. The exit code stays 10.

### Refused before a connection (exit 3)

- `tag read --decode` with `--count` above 1, which decoded only the first element, and a single bit in `tag read` and `tag read-many` (`invalid_path`).
- `session` with `--route`, `--large` or `--size` and without `--connected`, and `eds generate --from-device` with an identity flag: they had no effect. A route from the environment that `session` does not use is not in its result any more.
- `eds codegen` onto its own input, with `--force` too, and `eds codegen --package` with `_` or a keyword, which gave code that does not compile.
- An adapter model or a scenario with a second document, which was left out in silence.

## Changes

### Added

- **`route` and `connected`** in the JSON of `identify` and `connections`, and the way in their text.

### Fixed

- **Text of an EDS file** is escaped on a terminal, as other texts of files and devices are.
- **`forward-open`** whose Forward_Close is refused says that the connection is open, and gives the three numbers that `forward-close` needs, and that it needs the same `--route`.
- **`adapter --check`** checks `--io-address`, as it does `--listen`.

### Dependencies

- go-ethernetip v0.26.0: among others, a session that the device no longer knows (0x64) ends, a deadline is named also when the socket fails first, and `eds validate` warns of a number that was read as octal.

### Documentation

- 64-bit integers are JSON numbers: a parser that takes them as doubles rounds them ([docs/json-output.md](docs/json-output.md)).
- Which refusals leave the exit code at 0, and when exit 3 comes after a read ([docs/exitcodes.md](docs/exitcodes.md)).
- `ETHERNETIPCTL_PORT` applies to commands that write.
- `io` sends `--output-data` from the first packet on. SECURITY.md and LIMITATIONS.md said that it began with zeros.

---

## v0.17.0

**Date:** 2026-12-31
**Previous release:** v0.16.0

## Summary

Snapshots of Rockwell Logix tags, and a watch of chosen tags. Both only read. Built on go-ethernetip v0.25.0 (was v0.24.0). No flag, JSON field or exit code of v0.16.0 changes. Nothing here was compared with a physical controller.

## Changes

### Added

- **`snapshot take <host> <tag>... --output <file>`** saves the values of the tags you name, with their types, external access and times, in a file with a documented format. Every value keeps its bits. A tag that cannot be read has the reason in its place (exit 7); a change of the controller's tags during the reading leaves no file (exit 6). An existing file needs `--force`. `--project` notes the fingerprint of an L5X file and how each declaration compares.
- **`snapshot compare <before> (<after> | --controller <host>)`** tells changed, incompatible, missing, added, unreadable and indeterminate tags apart, and answers for types and values each by itself. The exit code is 0 only when every tag is equal; with `--schema-only` it is for the types alone. The identity of the device and the fingerprint of the project are shown and decide nothing.
- **`snapshot inspect <file>`** checks a snapshot and shows what is in it.
- **`tag watch <host> <tag>...`** reads up to 100 tags at an interval and writes one record per round, or with `--changes` only what changed, until `--count`, `--duration` or an interrupt. It polls and does not connect again. A controller that stops to answer is exit 5, with `--duration` too.
- **Guides**: [test a client without a controller, Go code from a project, compare a controller with a project](docs/guides/README.md). The interop suite runs their commands.
- **Error codes** `invalid_snapshot`, `unsupported_snapshot` and `snapshot_limit_exceeded` (exit 3).

### Changed

- **A second Ctrl-C or SIGTERM ends any command at once**, also one that waits for a pipe. The first one ends it in order, as before.

### Dependencies

- **go-ethernetip v0.24.0 → v0.25.0**, for the package `logixsnapshot`.

A snapshot is not of one instant, is no backup, and is never written back to a controller. See [LIMITATIONS.md](LIMITATIONS.md#snapshots-of-logix-tags).

---

## v0.16.0

**Date:** 2026-12-31
**Previous release:** v0.15.0

## Summary

A Rockwell Logix project as a simulated controller, for tests of clients without a controller. Built on go-ethernetip v0.24.0 (was v0.23.0). No flag, JSON field or exit code of v0.15.0 changes. It is a simulation: nothing here was compared with a physical controller.

## Changes

### Added

- **`adapter --project <file.L5X>`** serves the tags, data types, aliases, external access, constants and values of a project. No logic runs; what cannot be simulated is left out and listed.
- **`adapter --check`** reports what of the project is served and what is not, checks the scenario and the clients, and does not listen. It exits 0 for `ready` and 1 for `incomplete`. Safety parts are never served: they are listed and counted by themselves, and do not change the exit code.
- **`adapter --scenario <file>`** sets values at given times, and makes reads and writes of tags fail: refused, late, the answer or the connection lost. See [docs/adapter-config.md](docs/adapter-config.md#the-scenario).
- **`adapter --allow-client <address or network>`**: with `--project` only the clients that are named are let in, and the adapter does not start without a name. `--allow-any-client` lets everyone in.
- **Container image** `ghcr.io/otfabric/ethernetipctl`, linux/amd64 and linux/arm64, with build provenance. Tested as a simulated controller against ten independent clients ([TESTING.md](TESTING.md#independent-clients-and-the-simulated-controller)).
- **Events** `project`, `client-refused`, `scenario-ended` and `fault`, with `--project` only.

### Dependencies

- **go-ethernetip v0.23.0 → v0.24.0**, for the package `logixsim`. `adapter` without `--project` sends one thing that it did not: the tag list of the Logix emulation has the octets of an element (attribute 7 of the Symbol object, 0 before), as recorded controllers do. The `tag` commands do not show it.

---

## v0.15.0

**Date:** 2026-12-30
**Previous release:** v0.14.0

## Summary

Rockwell Logix projects: inspect, validate and compare L5X files, compare one with a controller, and generate Go code from it. Built on go-ethernetip v0.23.0 (was v0.22.0). No command, JSON field or exit code of v0.14.0 changes its meaning; `--force` treats links differently (see Changed).

## Changes

### Added

- **`project inspect <file.L5X>`** shows the data types, the tags of the controller and of programs, aliases with their storage, usage, external access, constants, what is excluded, and the fingerprint of the declarations.
- **`project validate <file.L5X>`** tells three things apart: a file that is not valid (exit 3, with the line in the JSON error), a declaration that the file leaves open (exit 1), and what is excluded on purpose, such as safety parts (listed, exit 0).
- **`project compare <required.L5X> (<actual.L5X> | --controller <host>)`** reports for each data type, program and tag whether the other side has it: `compatible`, `incompatible`, `indeterminate` or `excluded`, with a stable code for each reason, and what the two sides have in the JSON output. The exit code is 0 only for compatible. A controller is only read.
- **`--accept <code>` or `<code>=<name>`** of `project validate` and `project compare` says what the caller answers for, for every declaration or for all of a name (`type-not-described=TIMER`), a data type and a tag of that name alike. It changes the exit code and not the report, and never covers a certain difference.
- **`generate go --project <file.L5X>`** writes Go types and checked tag bindings, for all tags or those of `--tag`. A binding can write only what the project declares as Read/Write and not constant, and what the controller permits at run time. `--output` does not replace a file without `--force`. The project itself is refused, with `--force` as well and by whatever link.
- **Exit code `1`** (findings), until now only of `diagnose`, is also returned by `project compare` and `project validate`. See [docs/exitcodes.md](docs/exitcodes.md).
- **JSON errors** about an L5X file have `where` and `line`.
- **Error codes** `invalid_l5x`, `unsupported_l5x`, `l5x_limit_exceeded`, `tag_not_declared`, `tag_not_described` and `controller_changed`.

### Changed

- **`--output` of `eds generate` and `eds codegen`** is written to a temporary file that then takes the name in one step, as with `generate go`. An error or an interruption leaves the old file complete. With `--force` a symbolic link to a file is replaced, where it was followed before: the file it led to keeps its content, as does another hard link of the old file. A link to nothing is replaced too, and so is one to a directory, which was an error before. A device or a pipe is still written into, also through a symbolic link.

### Fixed

- **Documentation**: the README and LIMITATIONS.md did not say that `tag read-many` and `tag write-many` return exit code 7.

### Dependencies

- **go-ethernetip v0.22.0 → v0.23.0**, for the packages `l5x` and `logixproject`. Closing a connection no longer fails with a protocol error on a reply that a recorded Logix controller sends.

---

## v0.14.0

**Date:** 2026-12-30
**Previous release:** v0.13.0

## Summary

Reads and writes several Logix tags in one command, with one outcome for each. Built on go-ethernetip v0.22.0 (was v0.21.0). The existing commands, their JSON output and their exit codes do not change.

## Changes

### Added

- **`tag read-many <host> <tag>...`** reads one element of each tag, in as few messages as fit. Each tag is `read`, `refused` or `failed`; one that fails does not hold back the others.
- **`tag write-many <host> <tag>=<TYPE>:<value>... --yes`** writes several tags. Each is `written`, `refused`, `not_sent` or `unknown` (sent, and no answer came). It is no transaction, and no write is sent twice. All arguments are checked before the first write.
- **Exit code `7`** (partial, until now reserved): the result was written and at least one tag failed. Only the two new commands return it. See [docs/exitcodes.md](docs/exitcodes.md).

### Dependencies

- **go-ethernetip v0.21.0 → v0.22.0**. For the tool this means:
  - **`tag decode` and `tag read --decode`**: a BOOL member above bit 7 of its host, as in the control word of a predefined structure, is decoded from the right bit.
  - **`tag write`** of a value in several messages that fails after the first one says that the outcome is unknown: a part may have been written.
  - **`adapter --logix`** also answers class 0xAC, from which a client learns that the tags changed; `objects` lists it.

---

## v0.13.0

**Date:** 2026-12-24
**Previous release:** v0.12.0

## Summary

Built on go-ethernetip v0.21.0 (was v0.19.0). The adapter simulator gives one client host a share of its sessions and connections. No flag, JSON output or exit code changes. The adapter of earlier versions is affected by [GHSA-8w95-whhm-hxgq](https://github.com/otfabric/go-ethernetip/security/advisories/GHSA-8w95-whhm-hxgq), which this version fixes.

## Changes

### Breaking

- **`adapter`: one client host, an IPv4 address or an IPv6 /64, holds at most 8 of the 64 sessions, 18 of the 144 TCP connections and 16 of the 128 CIP connections.** Beyond that, RegisterSession is refused with insufficient memory (0x0002), a TCP connection is closed at accept, and Forward_Open is refused with 0x01/0x0113 (out of connections). Before, only the totals applied. A test that opens more from one host, or through one NAT gateway, needs several adapters. See [LIMITATIONS.md](LIMITATIONS.md#adapter-simulator).

### Dependencies

- **go-ethernetip v0.19.0 → v0.21.0**. For the tool this means:
  - **adapter**: the shares above (v0.21.0), and a Class 3 Forward_Open too small for a message is refused with the largest size accepted in the additional status, no longer the smallest (v0.20.0).
  - **Class 3 connections**: a request larger than the connection's size is refused before it is sent, and Logix requests over a Class 3 connection smaller than 520 octets are kept within its size (v0.20.0).
  - Forward_Open size negotiation (`NegotiateSize`, v0.20.0) is opt-in and not used by the tool. v0.20.1 to v0.20.4 change no behaviour.

---

## v0.12.0

**Date:** 2026-12-11
**Previous release:** v0.11.3

## Summary

The adapter simulator listens on 127.0.0.1 by default, and reports the server goroutines it abandons at close. The rest is the work of a repository audit against otfabric/engineering policy 1.11: claim levels in the README, contract and ownership tests, goroutine-leak checks, CI on `main` and a nightly tier, and TESTING.md, LIMITATIONS.md and ARCHITECTURE.md. No other command, flag, JSON field or exit code changes.

## Changes

### Breaking

- **`adapter` listens on `127.0.0.1` by default** (was `0.0.0.0`, every interface). The adapter accepts every client, write, I/O connection and Reset, so serving a network is now a choice: `--listen 0.0.0.0`, or an interface address (`ETHERNETIPCTL_LISTEN`). The I/O endpoint and ListIdentity over UDP follow the listen host, as before. A setup in which a scanner or a PLC on another host talks to the adapter needs `--listen` from this version on.

### Adapter

- **`abandoned` event.** When the adapter stops, the server waits at most 5 s for its goroutines still in the tool's code (the `--debug` trace, the callbacks that become events). An `abandoned` event after `stopping` now gives the number it stopped waiting for; before, that count was not reported. See [docs/json-output.md](docs/json-output.md#streams).

### Documentation

- README: **What is verified**, the claim levels of the features: implemented and tested against go-ethernetip's own servers on loopback; interop evidence is go-ethernetip's; no real device is recorded for the tool; nothing is certified.
- New [TESTING.md](TESTING.md) (commands, tiers, failures on `main`), [LIMITATIONS.md](LIMITATIONS.md) (what is not supported, and the bounds) and [ARCHITECTURE.md](ARCHITECTURE.md) (a command from flags to exit code, the goroutines).

### Tests and CI

- **Fixed: `eip.Decode` looped without end on a type outside `--type`'s list.** The first nightly fuzz run found it (ITIME with 4 octets: the read of an 8-octet value failed, the reader did not advance, and values were appended until memory ran out). The command line could not reach it, since `--type` admits only the listed types; `Decode` now refuses the others and reads exactly the number of values the data holds.
- A test keeps [docs/exitcodes.md](docs/exitcodes.md) complete: every error code, and every kind with its exit code.
- Tests show that the data of the scanner's `OnInput` and the server's `OnWrite` is copied, not kept.
- `internal/leakcheck`: the tests of `cmd`, `internal/adapter` and `internal/eip` fail when a goroutine of go-ethernetip or of the tool outlives them.
- CI also runs on every push to `main`. A nightly workflow runs every fuzz target for 10 minutes, the tests with `GOARCH=386` (a 32-bit `int`, as on the linux/arm/v7 release), and the race tests repeated on 1, 2 and 4 CPUs. A failing nightly run, or CI or Docs failing on `main`, opens an issue.
- Policy pin 1.11 (otfabric-policy v1.11.2); shared workflows otfabric/.github v3.10.0.

---

## v0.11.3

**Date:** 2026-12-11
**Previous release:** v0.11.2

## Summary

Built on go-ethernetip v0.19.0 (was v0.18.2). No flag or JSON output changes; exit codes stay as they were, with one edge case (below).

## Changes

### Dependencies

- **go-ethernetip v0.18.2 → v0.19.0**. For the tool this means:
  - **Every command that connects**: the library now classifies a dial that runs out of time as a timeout (`ErrTimeout`) as well as a failed connect. The tool keeps such a failure where it was: a target that cannot be reached (the dial timed out or was refused) is `transport` / `transport_connect_failed`, exit 4; a target that accepts the connection and does not answer RegisterSession is `timeout` / `request_timeout`, exit 5. The message of an unreachable target now reads `connect failed: ethernetip: timeout: dial tcp …`.
  - **Interrupting a connect whose transport does not return**: the library abandons a dial that outlives its context by 100 ms, and its error now wraps the context's error. Interrupting the tool in that case exits 130 (`interrupted`) instead of 5.
  - Closing a client, session, scanner, server or I/O connection now waits for a close in progress on another goroutine. The tool closes each once, so nothing changes.
  - The other additions (`DiscoverOptions.Listener`, `scanner.WithMetrics`, `Reconnect.MaxAttempts`/`MaxElapsed`, `implicit.ListenConn`, `logix.New`, `client.EventMalformed`, `IODropConnMetrics`) are not used by the tool.

---

## v0.11.2

**Date:** 2026-12-11
**Previous release:** v0.11.1

## Summary

Built on go-ethernetip v0.18.2 (was v0.17.0). No flag, JSON output or exit code changes.

## Changes

### Dependencies

- **go-ethernetip v0.17.0 → v0.18.2**. For the tool this means:
  - **io** and **adapter**: an I/O endpoint can now serve a socket of the application's (`implicit.Conn`), and `implicit.NewEndpoint` takes one. The tool opens its endpoints on a UDP address as before and does not call `NewEndpoint`, so nothing changes.
  - **diagnose**: with its own dialer, the client stops the timer that bounds the reader of a lost session when it shuts down, so the timer no longer fires after the command closes the client. `diagnose` output does not change.
  - v0.18.2 changes only go-ethernetip's interop suite (ethernetip-interop v0.9.3), not the library.

---

## v0.11.1

**Date:** 2026-12-05
**Previous release:** v0.11.0

## Summary

Built on go-ethernetip v0.17.0 (was v0.16.0). No flag, JSON output or exit code changes.

## Changes

### Dependencies

- **go-ethernetip v0.16.0 → v0.17.0**. For the tool this means:
  - **io**: the scanner's input callback now also gets the number of inputs superseded since its previous call. `io` does not use that number, and its JSON output is unchanged. Closing the scanner sends the Forward_Close on a goroutine of the connection, within the scanner's close bound; the command prints its summary before it closes, so its output does not change.
  - **adapter**: the server reports the security events of connections that ended from a queue of its own. The adapter sets no security-event handler, so its events and their order are unchanged.
  - **diagnose**: with its own dialer, the client allows one abandoned connection attempt at a time. `diagnose` makes one attempt per run, so nothing changes.

---

## v0.11.0

**Date:** 2026-12-05
**Previous release:** v0.10.5

## Summary

Built on go-ethernetip v0.16.0 (was v0.15.3). A minor release: with `--debug`, the adapter's trace on stderr can now leave out entries (below), and a new `log-dropped` event reports how many. No flag or exit code changes.

## Changes

### Breaking

- **adapter** (`--debug`): go-ethernetip's trace on stderr is written by a goroutine of the server's, after the call that made the entry, with at most 256 entries waiting. Entries beyond those are left out, not delayed; before, every entry was written, on the goroutine that made it. Who notices: someone who reads or parses the adapter's stderr with `--debug` while more than 256 entries come at once, such as a burst of requests or malformed packets. The number left out is printed as a `log-dropped` event on stdout after `stopping`. Without `--debug` the adapter writes no trace, and nothing changes.

### Additions

- **adapter**: the `log-dropped` event (after `stopping`; `detail`: `"40 server log entr(ies) not written: the log did not keep up"`), in docs/json-output.md and docs/adapter-config.md.

### Dependencies

- **go-ethernetip v0.15.3 → v0.16.0**. For the tool this means:
  - **adapter**: stopping the adapter writes the trace entries made before it, within the server's close bound (5 s), and no longer waits past that bound for a metrics hook, the logger or a connection.
  - **Client commands**: the client runs the TCP dial on a goroutine of its own, bounded by the command's timeout. `diagnose` times it with its own dialer, which returns the standard TCP connection. What the commands send and print is unchanged.
  - **io**: closing the scanner and its connection is bounded by the scanner's close bound, also for a context without a deadline. The command reads the connection's state itself and prints its summary before it closes, so its output does not change.

### Tests

- **adapter**: `TestLogDroppedEvent`, `TestNoLogDroppedEventWithoutLogger`.

---

## v0.10.5

**Date:** 2026-12-05
**Previous release:** v0.10.4

## Summary

Built on go-ethernetip v0.15.3 (was v0.15.2). No flag, JSON output or exit code changes; ethernetipctl's code is unchanged. The order of the `adapter` command's events can differ (below).

## Changes

### Security

- **GHSA-rh65-vrjm-jv6w** (go-ethernetip, fixed in v0.15.3): the end of a TCP connection was reported on that connection's goroutine after it gave its place back, so a client that reconnects again and again behind a slow logger or metrics hook could grow the server's goroutines without bound. The `adapter` command serves TCP connections with go-ethernetip's server and sets its logger and metrics, so every ethernetipctl release built on an affected go-ethernetip (>= 0.4.0, <= 0.15.2), v0.5.0 to v0.10.4, is affected. v0.10.5 is built on v0.15.3.

### Dependencies

- **go-ethernetip v0.15.2 → v0.15.3**. For the tool this means:
  - **adapter**: the `disconnected` event of a TCP session, and the `connection-closed` events of the Class 3 connections it ends, come from the server's report goroutine after the session ended, one at a time: they can follow the `connected` of the same client's next session. The events themselves and their fields are unchanged; the adapter's tests check which events occur, not their order. While the adapter stops, they come as before.

---

## v0.10.4

**Date:** 2026-12-05
**Previous release:** v0.10.3

## Summary

Built on go-ethernetip v0.15.2 (was v0.12.0). No flag, JSON output or exit code changes; ethernetipctl's code is unchanged apart from a test helper.

## Changes

### Security

- **GHSA-5vp2-3jrv-mf7x** (go-ethernetip, fixed in v0.15.2): a datagram of an I/O connection that has ended could be written into an output assembly that another originator owns by then. The `adapter` command serves I/O connections with go-ethernetip's server, so every ethernetipctl release built on an affected go-ethernetip (>= 0.1.0, <= 0.15.1), v0.10.3 and earlier included, is affected. v0.10.4 is built on v0.15.2.

### Dependencies

- **go-ethernetip v0.12.0 → v0.15.2** (v0.13.0, v0.14.0, v0.15.0, v0.15.1 and v0.15.2). For the tool this means:
  - **Client commands**: the session's reader runs none of the tool's code, its logger included. Packets the reader drops (of another session, malformed SendUnitData) are logged once per reason with a `count`, not once per packet. Closing the client is bounded (5 s by default), so a command ends even when its logger blocks.
  - **io**: the scanner and its I/O endpoint run none of the tool's code on their cyclic goroutines; the inputs, the outputs and the connection states the command prints are handed over off those goroutines. The command's flags and output are unchanged.
  - **adapter**: the server's metrics hooks, which emit the adapter's events, no longer run on the server's timers and I/O goroutines; the event of a connection that ends by timeout comes from the server's report goroutine, shortly after the timeout. One UDP sender gets at most 4 of the server's 32 concurrent discovery decisions. v0.15.1 and v0.15.2 are patch releases of the client and the server.
- **Tests**: the `OnData` helper of `cmd/io_test.go` takes the number of datagrams it missed (go-ethernetip v0.15.0, `implicit.Config.OnData`).

---

## v0.10.3

**Date:** 2026-11-30
**Previous release:** v0.10.2

## Summary

Built on go-ethernetip v0.12.0 (was v0.10.0). No flag, JSON output or exit code changes; ethernetipctl's code is unchanged.

## Changes

### Dependencies

- **go-ethernetip v0.10.0 → v0.12.0** (v0.11.0 and v0.12.0). For the tool this means:
  - **Client commands**: v0.11.0 adds originator-side allow-lists for encapsulation commands and Forward_Open connections (`WithAllowedCommands`, `WithAllowedConnections`), a typed refusal (`RefusedError`) and security events (`WithSecurityEvents`); v0.12.0 adds a handshake-failure event and `Client.TLS()` for EtherNet/IP over TLS. ethernetipctl sets none of these options and does not dial over TLS, so the commands send and report what they did before.
  - **adapter**: v0.12.0 no longer opens a plain UDP socket on the TLS port 2221 when a server uses `WithTLS`. The adapter does not use TLS: it listens on TCP 44818 (or `--listen`/`--port`) with ListIdentity and ListServices over UDP on the same port, as before, and its `listening` event reports the same addresses.
- The Release workflow already uses the shared `go-binary-release.yml@v3.9.0`.

---

## v0.10.2

**Date:** 2026-11-30
**Previous release:** v0.10.1

## Summary

Built on go-ethernetip v0.10.0 (was v0.9.0). No flag, JSON output or exit code changes; ethernetipctl's code is unchanged.

## Changes

### Dependencies

- **go-ethernetip v0.9.0 → v0.10.0** (engineering policy 1.7). It adds a decision point (`server.WithAuthorizer`), typed security events and a client allow-list; ethernetipctl sets none of them, so `adapter` serves and the client commands send what they did before. For the tool this means:
  - **adapter**: application code that ends its goroutine no longer leaves a session registered, its TCP connection or Class 3 connections open, or the I/O endpoint without a receiver (go-ethernetip Fixes). The context of a request is canceled when the request's TCP connection ends: a tag write that the adapter's tag access check (`CheckWrite`) takes after the originator has gone is answered with 0x10 (device state conflict) and not applied; before, it was applied. A Class 1 datagram allocates once instead of twice.
  - **io**: the scanner reports the disconnected state after its Forward_Close, not before; `io` prints its summary before it closes the connection, so its output does not change.
  - **Client commands**: when the session is lost, the requests in progress fail before the state changes; a hook of the session's reader that ends its goroutine no longer leaves requests to time out.
- The Release workflow uses the shared `go-binary-release.yml@v3.9.0`, which refuses draft release notes.

---

## v0.10.1

**Date:** 2026-11-20
**Previous release:** v0.10.0

## Summary

A patch release on v0.10.0: two help texts, the rule of table output, and a test. No flag, JSON output or exit code changes.

## Changes

### Fixes

- **adapter**: the help of `--assembly` says `instance:kind[:size]`, as the parser takes it (without a size the assembly holds no data, as the heartbeat points); it said `instance:kind:size`.
- **--timeout**: its help says that 0 is 5 seconds, as the commands treat it.
- **--format table**: the rule under the headers is as wide as each header (`-------`). It was one `-` per column, which reads as an empty cell, the marker of a missing value (`tag list` showed a row `-  -  -  -`).

### Tests

- `TestForwardCloseTable`: `forward-close --format table` names the target, the triad and the path under its rule; `TestWrite` takes the new rule.

---

## v0.10.0

**Date:** 2026-11-20
**Previous release:** v0.9.2

## Summary

Four additions from a review of the CLI: three flags of `io` (`--multicast-interface`, `--route`, `--key` with `--key-compatible`, the last also on `forward-open`) and tag access in the adapter's model. Built on go-ethernetip v0.9.0, as v0.9.2. No flag is removed or changed and no exit code is added or redefined; the JSON output gains the adapter's `tag-refused` event.

## Changes

### Additions

- **io**: `--multicast-interface <name|IPv4>` joins the multicast group (`--multicast`) on that interface instead of the system's choice (the default route's), for a host with several networks. It is checked before anything is sent (exit 3): it needs `--multicast` and an interface of this host, by name or by an IPv4 address of it.
- **io**: `--route`, as `forward-open` has it: the Forward_Open goes through the target to a device behind it (`1/3`, slot 3 of its backplane). As for the other commands that change a device, it is taken only from the command line: with `ETHERNETIPCTL_ROUTE` set and no `--route`, one line on stderr says the variable is not used. Not tried against a chassis.
- **io**, **forward-open**: `--key vendor/device-type/product-code/major.minor` puts an electronic key first in the connection path (a field at 0 is not checked), and `--key-compatible` sets its compatibility bit. A target that is another device refuses the connection with the Connection Manager's status (exit 6, e.g. extended status 0x0114, vendor ID or product code mismatch).
- **adapter**: a model's tag takes `access`: `read-write` (the default), `read-only` or `none`, as a Logix tag's External Access, with go-ethernetip's `TagServer.CheckRead` and `CheckWrite`. A refused read or write is answered with `logix.access_status` (default 0x0F, privilege violation; which status a controller answers is not taken from a recording) and logged as a `tag-refused` event (`service`, `tag`, `status`), with no `tag-write`. An `access` that is none of the three is refused as `invalid_config` (exit 3).

### Tests

- `TestIOMulticastInterface`: inputs by multicast arrive on the loopback interface named by name and by address, where the endpoint's own choice gets none (skipped where loopback multicast does not work, as on most Linux runners); `TestIOMulticastInterfaceRefused`: the forms refused before anything is sent.
- `TestIOAndForwardOpenElectronicKey`: the key in the path, accepted (exact, zero fields, compatible) and refused (revision, vendor, device type), and the malformed forms.
- `TestIORoute`: `--route` reached and refused, a malformed route, and `ETHERNETIPCTL_ROUTE` not used.
- `TestAdapterTagAccess`: read-only and no-access tags by name, program-scoped and case-insensitive, the events, the model's status and a malformed access.

---

## v0.9.2

**Date:** 2026-11-20
**Previous release:** v0.9.1

## Summary

Built on go-ethernetip v0.9.0 (was v0.8.3), with three more fixes. No flag or JSON field changes; the text of the invalid tag name error is shorter.

## Changes

### Fixes

- **tag**: `tag read`, `write`, `list` and `decode` accept the tags Logix gives I/O modules, one controller-scoped name with colons (`Local:1:I.Data[0]`, `Remote:2:C`); they were refused as invalid tag names (exit status 3, `invalid_path`). The adapter's model takes them as tag names too. The parsing is go-ethernetip's (RELEASE.md, v0.9.0); not verified against a controller, as no recording or interop peer has module tags.
- **io**: the first datagrams carry `--output-data` and, with `--idle`, the idle state. The output data and the run state were set after the connection opened, and it produces as soon as it is open: its first datagram(s) could carry zeros in run, even with `--idle`, so a device could act on outputs before they were set. They are now part of the connection's configuration (`scanner.IOConfig.Output` and `Idle`).
- **adapter**: a model's ULINT and LWORD tags take values above the int64 range (up to 18446744073709551615), as `tag write` does; they were refused as invalid values.
- **tag**: an invalid tag name is named once in the message (`invalid tag name "1x": symbol "1x"`), without the library's `logix: invalid tag name: "1x":` repeated after it.

### Tests

- `TestAdapterFromModel`: a module tag (`Local:2:O`) in the model is listed, read, written and bit-written by its name.
- `TestScannerConfigStartsWithOutputAndIdle`, `TestIOStartsWithOutputAndRunState`: the output data and the idle state are in the connection's configuration; the target's first datagram carries them.
- `TestModelUnsignedValues`: unsigned model values up to their type's maximum; above it, or negative, refused.
- `TestCheckTagMessage`: the message of a refused tag name.

---

## v0.9.1

**Date:** 2026-11-16
**Previous release:** v0.9.0

## Summary

Built on go-ethernetip v0.8.3 (was v0.8.2). No flag or JSON output changes.

## Changes

- **io**: a connection lost between the Forward_Open reply and the start of the I/O exchange is reported as a connection error (`connection_lost`, exit status 4). Before, it came out as invalid input (`invalid_input`, exit status 3, "production without an interval or destination"), which pointed at the flags. The fix is in the scanner of go-ethernetip v0.8.3 (go-ethernetip RELEASE.md, v0.8.3).

---

## v0.9.0

**Date:** 2026-11-15
**Previous release:** v0.8.1

## Summary

Two changes for scripts that change devices, under Breaking: `--config-data` needs `--yes`, and `write`, `reset`, `assembly write` and `tag write` take a route only from `--route`. Besides them: bounds on the events and samples that wait for stdout and on the adapter model, device strings escaped in text and table output, and the connection path of `forward-open` and `forward-close` as `io` sends it. Built on go-ethernetip v0.8.1 (was v0.8.0). No exit code is added or redefined. `forward-open` gains `--yes`; the JSON output gains the adapter's `dropped` event, and with `--config 0` the `path` of `forward-open` and `forward-close` names `[instance 0]`.

## Changes

### Breaking

- **forward-open, io: `--config-data` needs `--yes`.** The target writes the configuration data to its configuration assembly when it accepts the connection, so it is a change like the others. `forward-open` has a new `--yes` flag, with no environment variable, as for the other commands; `io` asks for `--yes` when `--config-data` is given, as it does for output data. What a script sees now: without `--yes`, both exit 2 with kind `usage` and code `confirmation_required` (`forward-open with --config-data changes the target: add --yes to confirm (nothing was sent)`, `an I/O connection with --config-data changes the target: …`) before any connection is opened, where they used to open the connection and write the configuration. To keep the old handling, add `--yes` to the invocations that pass `--config-data`. Without `--config-data` nothing changes.
- **write, reset, assembly write, tag write: the route comes only from `--route`.** `ETHERNETIPCTL_ROUTE` no longer applies to these four; the reading commands keep taking it. What a script sees now: with the variable set and no `--route`, the change goes to the host on the command line, without a route, and stderr has one line, `ETHERNETIPCTL_ROUTE=<route> is not used: a change takes its route only from --route`; the output and the JSON name no route. To keep the old handling, pass the route on the command line: `--route "$ETHERNETIPCTL_ROUTE"`. Their help no longer names the variable for `--route`.

### Other changes

- **forward-open, forward-close**: the connection path always names the configuration instance, `[instance 0]` when `--config` is 0, as the `--config` description says and as `io` (go-ethernetip's scanner) sends it, so the three commands send the same path for the same flags. With `--config 0` the text and the JSON `connection.path` (forward-open) and `path` (forward-close) show `[instance 0]`, and `--config-data` has one word less of room, as with `io`.
- **adapter**: events reach stdout through a queue of 1024. While stdout does not keep up, the adapter goes on serving, the events beyond the queue are left out, and a new `dropped` event counts them (JSON `"event": "dropped"`, `detail` with the number). When it stops, the adapter waits at most a second for stdout.
- **adapter**: a model holds at most 4096 assemblies, 4096 tags and 4096 templates, and 64 MiB of assembly and tag data together; a larger one is refused as `invalid_config` (exit 3) before the adapter starts. The `bit` of a BOOL member is 0 to 7, and a larger one is refused as `invalid_config`; it was taken modulo 8.
- **io**: up to 1024 samples, with at most 4 MiB of data as hex, wait for stdout. When stdout is slower than the device, the oldest are dropped, the summary on stderr counts them (`; N sample(s) not written: the output did not keep up`) and `seq` shows the gap. After Ctrl-C only the samples already waiting are written.
- **text and table output**: names and strings a device sends (product and service names, tag, template and member names, the values of decoded structures, the details of `diagnose`) are written with the characters that do not print escaped as Go writes them (`\x1b`, `\r`, `\u2028`, `\xff`). JSON is unchanged.
- **reset**: text and table output name the route, as the other messaging commands do (`Reset type 0 (power cycle) of 192.168.1.10:44818 route 1/0 accepted in 1.2 ms`).
- **tag read, tag decode**: the room taken for the values of a reply follows the data it holds, not the count it declares.
- **eds codegen**: in the header comment of the generated code, the EDS file name is written with control characters, U+2028 and U+2029, the byte order mark and invalid UTF-8 replaced by `_`.
- **docs**: the help of `diagnose` names exit code 1 (findings) for a failed or skipped check, the code it returns (it said 7). README and SECURITY.md give exit code 2 (`confirmation_required`) for a change without `--yes`, as docs/exitcodes.md does (they said 3). README, SECURITY.md, docs/exitcodes.md and docs/commands.md cover the two breaking changes.
- **CI**: a job runs `make e2e`, the end-to-end tests of the built binary.
- **32-bit builds**: `--type` (reset), `--count` (tag read) and `--max-devices` (discover) read their value in 64 bits. A value beyond the range of a 32-bit int was cut to its low 32 bits (`reset --type 4294967296` was type 0, a power cycle); it is now refused by the flag's range check (exit 3), as on 64-bit builds.
- **deps**: go-ethernetip v0.8.1 (was v0.8.0), whose `eds.GenerateGo` keeps the header comment on one line for any source name, as `eds codegen` already passes it.

---

## v0.8.1

**Date:** 2026-11-14
**Previous release:** v0.8.0

## Summary

Built on go-ethernetip v0.8.0 (was v0.7.0), with v0.7.1 in between. No flag, exit code or JSON output changes.

## Changes

- **adapter**: a request handler or `Assembly.OnWrite` that does not return normally is logged at Error level with its stack, its request is answered with general status 0x10, and the adapter goes on serving (go-ethernetip RELEASE.md, v0.8.0). The inactivity timeout set to 0 at run time holds for open sessions (v0.7.1).
- **io**: the scanner refuses a Forward_Open reply whose O->T connection ID is 0, and `Close` returns from the scanner's callbacks (v0.7.1, v0.8.0). The floors on the O->T actual packet interval keep their values: a quarter of the RPI, and 100 µs.
- **eds**: the EDS parser bounds sections and fields (v0.7.1).

---

## v0.8.0

**Date:** 2026-11-14
**Previous release:** v0.7.0

## Summary

Built on go-ethernetip v0.7.0 (was v0.6.0), which tightens bounds and
lifecycles in the server, the scanner, the Logix client and emulation, and
the EDS package. No flag, exit code or JSON output changes.

## Changes

- **adapter**: a connection whose TLS handshake fails frees its place under
  the TCP connection limit; Multiple Service Packet and attribute-list
  replies stop with 0x11 as soon as they exceed what the packet or the
  connection can carry; a Forward_Close during a multicast Forward_Open
  leaves no producer running.
- **io**: the scanner refuses a Forward_Open reply with a T->O actual packet
  interval of 0 or an O->T interval below a quarter of the requested RPI,
  and sends O->T data to the target's address.
- **tag list**, **tag template**: stop with a protocol error after 65536
  partial replies (or 16 MiB for the tag list).
- **eds**: entries that name the same number (`Param1`, `Param01`) give one
  entry, and validation reports the duplicates; validation runs in linear
  time.
- **Dependencies**: go-ethernetip v0.7.0.

---

## v0.7.0

**Date:** 2026-11-08
**Previous release:** v0.6.0

## Summary

Built on go-ethernetip v0.6.0, which is now tested against recorded traffic
of real Rockwell devices (a 1756-L63 ControlLogix, a 1756-ENBT/A, a Micro850
and a MicroLogix 1400). Three corrections that recordings showed reach the
CLI; no flag, exit code or JSON output changes.

## Changes

- **tag template**, **tag list**, **tag read** of structures: a template's
  definition is read with attribute 4 × 4 − 20 octets, as RSLogix 5000 reads
  a 1756-L63's templates; with × 4 − 23, against such a controller the end
  of the last member's name was lost ("U" for "UN").
- **adapter** (Logix model): a BOOL tag written with any non-zero value reads
  back as 1, as on a recorded Micro850; it read back the written octet
  (0xFF).
- **adapter**: SendRRData replies carry the request's timeout, as the
  recorded ControlLogix module answers; they carried 0.
- **Dependencies**: go-ethernetip v0.6.0.
- **Docs**: the `version` example in docs/commands.md.

---

## v0.6.0

**Date:** 2026-11-07
**Previous release:** v0.5.2

## Summary

`version` prints one line, as every OT Fabric CLI does, or JSON with `--json`
(or `--format json`). Shell completion completes files by type and no longer
offers file names for addresses, numbers and paths.

## Changes

- **version**: one line, `ethernetipctl 0.6.0 (tag v0.6.0, commit <sha>,
  built <date>, go-ethernetip 0.5.2, go1.26.10, linux/amd64)`, instead of one
  line per field, with the OT Fabric libraries of the build.
  No leading `v`; the tag is left out when there is none; the full commit
  (from the build, or from Go's build information with `-dirty` for a
  modified tree); a development build (a pseudo-version too) is `dev`,
  built `unknown`. Scripts that
  read `ethernetipctl version: …` should use `version --json`.
- **version --json** (new), and `version` with `--format json` or
  `ETHERNETIPCTL_FORMAT=json`: `{"name","version","tag","commit","built","libraries","go","platform"}`.
- **completion**: bash, zsh, fish and PowerShell, as before. The EDS argument
  of `eds inspect`, `validate` and `codegen` completes `.eds` files,
  `eds generate --output` `.eds`, `eds codegen --output` `.go`, and
  `adapter --config` YAML or JSON files. Hosts, paths, numbers and durations
  complete nothing instead of file names.
- **Makefile**: injects the full commit SHA, and a version and tag only when
  HEAD is exactly on a tag (otherwise the binary reports `dev`).

---

## v0.5.2

**Date:** 2026-11-07
**Previous release:** v0.5.1

## Summary

go-ethernetip v0.5.2. `io` and `forward-open` without `--config` now name
configuration instance 0 in the Class 1 connection path, as every other
originator does. Exit codes, error codes and output are unchanged.

## Changes

- **go-ethernetip** v0.5.0 → v0.5.2: the scanner's Class 1 path is
  `20 04 24 <config> 2C <O->T> 2C <T->O>`, also with `--config 0` (before,
  instance 0 left the segment out), which cB-Sigma's enip and other targets
  that require the configuration path accept. The library's interop suite
  now covers thirteen independent stacks (ethernetip-interop v0.8.1).
- **io**, **forward-open**: `--config` is described as "0 = none; sent as
  instance 0 in the path".

---

## v0.5.1

**Date:** 2026-11-05
**Previous release:** v0.5.0

## Summary

go-ethernetip v0.5.0. `tag write` now builds its values with the library's
constructors instead of encoding them itself. Exit codes and error codes
are unchanged.

## Changes

- **go-ethernetip** v0.4.0 → v0.5.0 (REAL range check, `logix.Uints`,
  control characters refused by `eds.Build`).
- **tag write**: integer values are built with `logix.Ints` and
  `logix.Uints` (ULINT and LWORD keep their whole unsigned range), and REAL
  and LREAL values with `logix.Floats`, which checks the REAL range. A value
  out of range is still `invalid_value` (exit 3), and its message now names
  the type: `invalid value: 300 does not fit SINT` and `invalid value:
  3.5e+38 does not fit REAL`. Error messages lose the library's
  `logix: wrong type:` prefix.

---

## v0.5.0

**Date:** 2026-11-05
**Previous release:** v0.4.1

## Summary

Hardening after a SAST review (gosec and opengrep at low/low, 19 findings:
16 fixed in code, 3 operator-named file paths recorded as false positives in
sast-triage) and new hostile-device, chaos, signal and fuzz tests, which
found ten defects. Values that wrapped or were silently changed are now
refused before anything is sent. Go 1.26 is the minimum.

## Changes

- **Go 1.26** minimum (CI on 1.26 and 1.27); `go fix` applied;
  go-ethernetip v0.3.4 → v0.4.0; shared CI v3.3.1.
- **forward-open / io**: `--output-size` above 65529 or `--input-size`
  above 65533 wrapped the 16-bit connection size of Forward_Open (65530
  was sent as 0); they are `invalid_value` (exit 3). `io` refuses sizes
  above 65000, the scanner's limit, before connecting instead of after.
  `--config-data` too long for the connection path (255 words) is
  `invalid_value` before connecting; it was a `protocol_violation` (exit
  6) after.
- **io / adapter**: a negative `--duration` is `invalid_value`; it ran
  until interrupted.
- **tag write**: values are encoded as `write` encodes them. A REAL beyond
  float32 (e.g. 3.5e38) is refused; it was written as infinity. ULINT and
  LWORD take their whole unsigned range; values above 2^63-1 were
  refused. A bit beyond the type's width (`Count.32` of a DINT) is refused
  before connecting.
- **eds generate**: a control character (a newline above all) in
  `--product-name`, `--vendor-name`, `--description` or an assembly or
  connection name is `invalid_value`; it produced an EDS that did not
  parse, with exit 0. A device whose product name has one fails with
  `protocol_violation` (exit 6).
- **Output files** (`eds generate --output`, codegen) are created 0600, and
  a file replaced with `--force` is set to 0600 too (it kept its mode).
- **adapter**: a model file above 16 MiB is refused instead of read whole.
- **JSON Lines**: the fatal error of a stream (`io`, `adapter`) with
  `--format json` is one compact line after the records; it was an
  indented object that broke line-by-line readers.
- **Tests**: hostile flags (every numeric and duration flag at its bounds,
  all CIP types), a hostile device fake (about 20 behaviours), a
  delay/cut proxy, SIGINT/SIGTERM against the binary, hostile EDS and
  model files, and fuzz targets for value encoding, tag values, EDS specs,
  checks, host parsing and model loading.

---

## v0.4.1

**Date:** 2026-10-31
**Previous release:** v0.4.0

### Fixed

- Divide-by-zero in `eip.Decode` for a type with no size, found by fuzzing. Not reachable from the CLI today, because `ParseType` filters types.
- Built on go-ethernetip v0.3.4.

---

## v0.4.0

**Date:** 2026-10-30
**Previous release:** v0.3.0

### Dependencies

- `go-ethernetip` v0.3.0 → v0.3.2.

---

## v0.3.0

**Date:** 2026-10-30
**Previous release:** v0.2.2

### Summary

**Breaking for scripts:** the exit codes follow the OT Fabric organisation table (ADR-0006 of otfabric/engineering). Nothing else changes in the commands.

### Exit codes

| Case | Old | New | JSON error |
|---|---|---|---|
| `context_canceled` (interrupted before a result) | 10 | 130 | kind `interrupted`, was `internal` |
| `unsupported` | 6 | 8 | kind `unsupported`, was `refused` |
| `confirmation_required` (no `--yes`) | 3 | 2 | kind `usage`, was `invalid_input` |
| `diagnose` with a failed or skipped check | 7 | 1 | the report is unchanged |

Every other exit code is unchanged. See [docs/exitcodes.md](docs/exitcodes.md).

### Environment

`ETHERNETIPCTL_FORMAT` is now the canonical name of the format variable; `ETHERNETIPCTL_OUTPUT_FORMAT` stays accepted, and `ETHERNETIPCTL_FORMAT` wins when both are set.

---

## v0.2.2

**Date:** 2026-10-26  
**Previous release:** v0.2.1

### Summary

Built on go-ethernetip v0.3.0. The commands and their output are unchanged
(docs/examples.md regenerated: only timings and connection identifiers
differ).

### Dependencies

- Built on [go-ethernetip v0.3.0](https://github.com/otfabric/go-ethernetip/releases/tag/v0.3.0), tested against eleven independent EtherNet/IP stacks.

### Fixed (through go-ethernetip)

- `adapter --logix`: a structure template's definition is sized as Rockwell's 1756-PM020 specifies (attribute 4 × 4 − 23 octets); pylogix, node-ethernet-ip and libplctag read the last member name of a template truncated before, and pylogix looped on a template read past the end.
- `adapter`: replies on a Class 3 connection fit the connection's negotiated size (a large Logix read is a partial transfer), and a Multiple Service Packet may carry up to 1000 requests.

### Upgrade notes

- None.

---

## v0.2.1

**Date:** 2026-10-26  
**Previous release:** v0.2.0

### Summary

Built on go-ethernetip v0.2.1, which fixes the simulated adapter's discovery.

### Dependencies

- Built on [go-ethernetip v0.2.1](https://github.com/otfabric/go-ethernetip/releases/tag/v0.2.1).

### Fixed

- `adapter`: ListIdentity over UDP (what `discover` sends) could be off at random. The adapter's I/O socket could take the number of its explicit port before the UDP socket for ListIdentity was opened (seen on Windows); the adapter then answered ListIdentity over TCP only and `discover` found nothing. The UDP socket is now opened first.

### Upgrade notes

- None.

---

## v0.2.0

**Date:** 2026-10-26  
**Previous release:** v0.1.0

### Summary

Documentation with real output, structure names in the Logix commands, and
go-ethernetip v0.2.0.

### Dependencies

- Built on [go-ethernetip v0.2.0](https://github.com/otfabric/go-ethernetip/releases/tag/v0.2.0): listen-only connections next to their owner on one I/O endpoint, multicast left and joined on the right interface, TLS verified against the dialed host, and the Logix emulation of `adapter --logix` addressing BOOL arrays by DWORD as Logix does.

### Changed

- `tag list` names structure types by their template (`Motor`); JSON `type` was `"struct 0x0123"` (kept when the template cannot be read). BOOL arrays, which Logix lists as DWORD arrays, show as `BOOL`.
- `tag decode` names the structure (`Motors[1] = Motor[1] (handle 0xBEEF)`; JSON field `struct`); STRING values of decoded fields are quoted.
- `diagnose` reports the identity status word (`status=0x0000`) instead of an empty value.
- With `adapter --logix`, an index into a BOOL array counts DWORDs (`Bits[1]` is bits 32 to 63), as on a Logix controller.

### Added

- [docs/examples.md](docs/examples.md): every documented command run against the simulated adapter with its real output, regenerated by `make examples`; the README shows these outputs.

### Upgrade notes

- Scripts that matched `"struct 0x...."` in `tag list` JSON should use the `template` field, which is unchanged.

---

## v0.1.0

**Date:** 2026-10-26  
**Previous release:** none

### Summary

The first release of ethernetipctl: an EtherNet/IP and CIP command-line originator, diagnostics tool and adapter simulator, built on go-ethernetip and following the structure and conventions of dnp3ctl (`--format text|json|table`, a JSON error object, stable exit codes, `ETHERNETIPCTL_*` environment variables).

### Dependencies

- Built on [go-ethernetip v0.1.0](https://github.com/otfabric/go-ethernetip/releases/tag/v0.1.0).

### Added

- **Discovery and identity:** `discover` (one ListIdentity datagram to a broadcast address or a device; never a scan), `identify` (ListIdentity over the session and the Identity object), `status` (health in one line), `services`, `interfaces`.
- **Explicit messaging:** `read` (Get_Attribute_Single, Get_Attributes_All with `--all`; aliases `attribute`, `get`) and `write` (Set_Attribute_Single) of any `@class/instance/attribute`, raw hex or decoded and encoded as CIP data types; `objects` (the Message Router's class list), `object` (class attributes and an instance), `reset`. `--route` (Unconnected_Send) and `--connected` (Class 3) on every explicit command.
- **Connections and I/O:** `session` (alias `connect`), `forward-open` (with `--keep`), `forward-close`, `connections` (Connection Manager counters), `io` (Class 1 I/O connections streaming the inputs), `assembly read` and `assembly write`.
- **Diagnostics:** `diagnose`, eight structured checks with outcome and timing (exit 7 when one fails).
- **Logix tags (Rockwell, vendor specific):** `tag read`, `tag write` (also single bits), `tag list`, `tag types`, `tag decode`.
- **EDS:** `eds inspect`, `eds validate` (exit 3 on errors), `eds generate` (from a device or flags), `eds codegen` (Go code).
- **Adapter simulator:** `adapter` (alias `server`) from flags or a YAML/JSON model (identity, assemblies, echo, Logix templates and tags), streaming its events.
- **Safety:** every command that changes a device needs `--yes` and sends nothing without it.

### Upgrade notes

- First release.

---
