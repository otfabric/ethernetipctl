# Test a PLC client without a controller

You have a program that reads and writes tags of a Logix controller, and want to test it on a laptop or in CI. The project of the controller, exported as L5X, becomes a simulated controller with the same tags, types, access and start values. Preparation: [README.md](README.md).

## 1. Look at what is simulated

```bash
docker run --rm -v "$PWD:/work:ro" ghcr.io/otfabric/ethernetipctl:0.16.0 \
  adapter --project plant.L5X --allow-any-client --check
```

```text
plant.L5X: whole project, ready: 4 tag(s) served, 0 left out, 0 note(s)
```

A tag of a type that cannot be simulated is left out and listed, and the exit code is then 1. No logic runs: a value stays until a client or a scenario changes it.

## 2. Start it

```bash
docker run -d --name plc -p 127.0.0.1:44818:44818 -v "$PWD:/work:ro" \
  ghcr.io/otfabric/ethernetipctl:0.16.0 \
  adapter --project plant.L5X --listen 0.0.0.0 --allow-any-client --format json
until docker logs plc | grep -q '"listening"'; do sleep 0.2; done
ethernetipctl tag read-many 127.0.0.1 LineSpeed Pump1.Speed Program:Main.Step
```

```text
  LineSpeed                read     DINT     600
  Pump1.Speed              read     DINT     1450
  Program:Main.Step        read     DINT     3
```

`--allow-any-client` lets in whoever reaches the port, which is published on this computer only. [In a container](../adapter-config.md#in-a-container) shows how to name the clients instead.

## 3. Point your client at it

The address is `127.0.0.1`, port 44818; a path or slot is that of the processor, slot 0. Ten client libraries of other authors are tested with this simulator, pycomm3, pylogix and libplctag among them ([TESTING.md](../../TESTING.md#independent-clients-and-the-simulated-controller)).

Here `ethernetipctl` stands for your client. It writes a tag, and is refused where the project does not allow a write, `MaxSpeed` being a constant:

```bash
ethernetipctl tag write 127.0.0.1 LineSpeed --type DINT --value 750 --yes
ethernetipctl tag write-many 127.0.0.1 LineSpeed=DINT:800 MaxSpeed=DINT:9999 --yes || echo "exit code $?"
```

```text
Wrote LineSpeed = DINT[1] {750}
  LineSpeed                written  DINT[1] {800}
  MaxSpeed                 refused  DINT[1] {9999}
exit code 7
```

The simulator writes an event for each write that it did or refused. A test can look at them, and does not have to believe its client:

```bash
docker logs plc | grep -c '"event":"tag-write"'
docker rm -f plc
```

```text
2
```

## 4. Test what goes wrong

An answer that is lost after the controller did a write is hard to cause with a real one. A scenario does it, and changes a value by itself after two seconds:

```bash
cat > trouble.yaml <<'YAML'
steps:
  - at: 2s
    set:
      - {tag: Pump1.Speed, type: DINT, value: "900"}
faults:
  - {kind: lost-answer, tag: LineSpeed, writes: true, times: 1}
YAML
docker run -d --name plc -p 127.0.0.1:44818:44818 -v "$PWD:/work:ro" \
  ghcr.io/otfabric/ethernetipctl:0.16.0 \
  adapter --project plant.L5X --scenario trouble.yaml --listen 0.0.0.0 --allow-any-client --format json
until docker logs plc | grep -q '"listening"'; do sleep 0.2; done
ethernetipctl tag write-many 127.0.0.1 LineSpeed=DINT:5 --yes --timeout 2s || echo "exit code $?"
docker logs plc | grep -c '"event":"tag-write"'
ethernetipctl tag read 127.0.0.1 LineSpeed
```

```text
  LineSpeed                unknown  DINT[1] {5}
exit code 7
1
LineSpeed = DINT[1]
  [0] 5
```

The write was done once, and the client could not know. A client that reports success here, or writes again, does a pulse or an increment twice. That is what this test is for: `write-many` says `unknown`, and leaves the decision to you.

```bash
until ethernetipctl tag read 127.0.0.1 Pump1.Speed | grep 900; do sleep 0.5; done
docker rm -f plc
```

```text
  [0] 900
```

## In CI

The commands are the same: a job with Docker starts the container, waits for `listening`, runs your tests with the address, and removes the container. Pin the image by the version, or by its digest. Every start has the start values of the project again, so tests do not depend on each other.

## What this does not test

Timing, the number of connections a controller has, its logic, its modules, and any detail in which a real controller differs. The layout of structures is calculated from published rules ([limits](../../LIMITATIONS.md#logix-projects)).
