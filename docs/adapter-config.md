# Adapter model (`ethernetipctl adapter --config`)

`ethernetipctl adapter` serves a simulated EtherNet/IP adapter (a target) with go-ethernetip's server. Without `--config` it serves a default adapter, shaped by flags; with `--config` it serves the model of a YAML file (or a JSON file, by its `.json` extension). Unknown fields are an error: a misspelt key does not pass silently. A file holds one document; content after it is an error too. An invalid model exits `3` (`invalid_config`) before anything listens.

## What every adapter has

The standard objects of go-ethernetip's server: Identity (1), Message Router (2), Assembly (4), Connection Manager (6), Port (0xF4), TCP/IP Interface (0xF5) and Ethernet Link (0xF6). It accepts sessions on TCP, answers ListIdentity and ListServices on UDP at the same port, routes Unconnected_Send for slot 0 of the backplane (`--route 1/0`) to itself, opens Class 3 connections to the Message Router and Class 0/1 I/O connections to its assemblies, and answers the Reset service of the Identity object with success (logging a `reset` event; nothing else happens).

## The model

```yaml
# ethernetipctl adapter model: a small I/O adapter with a Logix tag database.
identity:
  vendor_id: 65535
  device_type: 12          # communications adapter
  product_code: 7
  revision: "2.1"
  serial_number: 0x00C0FFEE
  product_name: "model adapter"

assemblies:
  - {instance: 100, kind: input, size: 8, data: "0102030405060708"}
  - {instance: 150, kind: output, size: 8}
  - {instance: 151, kind: config, size: 4}
  - {instance: 152, kind: input-only}
  - {instance: 153, kind: listen-only}

echo:
  - {output: 150, input: 100}

logix:
  program_name: "Line1"
  templates:
    - id: 0x200
      name: Valve
      handle: 0x1234
      size: 8
      members:
        - {name: Position, type: REAL, offset: 0}
        - {name: Open, type: BOOL, bit: 0, offset: 4}
        - {name: Hosts, type: SINT, offset: 4}
  tags:
    - {name: Count, type: DINT, value: "5"}
    - {name: Levels, type: REAL, dims: [3], value: "1.5,2.5,3.5"}
    - {name: Label, type: STRING, value: "tank 1"}
    - {name: Valves, type: struct, template: 0x200, dims: [2]}
    - {name: "Program:Main.Step", type: INT, value: "3"}
```

This file is [`testdata/adapter.yaml`](../testdata/adapter.yaml); the tests serve it.

### `identity`

| Field | Meaning |
|-------|---------|
| `vendor_id` | Vendor ID. 65535 (0xFFFF) marks an unregistered vendor |
| `device_type` | Device type: 12 communications adapter, 43 generic device, 14 programmable logic controller, … |
| `product_code` | Product code |
| `revision` | `"major.minor"`, major 1 to 127 |
| `serial_number` | Serial number |
| `product_name` | 1 to 32 characters |

The state is always 3 (operational). `--product-name`, `--vendor-id`, `--product-code`, `--serial` and `--revision` override the model's values.

### `assemblies`

| Field | Meaning |
|-------|---------|
| `instance` | Instance number, unique, not 0 |
| `kind` | `input` (produced by the adapter, T->O), `output` (consumed, O->T; one exclusive owner at a time), `config` (receives the configuration data of a Forward_Open), `input-only` and `listen-only` (heartbeat connection points; size 0) |
| `size` | Size in octets (0 to 65000) |
| `data` | Initial data as hex, exactly `size` octets; zeros when omitted |

Without `assemblies` (and without `--config`) the adapter has OpENer's sample set: input 100 and output 150 of 32 octets, configuration 151 of 10, heartbeats 152 (input-only) and 153 (listen-only). `--assembly instance:kind[:size]` (repeatable) replaces the model's assemblies.

Every write of an output or configuration assembly, by an I/O connection or by Set_Attribute_Single, is logged as an `assembly-write` event with its data and run/idle state. Assembly data is read with `ethernetipctl assembly read` or with an I/O connection.

An I/O connection is refused when its timeout (RPI x 4 << multiplier) is above 2 minutes, or when it would bring the production above 40000 datagrams a second for all connections together or 10000 for one client host. `--max-io-timeout` and `--max-io-production` set other limits: a duration up to 512h (`90s`, `30m`; `0` is the default of 2 minutes), and a number of datagrams a second up to 1000000 (`0` is the default of 40000); the share of one host is a quarter of the whole. Anything else is refused before the adapter listens (exit `3`, or `2` for what is no duration or number). For example, for a connection with an RPI of 10 s that times out after 21 minutes:

```console
ethernetipctl adapter --echo --max-io-timeout 30m
```

They are flags only, not fields of the model, and do not go with `--project`, which has no assemblies.

### `echo`

Each entry copies the data written to output assembly `output` into input assembly `input` (same size), so that an originator sees its outputs come back as inputs. `--echo` pairs each output assembly with the input assembly of the same size with the lowest instance.

### `logix`

An emulated Rockwell Logix tag database (vendor specific, not CIP) for the `tag` commands: symbolic Read Tag and Write Tag with their fragmented forms, Read-Modify-Write, the tag list, templates and the program name. `--logix` adds a demo database (tags `Count`, `Speed`, `Flags`, `Values[10]`, `Name`, `Motors[2]` of a `Motor` UDT, and `Program:Main.Local`) when the model has none.

| Field | Meaning |
|-------|---------|
| `program_name` | The project name the Program Name object reports (default `OTFabric`) |
| `access_status` | The general status a refused read or write is answered with (default `0x0F`, privilege violation). Which status a Logix controller answers is not taken from a recording: set the one your client expects |
| `templates` | Structure (UDT) definitions: `id` (1 to 0x0FFF), `name`, `handle` (unique), `size` in octets, `members` |
| `templates[].members` | `name`, `type` (an atomic type, `STRING`, or `struct` with `template`), `array` (the length of an array member), `bit` (the bit of a BOOL member in the octet at `offset`: 0 to 7), `offset` |
| `tags` | `name` (controller scope, an I/O module's tag such as `Local:1:I`, or `Program:<name>.<tag>`), `type` (`BOOL`, `SINT`, `INT`, `DINT`, `LINT`, `USINT`, `UINT`, `UDINT`, `ULINT`, `REAL`, `LREAL`, `BYTE`, `WORD`, `DWORD`, `LWORD`, `STRING`, or `struct` with `template`), `dims` (up to three array dimensions), `value`, `access` |
| `tags[].access` | What originators may do with the tag, as a Logix tag's External Access: `read-write` (the default), `read-only` (writes refused) or `none` (reads and writes refused). The tag list names the tag either way, and gives its external access as Read/Write |
| `tags[].value` | The initial value: one value per element, comma-separated (decimal or 0x-prefixed hex for integers; for `REAL` and `LREAL` a decimal number such as `5`, `-1.5` or `2.5e-3`, in no other notation, as on the command line); for `STRING` the text, several separated by `\|` for an array. A structure tag starts zeroed. An integer with a leading zero (`0600`) is refused here, as on the command line. In the fields that are numbers, such as `size` and `instance`, YAML reads a bare number with a leading zero as octal (`size: 0600` is 384), so write none |

A Logix BOOL member is a bit of a hidden host member, as the controllers lay them out: declare the host (`SINT` at the same offset) as in the example. Every write of a tag by an originator is logged as a `tag-write` event; every read or write its `access` refuses as a `tag-refused` event (`service` read or write, `tag`, `status`), with no `tag-write`.

### Bounds

A file, a model or a scenario, holds at most 16 MiB, also with each YAML alias written out, and at most 262144 values, with at most 64 keys in one mapping. The values are counted before the file is decoded, by the characters `,` `:` `?` `[` `{` `-` and `#` wherever they stand: a comment counts, and so does each element of `1,2,3`. Besides the bounds of each field (an assembly of at most 65000 octets; a tag of at most 16 MiB, in up to three dimensions of 1 to 1048576 each), a model holds at most 4096 assemblies, 4096 tags and 4096 templates, and at most 64 MiB of data in its assemblies and tags together (a `STRING` counts 88 octets, a BOOL array the DWORDs that hold it, a structure its template's `size`). A model above them is refused as `invalid_config` (exit 3) before the adapter starts.

## A Logix project

`--project file.L5X` serves a Rockwell Logix project as a simulated controller, in place of a model: `--config`, `--logix`, `--assembly`, `--echo` and the identity flags do not go with it. It has the tags of the controller and its programs, the data types, aliases, external access, constants and the values in the file. Its identity says that it is simulated.

```console
ethernetipctl adapter --project line.L5X --allow-client 127.0.0.1 --check
ethernetipctl adapter --project line.L5X --allow-client 127.0.0.1 --scenario scenario.yaml
```

**It is a simulation.** No logic runs and there are no modules. An L5X file has no offsets: the layout of a structure is calculated by rules that come from published examples and recordings, and a type with a member that no evidence covers is left out with its tags. That a client works with it does not show that it works with a controller. See [go-ethernetip's documentation](https://github.com/otfabric/go-ethernetip/blob/main/docs/L5X.md#simulated-controller).

**`--check`** reads and checks everything that the same command line without it would, reports what is served, what is left out and what is served otherwise than the project tells, and does not listen. It exits `1` when something is left out. Safety tags and programs are never served; they do not change the exit code, but the report always lists each of them (code `safety`) and counts them, and so does the `project` event of the adapter that runs: `3 left out (2 safety)`. A tag of a class or a kind that is not known is no safety part, and counts.

**Clients.** Only those that `--allow-client` names are let in: an IPv4 address (the adapter does not serve IPv6), or a network as `192.168.1.0/24`; repeat it for more. Without a name the adapter does not start, unless `--allow-any-client` is given. A client that is refused loses its connection before a request is read, and is a `client-refused` event. **This is a filter, not authentication:** whoever can use a named address is let in, and behind address translation (NAT, a published port of a container) the adapter sees the translator's address in place of the client's, so that it lets in all behind it or none ([SECURITY.md](../SECURITY.md#running-the-adapter)). Without `--project` the adapter lets every client in.

### The scenario

`--scenario` is a YAML file, or a JSON file by its extension. It is read once, before the adapter listens: no client changes it.

```yaml
repeat: 1m
steps:
  - at: 0s
    set:
      - {tag: LineSpeed, type: DINT, value: "600"}
      - {tag: Pump1.Speed, type: DINT, value: "1450"}
  - at: 30s
    set:
      - {tag: LineSpeed, type: DINT, value: "0"}
faults:
  - {kind: lost-answer, tag: LineSpeed, writes: true, skip: 1, times: 1}
  - {kind: late-answer, tag: Produced, reads: true, delay: 250ms}
```

This is [`testdata/scenario.yaml`](../testdata/scenario.yaml), for [`testdata/line.L5X`](../testdata/line.L5X).

| Field | Meaning |
|-------|---------|
| `repeat` | Starts the steps again after this time, later than the last step; without it they are played once, and a `scenario-ended` event says so |
| `steps[].at` | Time after the start: `500ms`, `10s`, `1m`. The steps are in the order of their time; those at `0s` are done before the adapter listens. Messages count steps and faults from 0 |
| `steps[].set` | Values that are set together: `tag` (also a member or an element), `type` and `value` as `tag write` takes them. A tag that no client may access can be set, a constant cannot |
| `faults[].kind` | See below |
| `faults[].tag` | The full name of a tag, or of an alias for the requests that use it; every tag without it |
| `faults[].reads`, `writes` | Which requests; both without either |
| `faults[].skip`, `times` | How many requests pass first, and for how many the fault is; 0 is without an end |
| `faults[].status` | The general status of `refuse`. Not one that leaves open whether a write was done (0x01, 0x06, 0x07, 0x11, 0x1B, 0x22) |
| `faults[].delay` | The time of `delay` and `late-answer` |

| Kind | A write is | The client |
|------|------------|------------|
| `refuse` | not done | gets `status` |
| `delay` | done after `delay`, also when the client gave up | gets the answer then, if it still waits |
| `late-answer` | done at once | gets the answer after `delay`, if it still waits |
| `lost-answer` | done | gets no answer |
| `disconnect` | not done | loses the TCP connection |
| `disconnect-after` | done | loses the TCP connection |

The first fault that applies to a request counts. At the end a `fault` event for each says to how many requests it was applied.

A read or write that the project does not permit is refused without an event of its own: `tag-refused` is for the `access` of a model. `--requests` shows the request with its status.

### In a container

The image `ghcr.io/otfabric/ethernetipctl` has the tool and nothing else, no shell included; it runs as a user without rights, in `/work`. In a container the adapter has to listen on `0.0.0.0`.

```console
docker network create --subnet 172.30.5.0/24 plant
docker run --rm --name plc --network plant -v "$PWD:/work:ro" \
  ghcr.io/otfabric/ethernetipctl:0.20.0 \
  adapter --project line.L5X --listen 0.0.0.0 --allow-client 172.30.5.0/24
```

Clients on the same Docker network reach it as `plc`, each with an address of its own: name the subnet or an address in it. With a published port (`-p 127.0.0.1:44818:44818`) Docker translates the addresses: every client has that of Docker's gateway, such as `172.17.0.1`, which the `client-refused` event shows. Naming it lets in all that reach the port, so publish it on `127.0.0.1` only.

## Events

The adapter writes one record per event to stdout (`--format text`, `json` for JSON Lines, or `table`): `listening` (with the TCP, UDP and I/O addresses), `connected` and `disconnected` (TCP sessions), `request` (every explicit request and its status, with `--requests`), `connection-opened` and `connection-closed` (CIP connections, with their IDs, triad and path), `assembly-write`, `tag-write`, `tag-refused`, `reset`, `stopping`; with `--project` also `project` (what is served, before `listening`), `client-refused`, `scenario-ended` and `fault`. Up to 1024 events wait for stdout; while stdout does not keep up the adapter goes on serving, the events beyond those are left out, and a `dropped` event gives their number once there is room again (or at the end). With `--debug`, go-ethernetip's trace on stderr is written by a goroutine of the server's, at most 256 entries waiting: entries beyond those are left out, not delayed, and a `log-dropped` event after `stopping` gives their number. The server waits up to 5 s for its goroutines that are in the tool's code (the trace, the callbacks that turn into events) when it stops; an `abandoned` event after `stopping` gives the number of those it stopped waiting for. The `disconnected` event of a TCP session, and the `connection-closed` events of the Class 3 connections it ends, come from the server's report goroutine after the session ended: they can follow the `connected` of the same client's next session. See [json-output.md](json-output.md#streams).

## Listening

`--listen host[:port]` (default `127.0.0.1`, loopback only: give an interface address, or `0.0.0.0` for every interface, to serve the network; port `--port` or 44818; port 0 picks a free one, which the `listening` event names; when `ETHERNETIPCTL_LISTEN` gives an address beyond loopback, a line on stderr says so) and `--io-address` (default UDP 2222 on the listen host; `:0` picks a free port, which Forward_Open replies announce to the originator). ListIdentity over UDP is served at the TCP port of the same host when that UDP port is free; the `listening` event says when it is not.
