# Compare a running controller with a project

Does the controller still have the tags and types of the released project? The comparison reads the tag list and the types of the controller, and writes nothing. Preparation: [README.md](README.md).

## 1. A controller to try it with

A simulated one takes the place of yours. With a real controller, leave this step out, and add `--route 1/0` below when its processor is in slot 0 behind an Ethernet module.

```bash
docker run -d --name plc -p 127.0.0.1:44818:44818 -v "$PWD:/work:ro" \
  ghcr.io/otfabric/ethernetipctl:0.16.0 \
  adapter --project plant.L5X --listen 0.0.0.0 --allow-any-client --format json
until docker logs plc | grep -q '"listening"'; do sleep 0.2; done
```

## 2. Compare

```bash
ethernetipctl project compare plant.L5X --controller 127.0.0.1 || echo "exit code $?"
```

```text
INDETERMINATE: the controller 127.0.0.1:44818 against plant.L5X
  0 incompatible, 6 indeterminate, 2 compatible, 0 excluded, 0 additional
  indeterminate  member-access      a controller does not tell the external access of a member
  indeterminate  constant           a controller does not tell whether a tag is a constant; the project says no
exit code 1
```

Nothing differs, and the answer is still not yes: a controller does not tell which tags are constants, nor the access of a member. Those are the two things that you have to answer for, by another way than this one. Say so, and the exit code can be 0:

```bash
ethernetipctl project compare plant.L5X --controller 127.0.0.1 --accept constant,member-access
```

```text
  accepted by the caller, not verified: constant, member-access; the exit code is that of "compatible"
```

`--accept` covers what cannot be verified, never a difference that is certain. Name what it is for where you can: `--accept constant=MaxSpeed`.

## 3. See a difference

Another version of the project is downloaded: a member has another type, and a tag is gone.

```bash
docker rm -f plc
sed 's/Name="High" DataType="REAL" Dimension/Name="High" DataType="DINT" Dimension/; s/Name="High" DataType="REAL" Radix="Float" Value="12.5"/Name="High" DataType="DINT" Radix="Decimal" Value="12"/; s/Tag Name="MaxSpeed"/Tag Name="TopSpeed"/' plant.L5X > other.L5X
docker run -d --name plc -p 127.0.0.1:44818:44818 -v "$PWD:/work:ro" \
  ghcr.io/otfabric/ethernetipctl:0.16.0 \
  adapter --project other.L5X --listen 0.0.0.0 --allow-any-client --format json
until docker logs plc | grep -q '"listening"'; do sleep 0.2; done
ethernetipctl project compare plant.L5X --controller 127.0.0.1 --accept constant,member-access || echo "exit code $?"
docker rm -f plc
```

```text
INCOMPATIBLE: the controller 127.0.0.1:44818 against plant.L5X
incompatible   type Limits
  incompatible   members            the member High: the type is REAL, and DINT in the controller
incompatible   type Pump
incompatible   tag MaxSpeed
  incompatible   missing            the controller does not list the tag
incompatible   tag Pump1
additional     tag TopSpeed
exit code 1
```

## 4. Compare two exports

With an export of what the controller runs there is more to compare, constants and the access of members too:

```bash
ethernetipctl project compare plant.L5X plant.L5X
ethernetipctl project compare plant.L5X other.L5X || echo "exit code $?"
```

```text
COMPATIBLE: plant.L5X against plant.L5X
INCOMPATIBLE: other.L5X against plant.L5X
exit code 1
```

## In a script

| Exit code | |
|---|---|
| 0 | Compatible, with what `--accept` names left out of the question |
| 1 | Anything else: read `outcome` in the output of `--format json` |
| 3 | A file or an argument is not valid |
| 4, 5, 6 | The controller was not reached, did not answer, or refused; 6 also when its tags changed meanwhile |

## What the answer does not say

- **Not which project the controller runs.** Compatible means that it has the declared tags with the declared types. The logic can be another.
- **Nothing about values.**
- **A tag without external access looks like one that is missing.**
- **It is of one moment.** A download afterwards changes everything.
