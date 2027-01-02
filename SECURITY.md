# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in `ethernetipctl`, please report it responsibly.

**Do not open a public GitHub issue for security vulnerabilities.**

Instead, please email **security@otfabric.io**, or open a private advisory on GitHub (the [Security](https://github.com/otfabric/ethernetipctl/security) tab → **Advisories** → **Report a vulnerability**), with:

- A description of the vulnerability
- Steps to reproduce the issue
- The affected version(s) (`ethernetipctl version` output)
- Any potential impact you've identified

We will acknowledge your report within 48 hours and aim to provide a fix or mitigation within 7 days for critical issues.

## Supported Versions

| Version | Supported |
|---------|-----------|
| Latest release | Yes |
| Older releases | No |

## Security Considerations

### EtherNet/IP Has No Built-In Security

EtherNet/IP and CIP as most devices implement them carry no authentication and no encryption: anyone who can reach port 44818 of a device can read it, write its attributes, open I/O connections and reset it, and anyone on the path can read or alter the traffic. `ethernetipctl` does not change that. (go-ethernetip can carry EtherNet/IP over TLS on TCP port 2221; no command of `ethernetipctl` uses it. TLS alone is not CIP Security, which neither of them supports.)

- **Use it only on devices and networks you own or are authorized to test**
- **Keep control networks isolated and trusted**; never expose ports 44818 and 2222 to the Internet

### Commands That Change a Device

These need `--yes`. Without it they validate the invocation, open no connection, send nothing and exit 2 (`confirmation_required`). `--yes` cannot be set from the environment, so that a variable left in a shell cannot turn a read into a write.

- **`write`** sets an attribute. Attributes of the TCP/IP Interface object change the device's IP configuration (and can make it unreachable); attributes of application objects change what the device does
- **`assembly write`** writes assembly data: on an output assembly, the device's outputs
- **`reset`** restarts the device; `--type 1` also returns it to its factory defaults, its IP configuration included
- **`tag write-many`** does the same for several tags, each with its own outcome: some may be written and others refused. It never sends a write twice, and reports one without an answer as `unknown`.
- **`tag write`** changes a Logix controller's data, which its program acts on; a bit name (`Flags.3`) changes one bit with Read-Modify-Write
- **`io` with output data** (`--output-size` above 0) sends output data at every RPI, from the first packet on: `--output-data`, or zeros without it, in run mode unless `--idle`. It ends with a Forward_Close, also when nobody reads its output any more; what the device does with its outputs then is the device's choice. On real equipment this drives outputs. Watch inputs with an input-only connection instead (`--output` the heartbeat point, `--output-size 0`), which writes nothing
- **`forward-close`** closes a connection of the host it runs on, which may be one that another program uses. What the device does with the outputs of that connection is the device's choice
- **`forward-open` and `io` with `--config-data`** send the data in the connection path, and the device writes it to its configuration assembly (`--config`) when it accepts the connection. Without `--config-data` nothing is written to the configuration assembly

These commands, and `forward-open` without `--config-data`, take a route only from `--route`, never from `ETHERNETIPCTL_ROUTE`, so that a route left in a shell cannot send a change to another device. With the variable set and no `--route` they are refused before a connection: a change does not reach the host itself either, where the device behind it may have been meant. `--route=` is the choice of the host itself. The reading commands go on taking the variable.

Requests are never repeated, but for the Forward_Close with which `io` closes its own connection. An error of these commands says whether the change was not sent, was refused, or was sent without a usable answer (a timeout, a lost connection, an interrupt), in its text and as [`outcome`](docs/json-output.md#outcome-of-a-change). In the last case it may have been carried out: read back before writing again.

### Commands That Are Read-Only but Not Invisible

- **`forward-open`** without `--config-data` opens a connection (and closes it again unless `--keep`). An exclusive-owner connection to an output assembly takes ownership of it while open: a PLC that owns it gets its own Forward_Open refused, or the device refuses yours (0x0106 ownership conflict). With `--keep` the connection stays until the device times it out or `forward-close --yes` closes it
- **`io`** without output data and without `--config-data` opens an input-only or listen-only connection, which counts against the device's connection limit
- **`session --hold`** keeps a session, and with `--connected` a Class 3 connection, for as long as asked
- **`discover`** sends one ListIdentity datagram. To a broadcast address it reaches every device of the segment, and each answers. It never scans: prefixes, ranges and lists are refused everywhere
- Every command opens a TCP session, which a device may log or count

### Running the Adapter

- `adapter` listens on **127.0.0.1** (loopback) by default, and accepts **any client** that reaches it. `--listen 0.0.0.0` serves every interface, an interface address one network: do that only on a network you trust, or behind a host firewall. Before v0.12.0 the default was every interface
- With `--project` the adapter lets in only the clients that `--allow-client` names, an address or a network, and does not start without a name. All others lose their TCP connection before a request is read (event `client-refused`) and get no answer to ListIdentity over UDP. `--allow-any-client` turns this off; neither flag has an environment variable. An address is no authentication: anyone who can use it on the network is let in, and behind address translation several computers share one
- A scenario file is read once, before the adapter listens. No client can set a fault or change the scenario
- The adapter accepts every write, I/O connection and Reset it is sent; Reset does nothing but log an event
- An L5X file and a scenario file are read with the permissions of the user running the adapter, within the bounds in [LIMITATIONS.md](LIMITATIONS.md#bounds)
- A model file is read with the permissions of the user running the adapter. A model holds at most 4096 assemblies, 4096 tags and 4096 templates, and 64 MiB of assembly and tag data together; a larger one is refused (exit 3) before anything is built
- Up to 1024 events wait for stdout. While stdout does not keep up, the adapter goes on serving, the events beyond those are left out, and a `dropped` event counts them

### Output

- Command output and adapter event logs contain process data, addresses and identities, which may be sensitive operational data. Be careful when storing or sharing them
- What a device sends and what a file holds (names, product names, string values) is written with the characters that do not print escaped, in results, in errors and in the causes of `--debug`: as `\x1b` or `\u202e` in text and tables, as `\u001b` or `\u202e` in JSON, whose strings keep their value. A file that a command generates (EDS, Go source, a snapshot) is not changed
- `io` keeps up to 1024 samples (4 MiB of data as hex) waiting for stdout; when stdout is slower, the oldest are dropped and the summary counts them
- `--debug` prints go-ethernetip's protocol log to stderr

### Privileges

`ethernetipctl` needs no elevated privileges. The adapter on port 44818 and the I/O endpoint on UDP 2222 work as a normal user (ports above 1024). `discover` to a broadcast address needs the network to allow broadcasts, not root.

### Verifying Downloads

Release archives are published with SHA-256 checksums. The installer in the [Install section](README.md#install) verifies the checksum before it installs anything.
