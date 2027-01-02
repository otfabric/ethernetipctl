# ethernetipctl — EtherNet/IP & CIP Command-Line Tool: Discover, Identify, Read & Write Attributes, I/O Connections, Logix Tags, EDS Files & Adapter Simulator

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![CI Status](https://github.com/otfabric/ethernetipctl/actions/workflows/ci.yml/badge.svg)](https://github.com/otfabric/ethernetipctl/actions/workflows/ci.yml)
[![Code Coverage](https://codecov.io/gh/otfabric/ethernetipctl/graph/badge.svg)](https://codecov.io/gh/otfabric/ethernetipctl)
[![Latest Release](https://img.shields.io/github/v/release/otfabric/ethernetipctl?label=release)](https://github.com/otfabric/ethernetipctl/releases)

**ethernetipctl is a command-line toolkit for EtherNet/IP, the industrial Ethernet protocol of ODVA, and the Common Industrial Protocol (CIP) it carries.** As an originator it finds devices with one ListIdentity request, identifies them, reads and writes any attribute with explicit messages (unconnected, routed through a backplane, or over Class 3 connections), lists the objects a device implements, opens and closes connections, exchanges I/O data with an adapter, and diagnoses a device step by step. It reads and writes the tags of Rockwell Logix controllers, inspects, validates and generates Electronic Data Sheets (EDS) and turns them into Go code, and inspects and compares Logix projects (L5X files) and generates Go code from them. As an adapter it simulates a device from a small model, so that a scanner or a PLC has something to talk to.

It is built for commissioning, troubleshooting a device or a network path, checking what a device says about itself, and hardware-free test setups. Output can be plain text, a table or JSON with stable exit codes, so it works in scripts and CI. It is written in Go on top of [go-ethernetip](https://github.com/otfabric/go-ethernetip).

**Quick links:** [Install](#install) · [Quick start](#quick-start) · [Features](#features) · [EtherNet/IP in two minutes](#ethernetip-in-two-minutes) · [Commands](#commands) · [Adapter simulator](#simulate-an-adapter) · [Safety](#safety) · [JSON and exit codes](#json-output-and-exit-codes)

> **Responsible use:** ethernetipctl sends real CIP requests. Only use it on devices and networks you own or are authorized to test. `write`, `reset`, `assembly write`, `tag write`, `tag write-many`, `forward-close` and `io` with output data change a device, and need `--yes` (see [Safety](#safety) and [SECURITY.md](SECURITY.md)): know what an attribute, an assembly or a tag does before you write it. ethernetipctl never scans address ranges.

## Install

```bash
curl -fsSL https://get.otfabric.io/ethernetipctl | sh
```

```powershell
irm https://get.otfabric.io/ethernetipctl.ps1 | iex
```

Linux (amd64, arm64, armv7), macOS (Intel, Apple silicon) and Windows (amd64, arm64). The installer verifies the release's SHA-256 checksum, installs per user without `sudo` (`~/.local/bin`, Windows `%LOCALAPPDATA%\OTFabric\bin`), and upgrades in place when run again. Pin a version with `OTF_VERSION=x.y.z`; for CI, containers and device images use `OTF_UNMANAGED_INSTALL=<dir>`; all options: [otfabric/install](https://github.com/otfabric/install#options). For offline machines, the archives and checksums are on [Releases](https://github.com/otfabric/ethernetipctl/releases).

From source (Go 1.26+): `go install github.com/otfabric/ethernetipctl@latest`

### Shell completion

Commands, flags, the values of `--format` and `--type`, and the EDS, L5X and model files of the flags and arguments that take one complete.

```bash
# bash (needs the bash-completion package)
mkdir -p ~/.local/share/bash-completion/completions
ethernetipctl completion bash > ~/.local/share/bash-completion/completions/ethernetipctl

# zsh: a directory on your fpath, then restart the shell
mkdir -p ~/.zsh/completions && ethernetipctl completion zsh > ~/.zsh/completions/_ethernetipctl
# and once in ~/.zshrc:  fpath=(~/.zsh/completions $fpath); autoload -U compinit && compinit

# fish
mkdir -p ~/.config/fish/completions && ethernetipctl completion fish > ~/.config/fish/completions/ethernetipctl.fish
```

```powershell
# PowerShell: add this line to your profile ($PROFILE)
ethernetipctl completion powershell | Out-String | Invoke-Expression
```

---

## Guides

Complete runs with a sample project, against a simulated controller:

- [Test a PLC client without a controller](docs/guides/test-a-client.md)
- [Go code from a Logix project](docs/guides/go-code-from-a-project.md)
- [Compare a running controller with a project](docs/guides/compare-a-controller.md)

## Quick start

[Install](#install) ethernetipctl. No device at hand? Start the simulated adapter in one terminal:

```console
ethernetipctl adapter --listen 127.0.0.1 --echo --logix
```

and talk to it from another (replace `127.0.0.1` with your device):

```console
# Which devices answer on this segment? (one ListIdentity broadcast)
ethernetipctl discover --address 255.255.255.255

# Who is it?
ethernetipctl identify 127.0.0.1

# Read the product name, decoded
ethernetipctl read 127.0.0.1 @1/1/7 --type SHORT_STRING

# Which objects does it implement?
ethernetipctl objects 127.0.0.1

# Check it step by step: TCP, session, identity, TCP/IP, Ethernet link, connections
ethernetipctl diagnose 127.0.0.1

# Watch input assembly 100 through an input-only connection
ethernetipctl io 127.0.0.1 --config 151 --output 152 --input 100 --input-size 32 --rpi 50ms

# A Logix tag (vendor specific), as JSON for a script
ethernetipctl tag read 127.0.0.1 Count --format json
```

```console
$ ethernetipctl identify 127.0.0.1
Identity of 127.0.0.1:44818 (in 1 ms)
ListIdentity:
  protocol version: 1
  socket:         127.0.0.1:44818
  product name:   "ethernetipctl adapter"
  vendor:         65535 (-)
  device type:    12 (Communications Adapter)
  product code:   1
  revision:       1.1
  serial number:  0x00000001
  status:         0x0000 -
  state:          3 (operational)
Identity object (Get_Attributes_All @1/1):
  product name:   "ethernetipctl adapter"
  vendor:         65535 (-)
  device type:    12 (Communications Adapter)
  product code:   1
  revision:       1.1
  serial number:  0x00000001
  status:         0x0000 -
```

Most commands of this README, run for real with their output, are in
[docs/examples.md](docs/examples.md) (regenerated by `make examples`).

---

## Features

| **Feature** | **Description** |
|---|---|
| Discover | One ListIdentity datagram over UDP to a broadcast address or one device; every device that answers within `--wait`, with its identity. Never a range scan. |
| Identify, status | ListIdentity over the TCP session and Get_Attributes_All of the Identity object: vendor (with ODVA's name), device type, product code, revision, status word and its faults, serial number, product name, state. `status` judges health in one line. |
| Services, interfaces | ListServices (capabilities: CIP over TCP, I/O over UDP) and ListInterfaces. |
| Read, write | Get_Attribute_Single, Get_Attributes_All (`--all`) and Set_Attribute_Single of any `@class/instance/attribute`; raw hex, and values decoded or encoded as CIP data types (`BOOL` … `LREAL`, `SHORT_STRING`, `STRING`, `STRING2`, arrays). |
| Routing, connected messaging | `--route 1/0` sends requests through a device's backplane (Unconnected_Send) to a module or controller; `--connected` sends them over a Class 3 connection. |
| Objects | The class list of the Message Router with names; the class attributes and an instance of any object. |
| Sessions and connections | Open a session and a Class 3 connection and see their IDs and intervals; test a Forward_Open of an I/O connection and close it, or keep it and close it later with `forward-close`; the Connection Manager's counters. |
| I/O | Class 1 I/O connections (exclusive owner, input only, listen only, multicast, Large_Forward_Open) with the scanner of go-ethernetip, streaming the inputs. |
| Assemblies | Read and write assembly data with explicit messages. |
| Diagnose | Structured checks with outcome and timing: TCP connect, RegisterSession, ListIdentity, ListServices, Identity, TCP/IP Interface, Ethernet Link, Connection Manager counters. |
| Logix tags | Rockwell Logix (vendor specific): read, write (also single bits), several tags in one command with one outcome each, list (controller and program scope), structure templates, and structures decoded with their templates. |
| EDS | Inspect, validate (exit code for CI), generate from a device or from flags, and generate Go code (identity, parameters, assembly structs, scanner configurations). |
| Logix projects | Rockwell L5X exports (vendor specific): inspect types, tags, aliases, access and exclusions; validate what a file leaves open; compare a project with another one or with a controller, without writing; generate Go types and checked tag bindings. |
| Adapter simulator | A simulated adapter from flags or a YAML/JSON model: identity, assemblies, echo, Logix tags; every connection, write and request streamed as an event. Or a Logix project (L5X) as a simulated controller, with values set at given times and faults, for named clients only. |
| Script-friendly | `--format text\|json\|table`, a single JSON error object on failure (with the CIP status), stable exit codes, `ETHERNETIPCTL_*` environment variables. |

### What is verified

Claims about the tool stand at one of these levels, as in go-ethernetip's [INTEROPERABILITY.md](https://github.com/otfabric/go-ethernetip/blob/main/INTEROPERABILITY.md):

- **Implemented and tested.** Every feature in the table above is tested end to end through the command tree, and the binary through `make e2e`. The peers are go-ethernetip's own server, adapter and Logix tag server on loopback, which share the tool's library: this shows that the tool uses the library correctly, not that it works with other implementations.
- **Interop verified.** The protocol work is go-ethernetip's, and so is its evidence. Its INTEROPERABILITY.md records which features passed against independent implementations (OpENer, cpppo, pycomm3, libplctag and others, in [ethernetip-interop](https://github.com/otfabric/ethernetip-interop)). The tool has an interop suite of its own for one feature: ten independent clients read the simulated controller of `adapter --project`, and nine of them write it ([TESTING.md](TESTING.md#independent-clients-and-the-simulated-controller)).
- **L5X files.** The reader is go-ethernetip's, tested with a small number of public exports of Studio 5000 34 to 36 and with files written by hand. No comparison with a physical controller is recorded.
- **Real devices.** No run against a real device or controller is recorded for the tool, Logix controllers included.
- **Certified.** Nothing is. Neither the tool nor go-ethernetip is conformance tested by ODVA.

---

## EtherNet/IP in two minutes

- **Encapsulation.** A device listens on TCP port 44818 (and UDP 44818 for ListIdentity). An originator registers a **session** (RegisterSession) and sends CIP requests in it. ListIdentity, ListServices and ListInterfaces ask the device about itself without a session.
- **Objects.** Everything a device exposes is an **object**: a class (Identity = 1, Message Router = 2, Assembly = 4, Connection Manager = 6, TCP/IP Interface = 0xF5, Ethernet Link = 0xF6, …), its instances, and their numbered attributes. A path `@1/1/7` is class 1, instance 1, attribute 7: the product name. Services act on them: Get_Attribute_Single (0x0E), Get_Attributes_All (0x01), Set_Attribute_Single (0x10), Reset (0x05).
- **Explicit messaging** is request and response: **unconnected** (each request on its own, possibly routed with Unconnected_Send through a chassis backplane: `--route 1/0` is slot 0) or **connected** over a **Class 3** connection opened with Forward_Open.
- **Implicit (I/O) messaging** exchanges **assembly** data cyclically over UDP port 2222 on a **Class 1** connection: the originator's outputs (O->T) and the device's inputs (T->O) every RPI (requested packet interval). The connection path names the configuration assembly and the two **connection points**; an input-only or listen-only connection uses a heartbeat point instead of the output assembly. A connection is identified by its **triad** (connection serial, originator vendor, originator serial), which Forward_Close needs.
- **EDS.** An Electronic Data Sheet describes a device: identity, parameters, assemblies, connections. Configuration tools import it.
- **Logix.** Rockwell's controllers add symbolic tag services (Read Tag 0x4C, Write Tag 0x4D, …) and their Symbol and Template objects. They are vendor specific: not part of CIP.

---

## Usage

### General CLI usage

```console
ethernetipctl <command> [arguments] [flags]
```

Numbers, in arguments and flags, are decimal or hex with `0x`, and may have a sign. A decimal number with a leading zero is refused, because readers disagree about it (`0100` is one hundred or the octal 64): write `100`. There is no octal and no binary notation.

A value of type `REAL` or `LREAL` is a decimal number: an optional sign, digits, then a fraction and an exponent where there are any (`5`, `-1.5`, `2.5e-3`), and it may have leading zeros. Nothing else is taken: no hex, no `_`, no `inf` or `nan`, and a digit on each side of the point (`0.5`, not `.5`). The text is rounded once, to the nearest value of the type; a number beyond the largest is refused.

A device is named as `host[:port]`: an IPv4 address or a host name, port 44818 unless `--port` or the host says otherwise. IPv6, prefixes, ranges, lists and wildcards are refused: every command addresses one device.

| Global flag | Meaning |
|---|---|
| `--format text\|json\|table` | Output format of stdout (`ETHERNETIPCTL_FORMAT`) |
| `--timeout D` | Timeout of connecting and of each request, e.g. `500ms`, `5s` (default 5s; `ETHERNETIPCTL_TIMEOUT`) |
| `--port N` | Port of a host without one (default 44818; `ETHERNETIPCTL_PORT`) |
| `--debug` | go-ethernetip's protocol log on stderr, and the causes of an error |

Results go to stdout; progress, connection state, summaries and the debug trace to stderr.

### Commands

| Command | What it does | Changes the device |
|---|---|---|
| `discover --address A [--wait D] [--local IP]` | One ListIdentity over UDP to a broadcast address or one device | no |
| `identify <host>` | ListIdentity and the Identity object | no |
| `status <host>` | Health in one line | no |
| `services <host>`, `interfaces <host>` | ListServices, ListInterfaces | no |
| `read <host> <path> [--all] [--type T]` (aliases `attribute`, `get`) | Get_Attribute_Single / Get_Attributes_All | no |
| `write <host> <path> (--data HEX \| --type T --value V) --yes` | Set_Attribute_Single | **yes** |
| `objects <host>` | Message Router class list | no |
| `object <host> <class> [instance]` | Class attributes and Get_Attributes_All of an instance | no |
| `reset <host> [--type 0\|1] --yes` | Identity Reset (0 power cycle, 1 factory defaults) | **yes** |
| `session <host> [--connected] [--hold D]` (alias `connect`) | Open a session (and a Class 3 connection) and show it | no |
| `forward-open <host> --config --output --input --output-size --input-size --rpi [--keep]` | Test a Forward_Open of an I/O connection | opens a connection |
| `forward-close <host> --connection-serial --originator-serial --config --output --input --yes` | Forward_Close a connection by its triad | **yes**: closes a connection |
| `connections <host>` | Active/max connections and Connection Manager counters | no |
| `io <host> --config --output --input --output-size --input-size --rpi [--duration] [--output-data HEX --yes]` | Stream the inputs of an I/O connection | **yes** with output data |
| `assembly read <host> <instance>` / `assembly write <host> <instance> --data HEX --yes` | Assembly data (attribute 3 of class 4) | write: **yes** |
| `diagnose <host>` | Structured checks with timing | no |
| `tag read\|read-many\|watch\|write\|write-many\|list\|types\|decode …` | Rockwell Logix tags (vendor specific) | write: **yes** |
| `eds inspect\|validate\|generate\|codegen …` | Electronic Data Sheets | no |
| `project inspect\|validate <file.L5X>` | Logix project: declarations, and what it leaves open or out | no |
| `project compare <required.L5X> (<actual.L5X> \| --controller <host>)` | Compare a project with another one, or with a controller | no |
| `generate go --project <file.L5X> [--tag T ...]` | Go types and checked tag bindings of a Logix project | no |
| `snapshot take <host> <tag> [<tag>...] --output file.json` | Save the values of Logix tags, with their types, in a file | no |
| `snapshot compare <before.json> (<after.json> \| --controller <host>)` | What differs between two snapshots, or a snapshot and a controller | no |
| `snapshot inspect <file.json>` | Check a snapshot, and show what is in it | no |
| `adapter [--config model.yaml]` (alias `server`) | Simulated adapter | — |
| `adapter --project <file.L5X> --allow-client <address> [--scenario file.yaml] [--check]` | A Logix project as a simulated controller | — |
| `version [--json]`, `completion bash\|zsh\|fish\|powershell` | The version on one line (or JSON); shell completion | |

`--route 1/0` (Unconnected_Send through a backplane; `1/0,2/192.168.1.10` for several hops) works with every command that sends CIP requests, except `diagnose`, which checks the host itself; `--connected` (a Class 3 connection) with `identify`, `read`, `write`, `objects`, `object`, `connections`, `session`, `assembly`, `tag`, `project compare` and `snapshot`.

Every command's own flags, with their types and defaults, are in [docs/commands.md](docs/commands.md).

`attribute` is an alias of `read`: reading one attribute is what `read` does, and `read --all` reads them all.

### Discover and identify

```console
# Every device on the local segment, as a table
ethernetipctl discover --address 255.255.255.255 --format table

# A directed broadcast from one interface, waiting 3 seconds
ethernetipctl discover --address 192.168.1.255 --local 192.168.1.20 --wait 3s

ethernetipctl identify 192.168.1.10
ethernetipctl status 192.168.1.10
ethernetipctl services 192.168.1.10
```

`discover` sends exactly one datagram; devices delay their answer to a broadcast by up to `--max-delay` (their default is 2 s), so keep `--wait` longer. A `--timeout` on the command line that is shorter than `--wait` ends it earlier (`--timeout 0` is 5 s, here as everywhere); `ETHERNETIPCTL_TIMEOUT` does not. A datagram can be lost, and the device that it was for or from is then missing without a word: run the command again when a device that you expect is not listed.

### Read and write attributes

```console
# The product name, and the whole Identity object
ethernetipctl read 192.168.1.10 @1/1/7 --type SHORT_STRING
ethernetipctl read 192.168.1.10 @1/1 --all

# The IP configuration of the TCP/IP Interface object, as hex
ethernetipctl read 192.168.1.10 @0xF5/1/5

# Through the backplane to the module in slot 2, over a Class 3 connection
ethernetipctl read 192.168.1.10 @1/1/7 --type SHORT_STRING --route 1/2 --connected

# Write the multicast TTL (needs --yes)
ethernetipctl write 192.168.1.10 @0xF5/1/8 --type USINT --value 1 --yes

# The object list, and one object
ethernetipctl objects 192.168.1.10
ethernetipctl object 192.168.1.10 ethernet-link
```

For example, against the simulated adapter:

```console
$ ethernetipctl read 127.0.0.1 @1/1/7 --type SHORT_STRING
Read @1/1/7 (Identity) Get_Attribute_Single at 127.0.0.1:44818: 22 octets in 0.2 ms
  data:           15 65 74 68 65 72 6e 65 74 69 70 63 74 6c 20 61 64 61 70 74 65 72
  value:          SHORT_STRING "ethernetipctl adapter"
$ ethernetipctl read 127.0.0.1 @1/1/99
error: the target refused the request: Get_Attribute_Single @1/1/99: attribute not supported (0x14)
$ echo $?
6
```

Paths are `@class/instance/attribute` with decimal or `0x` hex numbers, or the hex octets of a padded EPATH (`"20 01 24 01 30 07"`). Classes in `object` are numbers or names (`identity`, `tcp/ip interface`, `0xF6`).

### Connections and I/O

```console
# Does the device accept this exclusive-owner connection? (opened and closed again)
ethernetipctl forward-open 192.168.1.10 --config 151 --output 150 --input 100 --output-size 32 --input-size 32 --rpi 10ms

# Keep an input-only connection, close it later by its triad
ethernetipctl forward-open 192.168.1.10 --config 151 --output 152 --input 100 --input-size 32 --rpi 1s --timeout-multiplier 4 --keep
ethernetipctl forward-close 192.168.1.10 --connection-serial 4711 --originator-serial 305419896 --config 151 --output 152 --input 100 --yes

# Watch the inputs, only when they change, for a minute
ethernetipctl io 192.168.1.10 --config 151 --output 152 --input 100 --input-size 32 --rpi 20ms --changes --duration 1m

# Exclusive owner, writing outputs (needs --yes)
ethernetipctl io 192.168.1.10 --config 151 --output 150 --input 100 --output-size 4 --input-size 32 --rpi 10ms --output-data 01000000 --yes

# Inputs by multicast, joined on the interface facing the device (a laptop with two networks)
ethernetipctl io 192.168.1.10 --config 151 --output 152 --input 100 --input-size 32 --rpi 20ms --multicast --multicast-interface eth1

# Only if the target is this device (electronic key: vendor/device type/product code/major.minor)
ethernetipctl io 192.168.1.10 --config 151 --output 152 --input 100 --input-size 32 --rpi 20ms --key 1/12/65001/2.3

# A module behind the EtherNet/IP module of a chassis, slot 3 of the backplane
ethernetipctl io 192.168.1.10 --config 151 --output 152 --input 100 --input-size 32 --rpi 20ms --route 1/3

# Counters of the Connection Manager
ethernetipctl connections 192.168.1.10
```

Watching the inputs of the simulated adapter for 350 ms:

```console
$ ethernetipctl io 127.0.0.1 --config 151 --output 152 --input 100 --input-size 32 --rpi 100ms --duration 350ms
opening an I/O connection to 127.0.0.1:44818: triad serial 40384 vendor 65535 originator 3572635941
I/O connection to 127.0.0.1:44818 open: O->T 0x1C711872, T->O 0xB46BD021, API 100ms/100ms, triad serial 40384 vendor 65535 originator 3572635941, path [class 0x04] [instance 151] [point 152] [point 100]
2027-01-02T01:44:08.746Z  #1      run   01 02 03 04 05 06 07 08 09 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32
1 sample(s) written; sent 4, received 4, dropped 0, duplicates 3; state connected
```

The I/O endpoint listens on UDP 2222 (`--io-address`); a different port is announced to the device in the Forward_Open, which not every device honours. Multicast groups are joined on the system's choice of interface (the default route's) unless `--multicast-interface` names one; an `--io-address` bound to one unicast address receives no multicast on most systems. `--key` (with `--key-compatible` for the compatibility bit) puts an electronic key first in the connection path of `io` and `forward-open`: a field at 0 is not checked. `io` takes `--route` only from the command line, as the other commands that change a device do. Routed I/O has not been tried against a chassis. Up to 1024 samples (at most 4 MiB of data as hex) wait for stdout: when stdout is slower than the device, the oldest are dropped, the summary counts them and `seq` shows the gap. `--timeout` bounds connecting and the Forward_Open, each by itself; closing the connection adds at most `--timeout` once more, and a second besides when the Forward_Open had no answer. With `--timeout 2s` and a device that answers nothing but RegisterSession, `io` ends after about 5 s. CIP cannot list another device's connections: `connections` shows its counters, and the simulated adapter logs every connection it opens and closes.

#### A device that keeps a connection: 0x0106 after a timeout

Some devices keep a connection that timed out for the originator that opened it, until that closes it or the device restarts. Every run of `io` and `forward-open` is another originator, so that the next one is refused: exit `6`, connection failure (0x01), extended 0x0106 (ownership conflict). `io` and `forward-open` close what they opened at every end that they live to see, and say so when that failed. `io` does so too when its Forward_Open had no answer: when that is answered the device should not hold the connection. Over a new session or a `--route` the close can arrive before the open, though, and then the connection stays: the error has the command line that closes it in either case. `forward-open` leaves the closing to you then. A process that was killed (SIGKILL, a power cut), or a network that was down, leaves the connection. Ctrl-C, SIGTERM and the end of the terminal or ssh session (SIGHUP) do not: the connection is closed first. Start with `nohup` what is to go on without its terminal. On Windows the end of a console does the same, but Windows gives a process about five seconds for it, whatever `--timeout` says, and none when it is ended in the Task Manager. To close it:

1. Look up its triad: the connection serial number, the originator vendor and the originator serial number. `io` prints them on stderr before it asks the device for the connection (`triad serial 40384 vendor 65535 originator 3572635941`), with `--format json` also in `connection` of the first record; `forward-open --keep` has them in its result (or give it your own, with `--connection-serial` and `--originator-serial`), and an error that may leave a connection has the whole command line. Keep the stderr of an `io` that runs unattended: nobody can ask the device for the numbers.
2. Close it, from the same computer, with the same `--route`, `--config`, `--output` and `--input`:

   ```console
   ethernetipctl forward-close 192.168.1.10 --connection-serial 40384 --originator-vendor 65535 --originator-serial 3572635941 --config 151 --output 152 --input 100 --yes
   ```

   Extended 0x0107 (connection not found) says that the device has no such connection.
3. Run `io` again.

**Be sure of the numbers.** 0x0106 also is what a device answers while another program, such as the controller of the machine, owns its outputs. `forward-close` closes the connection that the numbers name, whoever opened it: with those of somebody else, that one loses its I/O data and the outputs go to the state that the device has for it. Without the numbers, only a restart of the device frees it.

### Diagnose

```console
$ ethernetipctl diagnose 127.0.0.1
Diagnosis of 127.0.0.1:44818: 8 passed, 0 failed, 0 skipped in 3 ms
  OK      tcp-connect               0.2 ms  address=127.0.0.1:44818
  OK      register-session          0.2 ms  session=0x66417318
  OK      list-identity             0.2 ms  device_status=0x0000 product_name=ethernetipctl adapter revision=1.1 state=3 state_name=operational vendor_id=65535
  OK      list-services             0.2 ms  services=Communications
  OK      identity                  0.1 ms  product_code=1 product_name=ethernetipctl adapter serial_number=0x00000001
  OK      tcpip-interface           0.3 ms  gateway=0.0.0.0 interface_status=0x00000001 ip=127.0.0.1 mask=0.0.0.0
  OK      ethernet-link             0.5 ms  full_duplex=true link_active=true mac=00:00:00:00:00:00 speed_mbps=100
  OK      connection-manager        0.9 ms  close_format_rejects=0 close_other_rejects=0 close_requests=1 connection_timeouts=0 open_format_rejects=0 open_other_rejects=0 open_requests=1 open_resource_rejects=0
```

Exit code 0 when everything passed, 1 (findings) when a check failed or was skipped; the report is always written.

### Logix tags (Rockwell, vendor specific)

```console
ethernetipctl tag list 192.168.1.10 --route 1/0
ethernetipctl tag read 192.168.1.10 Program:Main.Counts[2] --count 5 --route 1/0
ethernetipctl tag read 192.168.1.10 'Local:1:I.Data[0]' --route 1/0   # an I/O module's tag
ethernetipctl tag write 192.168.1.10 Setpoint --type REAL --value 12.5 --route 1/0 --yes
ethernetipctl tag write 192.168.1.10 Flags.3 --type DINT --value 1 --route 1/0 --yes
ethernetipctl tag read-many 192.168.1.10 Count Speed Values[2] --route 1/0
ethernetipctl tag watch 192.168.1.10 Count Speed --route 1/0 --interval 500ms --changes
ethernetipctl tag write-many 192.168.1.10 Count=DINT:42 Speed=REAL:12.5 --route 1/0 --yes
ethernetipctl tag types 192.168.1.10 0x123 --route 1/0
ethernetipctl tag decode 192.168.1.10 Motors[1] --route 1/0 --connected
```

`tag read-many` and `tag write-many` give one outcome for each tag and exit `7` when one of them failed. They are not transactions: a refused tag does not hold back the others. A write is never sent twice; one without an answer is reported as `unknown`: read the tag and decide.

`tag watch` reads the tags you name (at most 100) at an interval of 100 ms or more and writes a record per round, or with `--changes` only what changed. It polls: a value that changes and changes back between two rounds is not seen. It ends after `--count` rounds, when the next round would begin after `--duration`, or with Ctrl-C.

Against the simulated adapter's tag database (`adapter --logix`):

```console
$ ethernetipctl tag list 127.0.0.1
Tags of controller scope at 127.0.0.1:44818: 6 (project "OTFabric")
  Count                            DINT             instance 1
  Speed                            REAL             instance 2
  Flags                            DINT             instance 3
  Values[10]                       INT              instance 4
  Name                             STRING           instance 5
  Motors[2]                        Motor            instance 6
$ ethernetipctl tag decode 127.0.0.1 Motors\[1\]
Motors[1] = Motor[1] (handle 0xBEEF) at 127.0.0.1:44818 in 0.3 ms
  Speed                REAL     0
  Count                DINT     [0 0 0 0]
  Running              BOOL     false
  Name                 STRING   ""
```

These are Rockwell Automation services, which Logix controllers (ControlLogix, CompactLogix) define, not CIP: other devices refuse them. The tool is tested against go-ethernetip's Logix tag server, not against a controller (see [What is verified](#what-is-verified)).

### EDS files

```console
ethernetipctl eds inspect adapter.eds
ethernetipctl eds validate adapter.eds        # exit 3 when the file has errors
ethernetipctl eds codegen adapter.eds --package adapter --output adapter/device.go
ethernetipctl eds generate --from-device 192.168.1.10 --assembly 100:32:Input --assembly 150:32:Output \
    --assembly 151:10:Config --connection 151:150:100:32:32:10ms --output device.eds
```

`eds generate` takes the identity from the device (or `--vendor-id`, `--product-name`, …) and the assemblies and connections from flags: CIP has no way to list a device's assemblies.

### Logix projects (L5X)

```console
# What does the project declare? Types, tags, aliases, access, exclusions, fingerprint
ethernetipctl project inspect line1.L5X

# What does it leave open? Exit 0 resolved, 1 unresolved, 3 not a valid file
ethernetipctl project validate line1.L5X --accept type-not-described=TIMER

# Does another export declare the same? Exit 0 only when compatible
ethernetipctl project compare released.L5X line1.L5X

# Does the controller have what the project declares? It is only read
ethernetipctl project compare released.L5X --controller 192.168.1.10 --route 1/0 \
    --accept constant,member-access,type-not-described=TIMER --format json

# Go code for two tags and the types they need
ethernetipctl generate go --project line1.L5X --tag LineSpeed --tag Program:Main.Step \
    --package line1 --output line1/tags.go
```

L5X is the XML that Studio 5000 Logix Designer exports; ACD files are not read. A comparison is **compatible**, **incompatible** (a difference is certain), **indeterminate** (it cannot be verified) or **excluded** (safety parts). Everything but compatible exits `1`. A controller does not tell which tags are constants, what an alias stands for or the access of a member, so a comparison with one is indeterminate unless `--accept` names what you answer for; that is an assumption, which the report shows as such. Give a name with the code where you can (`type-not-described=TIMER`): the code alone covers every declaration, a type that is missing by mistake included. A name covers all that have it, and a data type and a tag can share one.

The generated code can write a tag only when the project declares Read/Write for all of it and says that it is no constant, and the controller agrees at run time. An alias is only read. See `ethernetipctl generate go --help` for the rules and go-ethernetip's [L5X guide](https://github.com/otfabric/go-ethernetip/blob/main/docs/L5X.md) for the background.

### Snapshots of Logix tags

```console
# Save the values and types of the tags you name. An existing file needs --force
ethernetipctl snapshot take 192.168.1.10 LineSpeed Pump Program:Main.Step --route 1/0 --output before.json

# What is in it?
ethernetipctl snapshot inspect before.json

# What is different now? Exit 0 only when every tag is equal, 1 otherwise
ethernetipctl snapshot compare before.json --controller 192.168.1.10 --route 1/0

# Only the types count for the exit code: values change while a process runs
ethernetipctl snapshot compare before.json after.json --schema-only
```

Values keep every bit: 64-bit integers, NaN and infinity, arrays and nested structures. A tag, or a member, that cannot be read has the reason in its place, and `snapshot take` then exits `7`. When the tags of the controller change during the reading there is no file.

The comparison answers two questions, each by itself: do the types agree, and do the values? It tells changed, incompatible, missing, added, unreadable and indeterminate tags apart. The identity of the device and the fingerprint of the project are shown beside that and decide nothing: equal values do not show that it is the same controller or the same project.

A snapshot is not of one instant and is no backup, and nothing writes one back to a controller. The format is in go-ethernetip's [snapshot guide](https://github.com/otfabric/go-ethernetip/blob/main/docs/SNAPSHOT.md).

---

## Simulate an adapter

```console
# Default adapter: identity, assemblies 100/150/151/152/153, outputs echoed to inputs
ethernetipctl adapter --echo

# On localhost, with an emulated Logix tag database, events as JSON Lines
ethernetipctl adapter --listen 127.0.0.1 --logix --format json

# From a model
ethernetipctl adapter --config adapter.yaml --duration 10m

# I/O connections that time out after more than 2 minutes, or produce more than 10000 datagrams a second for one host
ethernetipctl adapter --echo --max-io-timeout 30m --max-io-production 100000

# A Logix project as a simulated controller, for this computer only; --check first
ethernetipctl adapter --project line.L5X --allow-client 127.0.0.1 --check
ethernetipctl adapter --project line.L5X --allow-client 127.0.0.1 --scenario scenario.yaml
```

The adapter answers sessions, ListIdentity (TCP and UDP), explicit messages (unconnected, routed to slot 0, Class 3), Forward_Open and Forward_Close, and exchanges I/O data on its assemblies. Every event (connections, assembly and tag writes, resets, and with `--requests` every request) is written to stdout. Up to 1024 events wait for stdout; while stdout does not keep up the adapter goes on serving, and a `dropped` event counts the events left out. The model (identity, assemblies with initial data, echo pairs, Logix templates and tags) is described in [docs/adapter-config.md](docs/adapter-config.md); [testdata/adapter.yaml](testdata/adapter.yaml) is an example.

With `--project` the adapter has the tags, data types, access and values of an L5X file. It is a simulation: no logic runs, the layout of its structures is calculated from published examples and recordings, and what has no evidence is left out and listed by `--check`. That a client works with it does not show that it works with a controller. A scenario file sets values at given times and makes requests fail, to see what a client does then. See [docs/adapter-config.md](docs/adapter-config.md#a-logix-project).

The container image `ghcr.io/otfabric/ethernetipctl` (linux/amd64 and linux/arm64) has the same tool for test environments: [In a container](docs/adapter-config.md#in-a-container).

---

## Safety

- **Writes need explicit intent.** `write`, `reset`, `assembly write`, `tag write`, `tag write-many`, `forward-close`, `io` with output data (`--output-size` above 0), and `forward-open` and `io` with `--config-data` do nothing without `--yes`: they validate the invocation, open no connection, send nothing and exit `2` (`confirmation_required`). `--yes` has no environment variable on purpose.
- **No scanning.** `discover` sends one ListIdentity datagram to the one address you give (a broadcast address reaches one segment); every other command talks to one device. Prefixes, ranges, lists and wildcards are refused.
- **A change goes where the command line says.** `write`, `reset`, `assembly write`, `tag write`, `tag write-many`, `forward-open`, `forward-close` and `io` take a route only from `--route`. With `ETHERNETIPCTL_ROUTE` set and no `--route` they are refused before a connection (exit 3): give `--route 1/0`, or `--route=` for the host itself. `ETHERNETIPCTL_PORT` does apply to them: it is the port of a host that names none.
- **`--config-data` writes the configuration assembly.** `forward-open` and `io` send it in the connection path, and the device takes it as its configuration when it accepts the connection: hence `--yes`.
- **Requests are never repeated (but for the Forward_Close of a connection of `io`), and an error says what became of the change.** Its `outcome` is `not_sent`, `refused`, `unknown` or `written` ([docs/json-output.md](docs/json-output.md#outcome-of-a-change)), and the text says the same. When the connection is lost or no answer comes (exit 4 or 5), the change may have been carried out: read back before you write again.
- **I/O connections write outputs.** An exclusive-owner connection sends output data at every RPI: `--output-data` (zeros without it) from the first datagram on, in idle mode from the first datagram with `--idle`. Use an input-only connection (`--output` the heartbeat point, `--output-size 0`) to watch inputs without writing anything.
- **The adapter listens on loopback by default.** It accepts every client, write, I/O connection and Reset: `--listen 0.0.0.0` (or one interface address) serves the network, on a network you trust. With `--project` it lets in only the clients that `--allow-client` names, unless `--allow-any-client` says otherwise. That compares addresses: it is no authentication, and address translation hides who the client is.

See [SECURITY.md](SECURITY.md) for the details.

---

## JSON output and exit codes

Every command writes `--format json`: one indented document, or JSON Lines for the streams (`io`, `adapter`). A fatal error is one object:

```json
{
  "error": {
    "kind": "refused",
    "code": "attribute_not_supported",
    "message": "the target refused the request: Get_Attribute_Single @1/1/99: attribute not supported (0x14)",
    "cip_status": 20
  }
}
```

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | Findings, after the report: `diagnose` with a failed or skipped check, `adapter --check` with a finding, `project compare` that is not compatible, `project validate` with an unresolved declaration, `snapshot compare` with a tag that is not equal |
| 2 | Usage: unknown command or flag, missing argument, a change without `--yes` (`confirmation_required`) |
| 3 | Invalid input (nothing sent, or only reads for a snapshot above its limits), `eds validate` of a file with errors, a file that is no valid L5X or no snapshot |
| 4 | Transport: connection refused or lost, cannot listen |
| 5 | Timeout: no answer, or an I/O connection timed out |
| 6 | Refused by the target (CIP status) or protocol error |
| 7 | Partial: `tag read-many`, `tag write-many`, `tag watch` or `snapshot take` with a tag that failed |
| 8 | Unsupported by the peer |
| 10 | Output or internal error |
| 130 | Interrupted before a result, or while it was written |

See [docs/json-output.md](docs/json-output.md) (field conventions, a stable contract) and [docs/exitcodes.md](docs/exitcodes.md) (every kind and code).

---

## Environment variable configuration

| Variable | Flag |
|---|---|
| `ETHERNETIPCTL_FORMAT` (`ETHERNETIPCTL_OUTPUT_FORMAT` stays accepted) | `--format` |
| `ETHERNETIPCTL_TIMEOUT` | `--timeout` |
| `ETHERNETIPCTL_PORT` | `--port`; a command that changes a device tells of it on stderr when it is not 44818 |
| `ETHERNETIPCTL_ROUTE` | `--route` of the reading commands (not of `write`, `reset`, `assembly write`, `tag write`, `tag write-many`, `forward-open`, `forward-close`, `io`) |
| `ETHERNETIPCTL_CONNECTED` | `--connected` |
| `ETHERNETIPCTL_TYPE` | `read --type` |
| `ETHERNETIPCTL_DISCOVER_ADDRESS` | `discover --address` |
| `ETHERNETIPCTL_IO_ADDRESS` | `io --io-address`, `adapter --io-address` |
| `ETHERNETIPCTL_ADAPTER_CONFIG` | `adapter --config` |
| `ETHERNETIPCTL_LISTEN` | `adapter --listen`; an address that is not loopback is told of on stderr |
| `ETHERNETIPCTL_ADAPTER_PROJECT` | `adapter --project` |
| `ETHERNETIPCTL_ADAPTER_SCENARIO` | `adapter --scenario` |

A flag on the command line wins over its variable. A command that changes the device takes its route only from `--route`: with `ETHERNETIPCTL_ROUTE` set and no `--route` it is refused (exit 3) until `--route` says which: `--route 1/0`, or `--route=` for the host itself. A malformed value (`ETHERNETIPCTL_PORT=banana`) is an error (exit 3) before anything runs.

---

## Project structure

How a command flows from flags to exit code, and which goroutines run: [ARCHITECTURE.md](ARCHITECTURE.md). What the tool does not do, and its bounds: [LIMITATIONS.md](LIMITATIONS.md).

```
main.go                Entry point, build metadata
cmd/                   Root command, version, completion, Run (the testable entry point)
cmd/device/            Commands on one device: discover, identify, status, services, interfaces,
                       read, write, objects, object, reset, session, forward-open, forward-close,
                       connections, io, assembly, diagnose
cmd/tag/               Rockwell Logix tag commands
cmd/eds/               EDS commands
cmd/project/           Logix projects: inspect, validate, compare
cmd/snapshot/          Snapshots of tags: take, inspect, compare
cmd/generate/          Go code from a Logix project
cmd/adapter/           The simulated adapter
internal/eip/          What the commands do with go-ethernetip, and error classification
internal/adapter/      The adapter model and server
internal/config/       Configuration types, flag and environment binding, host parsing
internal/format/       Output formatting (text, JSON, table, streaming)
internal/types/        Output data models
internal/number/       The one reading of a number: decimal or 0x hex
internal/runner/       Command wiring, formatted and streaming runs, fatal rendering
internal/errs/         Typed errors, stable codes, exit-code mapping
internal/cli/          Shared Cobra helpers
docs/                  Exit codes, JSON output contract, adapter model reference, guides
interop/               Tests with clients of other authors and the published image (Docker)
testdata/              EDS and L5X files, snapshots and the example adapter model
```

## Development

```console
make check      # format, lint, vet, 32-bit typecheck, vulnerability scan, tests with and without the race detector, coverage gate
make test       # tests with the race detector
make coverage   # whole-module coverage; fails below 90%
make build      # bin/ethernetipctl (runs make check first)
make build-all  # release binaries for every platform into release/
```

The tests need no hardware: they start go-ethernetip servers (and Logix tag servers) on loopback and run the command tree through `cmd.Run`. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Version history

See [RELEASE.md](RELEASE.md).

## Contributing

Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). Report security issues privately: see [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
