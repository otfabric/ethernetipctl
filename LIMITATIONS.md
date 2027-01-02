# Limitations

What ethernetipctl does not do, or does only in part, and the bounds it applies. Protocol limits that come from go-ethernetip are listed in its [LIMITATIONS.md](https://github.com/otfabric/go-ethernetip/blob/main/docs/LIMITATIONS.md); what the tool was verified against is in the README's [What is verified](README.md#what-is-verified).

## Not supported

- **CIP Security**, in the tool and in go-ethernetip. The library can carry EtherNet/IP over TLS (TCP 2221), which is not CIP Security: it has no security objects, no profile and no DTLS for I/O data ([its limitations](https://github.com/otfabric/go-ethernetip/blob/main/docs/LIMITATIONS.md)). The tool does not use TLS either: every command speaks plain EtherNet/IP on TCP 44818 and UDP 2222.
- **Discovery asks once.** `discover` sends one ListIdentity datagram and does not repeat it. UDP promises no delivery: when the request or an answer is lost, on a busy network or a busy host, a device that is there is not listed, and nothing says so. "0 device(s)" does not prove that there is none; run the command again.
- **Scanning.** `discover` asks one address; prefixes, ranges, lists and wildcards are refused by every command ([SECURITY.md](SECURITY.md)).
- **Retries.** No request is ever repeated, but for the Forward_Close of `io`: it names one connection of this run and can close nothing else. After a timeout (exit 5), a lost connection (exit 4) or an interrupt (exit 130) a change may or may not have been carried out; the error says so (`outcome` is `unknown`): read back before writing again.
- **Exit code 9.** Reserved with its organisation meaning (permission); no command returns it ([docs/exitcodes.md](docs/exitcodes.md)).

## Originator

- **I/O output data does not change.** `io` sends `--output-data`, or zeros without it, from the first packet to the last, in run mode unless `--idle` ([SECURITY.md](SECURITY.md#commands-that-change-a-device)).
- **The I/O port is announced, not imposed.** A local I/O port other than UDP 2222 is announced to the device in the Forward_Open, which not every device honours.
- **Multicast.** Groups are joined on the system's choice of interface (the default route's) unless `--multicast-interface` names one; an `--io-address` bound to one unicast address receives no multicast on most systems.
- **Logix tags** are Rockwell services, which other devices refuse; the tool is tested against go-ethernetip's Logix tag server, not against a controller.
- **Several tags are not a transaction.** `tag read-many` and `tag write-many` give each tag its own outcome; the controller's program may run between two of them. They take one element of a tag (read) and no single bits; `tag read` takes no single bit either: read the tag and look at its bit. A tag's external access is not looked up before a write: the controller refuses it.
- **`tag watch` polls.** It asks at an interval; the controller sends nothing on its own. What changes and changes back between two rounds is not seen, and the values of a round are not of one instant. 100 tags and 100 ms are the bounds. A lost connection ends it: it does not connect again. An output that is read slowly slows it down, and the rounds left out are counted.

## Snapshots of Logix tags

- **Not of one instant.** The controller's program runs while the tags are read; each tag has the times between which its value was read.
- **No backup and no restore.** A snapshot has the tags you name and no logic or configuration, and no command writes one to a controller.
- **It does not show which project a controller runs.** The identity of the device and the fingerprint of a project are notes beside the values.
- **A change can go unseen** when it ends as it began while the tags are read, and always with a controller that does not tell of changes (`"changes": "not-told"`).
- **No form for every type.** Time types of newer firmware, elements of an array of BOOL and single bits are not read; more than 65535 elements are read element by element. The limits are 4096 tags, 262144 values and 32 MiB.
- **`snapshot compare` has no tolerance.** Values are equal when their bits are.
- **What is not known does not agree.** A controller that does not tell the external access of its tags, as older firmware, gives `"schema": "indeterminate"` and exit code 1, also when both snapshots are of it and every value is equal. The access of a single member is never known, and not part of the answer.
- **A snapshot file is not protected.** Its strict form finds mistakes and no manipulation. Sign it or keep its checksum when that matters: `snapshot inspect` and `snapshot compare` show the SHA-256.
- **No image of memory.** The values of supported types keep every bit; padding and other octets without a name are left out.
- **Not compared with a physical controller.** The tool is tested against go-ethernetip's Logix emulation and the simulated controller of this tool.

## Logix projects

- **L5X only.** ACD files are not read. Values, logic, modules and Add-On Instructions are not shown: of the last two, only the names. Nothing is written to a project or a controller.
- **Predefined types are not described** in an L5X file (`TIMER`, `COUNTER`, module-defined types), nor are the targets of an alias to a module. A project that uses them is unresolved, and a comparison of it indeterminate, also with itself. `--accept type-not-described=TIMER` takes one out of the exit code. The tool has no list of predefined types: it cannot tell one from a type that is missing by mistake.
- **A controller does not tell everything.** Constants, usage, produced and consumed tags, the target of an alias, the access of a member, and tags without external access are indeterminate with `--controller`. A fingerprint does not identify the project a controller runs.
- **Not compared with a physical controller.** The tool is tested against go-ethernetip's Logix tag server.
- **`adapter --logix` gives every tag as Read/Write** in its tag list, so a project with another access is incompatible with it.
- **`adapter --project` is a simulation.** No logic runs, there are no modules and no I/O assemblies, and the layout of structures is calculated: it agrees with the published examples and recordings there are, and was not compared with a controller for any other type. A type with a member that nothing shows (LINT, LREAL, unsigned types, arrays of structures), and every tag of it, is left out. `--check` lists that and exits with 1. That a client works with it does not show that it works with a controller.
- **Named clients are addresses, not identities.** `--allow-client` authenticates nobody: whoever can use a named address is let in. Behind address translation, a published port of a container included, all clients have one address, and `--allow-client` lets in all of them or none.
- **Faults are for reads and writes of tags**, not for sessions, tag lists or templates.
- **`--accept <code>=<name>` does not tell kinds apart.** It is for every declaration of that name: a data type and a tag can share one, and both are covered where they have that code. Programs and their tags have names of their own (`Program:Main`, `Program:Main.Step`).

## Files written with `--output`

- **Hard links are used where there are any.** Without `--force` a complete file gets its name in one step. On a file system without hard links (FAT) the file is created under its name and is visible before it is complete; it never replaces another one.
- **`--force` replaces the name.** A symbolic link to a file, to a directory or to nothing is replaced and not followed: what it leads to stays as it is. The directory must be writable. Windows does not replace a symbolic link to a directory: the command ends with exit code 10, and the link and the directory stay.
- **A device or a pipe is written into**, also through a symbolic link, and is not replaced. On Windows a symbolic link to a device is replaced like any other. This needs `--force` too, since the name exists.
- **The L5X project itself is refused** as the `--output` of `generate go`, with `--force` as well, by whatever name, symbolic or hard link.

## Adapter simulator

- **It accepts everything.** Every client that reaches it, every write, I/O connection and Reset. Reset does nothing but log an event. Without `--listen` it listens on 127.0.0.1 only (from v0.12.0).
- **One client host has a share of it.** One IPv4 address, or one IPv6 /64, holds at most 8 of the 64 sessions, 18 of the 144 TCP connections and 16 of the 128 CIP connections (go-ethernetip's defaults, from v0.13.0); beyond that a session or a connection is refused. The tool has no flag for these shares; that of the I/O production is a quarter of `--max-io-production`.
- **Explicit messages** are answered unconnected, routed to slot 0, and over Class 3 connections; no other route is served.
- **Events can be left out.** Up to 1024 events wait for stdout; beyond that they are dropped and a `dropped` event counts them. With `--debug`, up to 256 trace entries wait for stderr, and a `log-dropped` event counts those left out. At the end, an `abandoned` event counts the server goroutines still in the tool's code after 5 s.

## Releases

- **The binary archives up to v0.19.0 have no build provenance.** Their SHA-256 checksums are published in the same release, so they show a damaged download and not who built it. They stay as they are. From v0.20.0 each archive and the file of checksums have an attestation, made by the release workflow that the organisation's tools share: `gh attestation verify <archive> --repo otfabric/ethernetipctl --signer-repo otfabric/.github`. The installer compares the checksum and does not look at the attestation. A binary names its commit (`ethernetipctl version`). The container image has an attestation too, in every version: `gh attestation verify oci://ghcr.io/otfabric/ethernetipctl:<version> --repo otfabric/ethernetipctl`.

## Bounds

Figures of memory are the largest resident size of the process in at least three runs for each format, on macOS arm64 (10 processors) and on Linux arm64 (a container with 4), whichever was more; that of `tag list` is of macOS alone. They are what was measured and no promise: the garbage collector takes more or less room with the version of Go, the processors and the load.

| What | Bound | Where |
|---|---|---|
| Adapter model file, scenario file | 16 MiB each, in the file and with each YAML alias written out; 262144 values in the file, and 64 keys in one mapping. The values are counted before the file is decoded, by the characters `,` `:` `?` `[` `{` `-` and `#` wherever they stand, so that a comment and each element of `1,2,3` count as well. A file at the limit took at most 190 MB of memory, and one above it 100 MB. The largest model of this repository has 142 | `adapter.MaxModelSize`, `internal/adapter/model.go` |
| Adapter model | 4096 assemblies, 4096 tags and 4096 templates; 64 MiB of data in the assemblies and tags together; 65000 octets in one assembly | `internal/adapter/model.go` |
| Scenario | 65536 values with 1048576 elements together (`1,2,3` has three, a STRING is one), 256 faults | `adapter.MaxScenarioValues`, `adapter.MaxScenarioElements`, `adapter.MaxFaults` |
| Tags of `adapter --project` | 16 MiB for one, 64 MiB together; what is above is left out | go-ethernetip `logixsim` |
| EDS file | 16 MiB | go-ethernetip `eds.MaxFileSize` |
| L5X file | 128 MiB; XML elements 64 deep; 262144 tags, 16384 data types with 262144 members, 16384 programs, instructions and modules together; 1048576 single values, 64 MiB of values and descriptions; names of 512 octets; types nested 32 deep, aliases 16 | go-ethernetip `l5x.DefaultLimits` |
| Memory for an L5X file | `project inspect` took at most 540 MB and `project compare` at most 950 MB for files of 262000 tags (125 MB each: names of 41 characters, a description of 200 and a value for each); 430 and 720 MB for files of 31 MB with the tags alone. Nearly all of it is the project as the library keeps it, 200 MB for one of the large files, and the room of the garbage collector; the output adds nothing | go-ethernetip `l5x.Parse` |
| Source of `generate go` and `eds codegen` | 64 MiB; a project above it is `l5x_limit_exceeded`, exit 3: select tags with `--tag` | go-ethernetip `logixproject`, `eds` |
| Snapshot | 4096 tags, 262144 values, 32 MiB of file; 32 MiB of names and values in the report of `snapshot compare`, `inspect` and `take`; what is left out is counted (`omitted`), and part of the outcomes. A comparison of two files at these limits (32 MiB, 262140 strings of 41 control characters that all differ, with names of 1000 octets) took at most 300 MB of memory, `snapshot inspect` of one 210 MB, and a comparison of two files of 262140 numbers 120 MB, in any format: 93 MB hold the two snapshots, up to 37 MB the report, the rest is the room of the garbage collector. The output is written in parts of 64 KiB and adds nothing, in any format | go-ethernetip `logixsnapshot`, `internal/eip/snapshot.go` |
| `tag list` | 16 MiB of answers or 65536 answers; beyond that exit 6 (`protocol_violation`). The list needs about 300 octets of memory for each tag and the output is written tag by tag: 230 MB for the 780,000 tags with names of one letter that 16 MiB can hold. The name of a structure type longer than 256 octets is `struct 0x0123` there, and whole in `tag types`. The list has no time limit of its own, only `--timeout` for each answer: it ends at the first answer that does not come, and at an interrupt | go-ethernetip `logix.WithMaxTagListData`, `logix.WithMaxTagListReplies` |
| `tag read --count` | 1 to 65535 elements | the element count of the service |
| One tag value, also in `tag decode`, `tag watch` and a snapshot | 16 MiB in at most 65536 answers | go-ethernetip `logix` |
| Fields of `tag decode` | 65536 fields, in structures nested 32 deep; together at most the octets of the value and 65536 more: BOOLs share the octets of their host. Beyond that exit 6 (`protocol_violation`): the members of the template stand over the same octets many times. The name of a member has at most 256 octets, and the names of the members around a field have at most 512 in a row of a table; what is longer ends in `... (N octets)`. `tag types` has the members and their names whole | go-ethernetip `logix`, `internal/eip/tag.go`, `internal/types/tag.go` |
| `required` and `actual` of a reason in `project compare` | 256 octets, then `... (N octets)`: the name of a type stands at every tag that has it | `internal/eip/project.go` |
| Column of a table | made at most 256 characters wide. A longer cell is written whole, and the rest of its own row is out of line | `internal/format/table.go` |
| Section name in an issue of `eds validate` | 256 octets; what is longer ends in `... (N octets)`, in every format. `eds inspect` has it whole | `internal/eip/eds.go` |
| Messages on stderr | 1 MiB waits for a reader that does not keep up. A command waits for room a second at most, once, then leaves messages out and says how many | `internal/format/notes.go` |
| `tag watch` | 100 tags, 100 ms between two rounds | `internal/eip/watch.go` |
| `tag types` | template IDs 1 to 0x0FFF | the template ID of a tag's type |
| `discover` | 1024 devices, or as many as `--max-devices` says, at most 65536 (a device needs up to 365 octets of memory and the output is written device by device: 65536 devices took the command at most 77 MB in all, with names of 255 control characters, in any format). A device is an IP address: of two that answer from one address the first is listed. It ends with `--wait`, however many answer, or earlier with a shorter `--timeout` of the command line | go-ethernetip `client.DiscoverOptions`, `eip.MaxDiscoverDevices` |
| Connection path of `forward-open` and `io` | 255 words, `--config-data` and `--key` included | the size field of Forward_Open |
| Connection size of `forward-open` | 65535 octets, with the sequence count and the run/idle header: `--output-size` up to 65529, `--input-size` up to 65533 | the size field of Large_Forward_Open |
| `--rpi`, `--timeout-multiplier` | 1 µs to 4294967295 µs; 0 to 7 | the fields of Forward_Open |
| I/O data of one `io` connection | 65000 octets | go-ethernetip's scanner (`maxScannerSize`) |
| `io` input samples waiting for stdout | 1024 samples or 4 MiB of hex, the latest always kept; dropped samples are counted | `internal/eip/io.go` |
| Last record of `io` and `tag watch` | 1 s for stdout to take what is left, once the command is to end | `internal/eip/stream.go` |
| Adapter events waiting for stdout | 1024; dropped events are counted | `internal/adapter/run.go` |
| Adapter `--debug` entries waiting for stderr | 256; those left out are counted | `internal/adapter/run.go` |
| Adapter sessions, TCP connections and CIP connections of one client host | 8, 18 and 16 | go-ethernetip `server.WithMaxSessionsPerSource`, `server.WithMaxConnectionsPerOriginator` |
| Adapter I/O connections | a connection timeout (RPI x 4 << multiplier) of 120 s at most, and 40000 datagrams a second in all, 10000 for one client host; what is above is refused. `--max-io-timeout` and `--max-io-production` of `adapter` set other limits, up to 512 h and 1000000 datagrams a second; one client host has a quarter of the production | go-ethernetip `server.WithMaxIOTimeout`, `server.WithMaxIOProduction` |
| Adapter output at the end | 1 s to drain the queued events | `internal/adapter/run.go` |
| Adapter close | 5 s for the server's goroutines in the tool's code; those left are counted (`abandoned`) | go-ethernetip `server.DefaultCloseTimeout` |
