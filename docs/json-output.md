# `--format json` field conventions

These conventions are a **stable contract** for scripting. Field names are snake_case. A breaking change to a name or shape is called out in the release notes. The golden files in [`cmd/testdata/golden`](../cmd/testdata/golden) pin the output of representative commands (with timings, session handles, connection IDs and addresses replaced by placeholders); the tests fail when a field changes.

## General

| Concept | JSON fields |
|--------|-------------|
| Device | `target`: `host:port` as given (with the default port filled in) |
| Messaging | `route` (the `--route`, omitted when direct), `connected` (`true` over a Class 3 connection) |
| Paths | `path`: `@class/instance[/attribute]` with decimal numbers (`"@245/1/8"`); other paths as their segments in brackets (`"[class 0x04] [instance 151] [point 150] [point 100]"`) |
| Classes | `class` (number), `class_name` (`"Identity"`, `"TCP/IP Interface"`, `"Symbol (Rockwell)"`, or `"class 0x1234"` for one the catalog does not name) |
| Raw data | `data`: the octets as the device encodes them, lower-case hex without separators (`"0c74657374"`); `length` its size |
| Decoded values | `type` (the CIP type name, `"DINT"`, `"SHORT_STRING"`) and `value`: a number, a boolean (BOOL), a string (string types), or an array when the data holds several values. A LINT, ULINT or LWORD is a decimal **string** (`"9223372036854775807"`), a small one too: the type decides, never the value, because many parsers take a number as a double and round it above 2^53. Integers of up to 32 bits are numbers, and so are the command's own counters (`seq`, `round`, `size`). `data`, where a result has it, holds the octets. A REAL is the shortest decimal it holds (`1.1`); NaN and the infinities are the strings `"NaN"`, `"+Inf"`, `"-Inf"` |
| Durations | `duration_ms`, `rtt_ms`, `held_ms`, `ot_rpi_ms`, `to_rpi_ms`, `wait_ms` (numbers, milliseconds with fractions) |
| Text | UTF-8. A character that does not print (a control character, DEL, one that turns the direction of the text) is written as `\uXXXX`; the string keeps it. An octet that is not UTF-8 is U+FFFD |
| Times | RFC 3339 in UTC with milliseconds (`received_at`, `timestamp`) |
| Repeated rows | `devices`, `services`, `interfaces`, `objects`, `class_attributes`, `counters`, `checks`, `tags`, `members`, `params`, `assemblies`, `connections`, `issues`, `types`, `programs`, `instructions`, `modules`, `problems`, `excluded`, `skipped`, `declarations`, `reasons`, `needs`, `additional`: **arrays of objects**, empty arrays rather than null |
| A failure inside a result | `error` (or `identity_error`, `instance_error`, `exchange_error`) object: `kind`, `code`, `message`, and for a CIP refusal `cip_status` (number) and `extended_status` (array of numbers); omitted when there is none |
| Fatal error | one object `{"error": {"kind", "code", "message"[, "cip_status", "extended_status"][, "where", "line"][, "outcome"]}}` on stdout (`where` and `line`: the declaration and the line of an L5X file, where known; `outcome`: see [Outcome of a change](#outcome-of-a-change)), nothing else; see [exitcodes.md](exitcodes.md) |

## Outcome of a change

The fatal error of a command that changes a device (the ones that need `--yes`; `forward-open` and `io` only with what makes them need it) always has `outcome`, and no other error has it:

| `outcome` | The change |
|-----------|------------|
| `"not_sent"` | was not sent |
| `"refused"` | was refused: the target answered that it did not do it |
| `"unknown"` | was sent, and may have been carried out: no answer came, or none that settles it. Also the output data of an `io` connection that ended with an error: nothing confirms them |
| `"written"` | was carried out: the target confirmed it, and something after it failed. For `forward-open` and `io` with `--config-data`, the target took the configuration data |

These are the words of `tags[].outcome` of `tag write-many`, whose result tells each tag apart. An invocation that does not come to the command has the outcome as well, `"not_sent"`: a command line that cannot be parsed (an unknown flag, a missing argument; `kind` `"usage"`, exit 2) and a malformed environment variable (`kind` `"invalid_input"`, exit 3). With `--format json` both are this JSON object on stdout.

When stdout does not take a result, or takes a part of it, nothing more is written there, no error object either: what came after would be read as a part of the document. The error, with what became of the change, is text on stderr, exit 10 (`output_write_failed`).

A large result is written in parts, so that it never stands in memory as a whole. A document that is not complete is therefore possible, and always told: the exit code is not that of a result but 10, or 130 when an interrupt came in the middle (`context_canceled`, text `interrupted: the output is not complete`), and stderr has the error. What stdout has until then is the beginning of the document and no valid JSON. Look at the exit code before the text, or use `jq`, which refuses it.

## Identity

Used by `identify`, `status` and `discover`.

| Field | Meaning |
|-------|---------|
| `vendor_id`, `vendor_name` | the vendor ID and ODVA's name for it (`""` when the public list has none) |
| `device_type`, `device_type_name` | the device type (`12`, `"Communications Adapter"`) |
| `product_code`, `revision` (`"3.7"`), `serial_number` (number), `product_name` | |
| `status`, `status_flags`, `extended_device_status` | the status word (number), its set flags joined with `\|` (`"OWNED\|CONFIGURED\|MAJOR_RECOVERABLE_FAULT"`, `""` when none), and bits 4-7 |
| `state`, `state_name` | attribute 8, where it was reported (ListIdentity): `"nonexistent"`, `"self-testing"`, `"standby"`, `"operational"`, `"major-recoverable-fault"`, `"major-unrecoverable-fault"`, `"default"`, or `"state-<n>"`. Omitted for Get_Attributes_All |

## Results

| Command | Shape |
|---------|-------|
| `discover` | `address` (where the request went), `wait_ms`, `found`, `duration_ms`, `devices`: `address` (the sender of the reply), `socket` (the address the device reports for its TCP port), `protocol_version`, `identity` |
| `identify` | `target`, `route`, `connected` (of the request for `identity`; ListIdentity goes to the target itself), `list_identity` (`protocol_version`, `socket`, `identity` with `state`), `identity` (Get_Attributes_All; omitted with `identity_error` when that failed), `duration_ms` |
| `status` | `target`, `healthy`, `faults` (`"major-recoverable-fault"`, …, `"state standby"`), `identity`, `rtt_ms` |
| `services` | `target`, `count`, `services`: `name`, `version`, `capabilities`, `tcp`, `udp` |
| `interfaces` | `target`, `count`, `interfaces`: `type`, `type_name`, `data` |
| `read`, `write`, `assembly read`, `assembly write` | `target`, `route`, `connected`, `service` (`"Get_Attribute_Single"`, `"Get_Attributes_All"`, `"Set_Attribute_Single"`), `path`, `class`, `class_name`, `instance`, `attribute` (omitted for Get_Attributes_All), `length`, `data`, `type` and `value` (with `--type`, which the assembly commands do not have), `rtt_ms` |
| `objects` | `target`, `route`, `connected`, `count`, `objects`: `class`, `hex` (`"0xF5"`), `name`, `vendor_specific` |
| `object` | `target`, `route`, `connected`, `class`, `class_name`, `class_attributes` (`attribute`, `name`: `revision`, `max_instance`, `number_of_instances`, `max_class_attribute`, `max_instance_attribute`; `data` and `value`, or `error`, which an answer that is no number has next to its `data`), `instance`, `instance_data` (`""` for an instance that answers without data) or `instance_error` |
| `reset` | `target`, `route`, `type`, `rtt_ms` |
| `connections` | `target`, `route`, `connected`, `max_connections` and `active_connections` (omitted where the device lacks them or answers with no number), `counters`: `attribute`, `name` (`open_requests`, `open_format_rejects`, `open_resource_rejects`, `open_other_rejects`, `close_requests`, `close_format_rejects`, `close_other_rejects`, `connection_timeouts`), `value` or `error` |
| `session` | `target`, `route` (with `--connected`), `local`, `session` (the handle), `connection` (with `--connected`), `held_ms`, `duration_ms` |
| `forward-open` | `target`, `route`, `service` (`"Forward_Open"`, `"Large_Forward_Open"`), `transport` (`"class 1 cyclic"`), `ot_size`, `to_size` (connection sizes), `connection`, `closed`, `rtt_ms` |
| `forward-close` | `target`, `route`, `connection_serial`, `originator_vendor`, `originator_serial`, `path`, `rtt_ms` |
| `diagnose` | `target`, `ok`, `passed`, `failed`, `skipped`, `duration_ms`, `checks`: `name` (`tcp-connect`, `register-session`, `list-identity`, `list-services`, `identity`, `tcpip-interface`, `ethernet-link`, `connection-manager`), `status` (`"ok"`, `"error"`, `"skipped"`), `duration_ms`, `detail` (an object of the check's findings, see below) or `error` |
| `tag read`, `tag decode` | `target`, `route`, `connected`, `tag`, `type` (`"DINT"`, `"STRING"`, `"struct"`), `handle` (structures), `struct` (the structure's name, `tag decode`), `count`, `data`, `values` (atomic types and STRING), `fields` (decoded structures: `name`, `type`, `value` or `data` or nested `fields`; a `name` of more than 256 octets ends in `... (N octets)`), `rtt_ms` |
| `tag write` | `target`, `route`, `connected`, `tag`, `type`, `count`, `values`, `bit` (a bit written with Read-Modify-Write), `rtt_ms` |
| `tag read-many` | `target`, `route`, `connected`, `count`, `failed` (tags whose outcome is not `"read"`), `tags`: `tag`, `outcome` (`"read"`, `"refused"`: answered with a CIP status, `"failed"`: no usable answer), `type`, `handle` (structures), `values` (one element) or `data` (structures), `error`; `exchange_error` (why the reading ended before the last tag; an error object), `rtt_ms` |
| `tag write-many` | `target`, `route`, `connected`, `count`, `failed` (tags whose outcome is not `"written"`), `tags`: `tag`, `outcome` (`"written"`, `"refused"`, `"not_sent"`, `"unknown"`: sent without an answer that settles it), `type`, `count`, `values` (as asked for), `error` (of a tag that is `"not_sent"` only without `exchange_error`, which is its reason otherwise); `exchange_error` (why the writing ended before the last tag: no answer, or one that leaves a write open; an error object), `rtt_ms` |
| `tag list` | `target`, `route`, `connected`, `program` (`""` for controller scope), `program_name` (the project, where reported), `count`, `tags`: `name`, `type` (`"DINT"`, `"STRING"`, a structure's name such as `"Motor"`, or `"struct 0x0123"` when its template cannot be read or its name is longer than 256 octets), `dims` (array lengths), `instance`, `template` (structures), `system` |
| `tag types` | `target`, `route`, `connected`, `id`, `name`, `handle`, `size`, `members`: `name`, `type` (`"DINT[4]"`), `offset`, `info`, `hidden` |
| `eds inspect` | `file`, `device` (`vendor_id`, `vendor_name`, `device_type`, `device_type_name`, `product_code`, `revision`, `product_name`, `catalog`), `sections`, `params` (`number`, `name`, `type`, `size`, `units`, `min`, `max`, `default`, `path`, `enum_count`), `assemblies` (`number`, `name`, `instance`, `size`, `member_count`), `connections` (`number`, `name`, `classes` (an array: the transport classes that the file allows, empty for none), `ot_rpi`, `to_rpi`, `ot_size`, `to_size`, `path`), `errors`, `warnings` |
| `eds validate` | `file`, `valid`, `errors`, `warnings`, `issues`: `severity` (`"error"`, `"warning"`), `line`, `section` (256 octets of it at most; a longer one ends in `... (N octets)`), `message` |
| `project inspect` | `file`, `sha256`, `fingerprint`, `complete` (the export of a whole controller), `size`, `schema_revision`, `software_revision`, `target_type`, `target_name`, `contains_context` (`"yes"`, `"no"`, `"unknown"`), `controller` (`name`, `processor`, `revision`, `description`), `types`, `programs` (`name`, `description`, `context`), `tags`, `instructions` and `modules` (`name`, `encoded`), `excluded`, `skipped`, `unresolved` and `notes` (how many `project validate` lists). See [Logix projects](#logix-projects) |
| `project validate` | `file`, `sha256`, `fingerprint`, `complete`, `outcome` (`"resolved"`, `"unresolved"`), `accepted`, `unresolved`, `notes`, `problems`: `unresolved` (`false` for a note), `severity` (`"info"`, `"warning"`), `code`, `name`, `type` (the data type that is not described, for `type-not-described`; else omitted), `message`, `line`; `excluded`, `skipped` |
| `project compare` | `outcome`, `accepted`, `required` and `actual` (`file`, `sha256`, `fingerprint`, `complete`), or `controller` (`target`, `route`, `connected`) in place of `actual`; `summary` (`compatible`, `incompatible`, `indeterminate`, `excluded`: declarations of each), `declarations`: `kind`, `name`, `outcome`, `reasons`, `needs`; `additional`: `kind`, `name`; `duration_ms`. In `reasons` a `required` or `actual` of more than 256 octets ends in `... (N octets)` |
| `generate go` with `--output` | `kind` (`"go"`), `output`, `bytes`, `sha256`, `package`, `project`, `project_sha256`, `fingerprint` (the constant `Fingerprint` in the code), `tags` (the `--tag` names, empty for all). Without `--output` the Go source goes to stdout, whatever `--format` says |
| `snapshot take` | `kind` (`"snapshot"`), `output`, `bytes`, `sha256`, `target`, `route`, `connected`, `version`, `started`, `finished`, `changes`, `controller`, `project`, `count`, `failed` (tags not read in full), `omitted`, `tags`. See [Snapshots](#snapshots). With `--output -` the snapshot itself goes to stdout, whatever `--format` says |
| `snapshot inspect` | `file`, `sha256`, `version`, `started`, `finished`, `changes`, `controller`, `project`, `count`, `failed`, `omitted`, `tags`. See [Snapshots](#snapshots) |
| `snapshot compare` | `before` and `after` (`file` and `sha256`, or `target`, `route` and `connected` for a controller, and `version`, `started`, `finished`, `changes`, `controller`, `project`, `count`), `outcome` (`"equal"`, `"different"`, `"indeterminate"`), `schema` (`"compatible"`, `"incompatible"`, `"indeterminate"`), `values` (`"equal"`, `"changed"`, `"indeterminate"`), `identity` and `project` (`"same"`, `"different"`, `"unknown"`; part of no outcome), `summary` (tags by outcome), `omitted`, `types` (structures that differ: `name`, `differences`, `omitted`), `tags`: `name`, `outcome` (`"equal"`, `"changed"`, `"incompatible"`, `"missing"`, `"added"`, `"unreadable"`, `"indeterminate"`), `schema`, `values`, `differences` (`code`, `name`, `before`, `after`, and `unreadable` with that code), `omitted` |
| `eds generate`, `eds codegen` with `--output` | `kind` (`"eds"`, `"go"`), `output`, `bytes`, `sha256`. Without `--output` the EDS text or Go source itself goes to stdout, whatever `--format` says |
| `version` (`--json` or `--format json`) | `name`, `version` (no `v`; `"dev"` for a development build), `tag` (`""` without one), `commit` (`"unknown"` when not known), `built` (RFC 3339, or `"unknown"`), `libraries` (the OT Fabric libraries of the build: `name`, `version`), `go`, `platform` (`"linux/amd64"`), in that order |

A `connection` object has `class`, `ot_connection_id`, `to_connection_id`, `connection_serial`, `originator_vendor`, `originator_serial` (the triad forward-close needs), `ot_rpi_ms`, `to_rpi_ms`, `path`.

The `detail` of the `diagnose` checks: `tcp-connect` `address`; `register-session` `session`; `list-identity` `product_name`, `vendor_id`, `revision`, `state`, `state_name`, `device_status` (the status word of the Identity object, which the other commands have as `status`), `status_flags`; `list-services` `services` (as `services` has them); `identity` `product_name`, `product_code`, `serial_number`; `tcpip-interface` `interface_status` (attribute 1 of the TCP/IP Interface object), `ip`, `mask`, `gateway`, `host_name` (when set); `ethernet-link` `speed_mbps`, `link_active`, `full_duplex`, `mac`; `connection-manager` the eight counters by name. A field of `detail` has the type that the field of its name has in the other commands: `session`, `serial_number` and `state` are numbers, and so are the two status words. `status` of a check is a word, and `detail` has no field of that name. In the text output the session handle, the serial number and the status words are in hex, all other numbers are decimal. Names and types changed after v0.19.0: see [below](#upgrading-a-script-that-reads-diagnose).

### Upgrading a script that reads `diagnose`

Up to v0.19.0 some fields of `checks[].detail` had a type or a name of their own. Later versions have those of the other commands:

| Check | v0.19.0 and before | Later | With `jq`, for both |
|---|---|---|---|
| `register-session` | `session`: `"0x40BFB1C2"` | `session`: `1086304706` | `.detail.session \| num` |
| `list-identity` | `status`: `"0x0000"`, with the flags behind it when there are any: `"0x0100 MINOR_RECOVERABLE_FAULT"` | `device_status`: `256`; the flags are in `status_flags` | `.detail \| .device_status // .status \| num` |
| `list-identity` | `state`: `"operational"` | `state_name`: `"operational"`; `state` is the number, `3` | `.detail \| .state_name // .state` |
| `identity` | `serial_number`: `"0x00000001"` | `serial_number`: `1` | `.detail.serial_number \| num` |
| `tcpip-interface` | `status`: `1` | `interface_status`: `1` | `.detail \| .interface_status // .status` |
| `list-services` | `services`: `"Communications"`, several with `,` between them | `services`: an array of objects | `.detail.services \| if type == "array" then map(.name) \| join(",") else . end` |

`num` reads both forms of a number. For example the status word of the device, whichever version wrote the report:

```sh
ethernetipctl diagnose 192.168.1.10 --format json | jq '
  def num: if type == "string"
    then split(" ")[0] | ascii_downcase | ltrimstr("0x") | explode | reduce .[] as $c (0; . * 16 + $c - (if $c > 57 then 87 else 48 end))
    else . end;
  .checks[] | select(.name == "list-identity") | .detail | .device_status // .status | num'
```

With a later version alone, `.checks[] | select(.name == "list-identity") | .detail.device_status` is enough. `status` of a check, the word `"ok"`, `"error"` or `"skipped"`, is as it was; a script that searched the whole report for `status` finds only that now.

## Logix projects

The words of `outcome` and `code` below are part of the contract. `message` is for people and may change.

| Field | Meaning |
|-------|---------|
| `types` | `name`, `description`, `family`, `class`, `recognized` (`false`: a class or family without a known meaning, all access in it is unknown), `context`, `members`: `name`, `type`, `dims` (an array, empty for a single value), `access`, `hidden`, and for a bit `host` and `bit`. No offsets: an L5X file has none |
| `tags` | `name` (`"Program:Main.Speed"`), `program` (`""` for the controller), `description`, `kind` (`"base"`, `"alias"`, `"produced"`, `"consumed"`), `type` (`""` for an alias), `dims`, `usage` (as written; `""` when the file gives none), `access`, `effective_access`, `whole_access`, `constant` (`"yes"`, `"no"`, `"unknown"`), `alias_for` (as written), `target` (`name`, `type`, `dims`: the storage of an alias; omitted when the file does not describe it), `context` |
| `access` | `"read-write"`, `"read-only"`, `"none"` or `"unknown"`, which permits nothing. `access` is what the project declares for the name, `effective_access` what is left of it through aliases, `whole_access` what is left with every member of the value. None of them is a permission of a controller |
| `context` | `true` for a component that the export has for reference only |
| `excluded` | `name`, `code` (`"safety"`, `"class-unknown"`, `"tag-type-unknown"`), `message`, `line` |
| `skipped` | `element` (an XML name), `count`: elements that are not read |
| `accepted` | with `--accept`: `accept` (`code`, `name`: every declaration of that name, whatever its `kind`; `""` for all), and the `outcome` when the caller answers for them, which is that of the exit code. An assumption, and no verified fact: `outcome` beside it and every reason stay as they are |
| `outcome` of a comparison | `"compatible"`, `"incompatible"` (a certain difference), `"indeterminate"` (cannot be verified; no kind of compatible), `"excluded"` |
| `declarations` | `kind` is `"type"`, `"program"`, `"tag"`, or `"controller"` with an empty name: the controller's tag list as a whole. `needs` are the data types a declaration is made of: one that is not compatible and has no `reasons` has the outcome of a type in `needs` |
| `reasons` | `outcome`, `code`, `member` (the member of a data type it is about; omitted for the declaration as a whole), `exclusion` (for `excluded`, whichever side excludes it: a `code` of `excluded` above; else omitted), `required` and `actual` (what the two sides have, `""` where one has or tells nothing), `message` |
| `required`, `actual` of a reason | a type (`"DINT"`; `"structure 0x0F83"`, the number of its template, for a structure of the controller that the comparison did not have to read), dimensions (`"[10,2]"`, `"[]"` for a single value), an access in the words above, a constant, a kind, a usage, a class or family, the storage of an alias, or what a member is (`"DINT[4]"`, `"BIT at bit 1 of X"`) |
| `code` of a reason | `access`, `alias-target`, `change-mark`, `class`, `constant`, `dimensions`, `effective-access`, `excluded`, `family`, `kind`, `member-access`, `members`, `missing`, `type`, `type-not-described`, `type-not-seen`, `usage` |
| `code` of a problem | unresolved: `access-unknown`, `alias-unresolved`, `class-unknown`, `constant-unknown`, `context-unknown`, `type-not-described`, `usage-unknown`. Notes: `untested-revision`, `value-not-understood` |

The codes are those of go-ethernetip's packages [`l5x`](https://pkg.go.dev/github.com/otfabric/go-ethernetip/l5x) and [`logixproject`](https://pkg.go.dev/github.com/otfabric/go-ethernetip/logixproject). `fingerprint` identifies the declarations of a file (`"l5x1:"` and a SHA-256); it does not identify the project a controller runs.

## Snapshots

These fields are about a snapshot. The file that `snapshot take` writes has a format of its own, with its own version: go-ethernetip's [SNAPSHOT.md](https://github.com/otfabric/go-ethernetip/blob/main/docs/SNAPSHOT.md).

| Field | |
|---|---|
| `version` | The version of the format of the file |
| `started`, `finished`, `from`, `to` | RFC 3339 in UTC with microseconds, by the clock of the computer that read |
| `changes` | `"none"`: the controller tells changes of its tags, and there was none during the reading. `"not-told"`: it does not tell |
| `controller` | `vendor`, `device_type`, `product_code`, `revision`, `serial`, `name` of the Identity object, or `null`. It does not say which project the device runs |
| `project` | `fingerprint` and `complete` of the file of `--project`, or `null` |
| `tags` | `name`, `type` (`""` when not known), `dims`, `access` (`"read-write"`, `"read-only"`, `"none"`, `"unknown"`), `state` (`"read"`, `"partial"`, `"unreadable"`, `"not-listed"`), `from` and `to` (the value is from between them), `unreadable`: `name`, `reason`; with `--project` also `project`: `outcome`, `codes` |
| `code` of a difference | `listed`, `selected`, `type`, `dimensions`, `member`, `access`, `value`, `unreadable` |

`before` and `after` of a difference are strings. What they have depends on `code`:

| `code` | `before` and `after` |
|---|---|
| `value` | The two values, in the form of the file: `"9223372036854775807"`, `"0.1"`, `"NaN:7FC00000"` |
| `unreadable` | For each side that the field `unreadable` of the difference names (`["before"]`, `["after"]` or both) the reason, such as `"size"` or `"refused 0x0F"`. For the other side its value, or `"read"` for an array or a structure. A STRING can have the text of a reason: look at `unreadable` |
| `listed` | The state on each side, such as `"read"` and `"not-listed"`, or the reason `"no-member"` |
| `selected` | The state on the side whose snapshot has the tag; `""` on the other |
| `type`, `dimensions`, `member` | The types, the dimensions, or the type of the member; `""` where there is none |
| `access` | As `access` of `tags` |

`omitted` of all three commands is `0` for an ordinary report. The names and values that a report lists are bounded to 32 MiB together: a small file can have a very long name above very many values. `omitted` counts the differences, or entries of `unreadable`, that are left out then; the outcomes, `summary` and `failed` are those of everything. Of `snapshot compare` each tag and each type has an `omitted` of its own too, always there: how many more of its values differ or were not read, or of its members differ, than `differences` lists. The `omitted` of the result is the sum of them.

## Streams

| Command | Records (JSON Lines: one compact object per line) |
|---------|-------|
| `io` | one per input sample, as it arrives: `received_at`, `seq` (1-based), `run`, `size`, `data`, and in the first `connection`, whose triad `forward-close` needs should the device keep the connection. A sample is new input data (a new sequence count of the producer); with `--changes` only data or a run state that differs from the previous sample. The connection's IDs and the summary (samples, packets sent and received, drops, duplicates, state, and the samples not written when stdout was slower) go to stderr as text. Up to 1024 samples wait for stdout; when it is slower, the oldest are dropped, and `seq` shows the gap. When the connection was not closed at the end, a last record says so, which is no sample and has no `seq`: `connection`, `close_error` (why, in words: the device did not answer the Forward_Close or the connection to it was lost, so that it may have closed it; the Forward_Close was not sent; or the device refused it) and `closes_it` (the `forward-close` that closes it); the exit code is what it is without it, and an error object comes after it |
| `tag watch` | one per round: `started_at`, `round` (counts every round from 1, those without a record too), `missed` (rounds left out since the last record because one took longer than the interval), `controller_changed` (the controller reports that its tags changed since the round before), `failed` (tags of the round without a value), `tags` (as in `tag read-many`; with `--changes` only those that changed, and no record when none did), `exchange_error` (in the last record, when an exchange as a whole failed: the error object follows it); a round that a signal ended has no record |
| `adapter --check` | one document: `file`, `sha256`, `fingerprint`, `complete`, `outcome` (`ready` or `incomplete`), `served` (names of tags), `left_out` (a count), `safety_left_out` (how many of them are safety parts), `findings` (`kind`, `name`, `code`, `left_out`, `message`, `line`), `clients`, `any_client`, `steps`, `faults` |
| `adapter` | one per event: `timestamp`, `event`, and where they apply `address` (listening), `remote`, `service` and `status` (request; the service is named by its code alone, and a code that is one service of one class and another of the next, such as 0x4E, is `"service 0x4E"`), `instance`, `size`, `data`, `run` (assembly-write), `tag` (tag-write, tag-refused), `service` and `status` (tag-refused: read or write, and the status answered), `connection` (connection-opened, connection-closed), `detail`. Events: `listening`, `connected`, `disconnected`, `request` (with `--requests`), `connection-opened`, `connection-closed`, `assembly-write`, `tag-write`, `tag-refused`, `reset`, `stopping`, with `--project` also `project`, `client-refused`, `scenario-ended` and `fault` (`tag`, and in `detail` to how many requests it was applied), and `dropped` (the events left out while stdout did not keep up; `detail` gives their number: `"12 event(s) not written: the output did not keep up"`), and after `stopping`: `abandoned` (goroutines of the server still in the tool's code, such as a `--debug` trace that stderr does not take, when the server stopped waiting for them, after 5 s: `"1 server goroutine(s) still in the tool's code when the server closed"`), and with `--debug` `log-dropped` (the entries of the debug trace on stderr that go-ethernetip left out: `"40 server log entr(ies) not written: the log did not keep up"`) |

## Streams and stderr

- A streaming command writes **compact** JSON, one object per line, and so is its fatal error object after the records; every other command writes **one** indented JSON document.
- Progress, connection state, summaries and the `--debug` trace go to **stderr**, as text, in every format. stdout holds nothing but the result.
