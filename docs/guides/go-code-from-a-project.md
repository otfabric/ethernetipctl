# Go code from a Logix project

From an L5X project to a Go program that reads and writes its tags with their types, and that notices when the controller does not have what the project declares. Preparation: [README.md](README.md). You need Go 1.26 or later.

## 1. Check the project

```bash
ethernetipctl project validate plant.L5X
```

```text
plant.L5X: valid, whole project, resolved
```

Exit code 1 says that something in the file is open, such as a predefined type (`TIMER`), which an L5X file does not describe; 3 that the file is not valid.

## 2. Generate

```bash
go mod init example.com/line
mkdir -p plant
ethernetipctl generate go --project plant.L5X --package plant --output plant/plant.go
grep '^func Bind' plant/plant.go
```

```text
func BindLineSpeed(ctx context.Context, c *logix.Client) (*logix.Binding[int32], error) {
func BindMaxSpeed(ctx context.Context, c *logix.Client) (*logix.ReadBinding[int32], error) {
func BindPump1(ctx context.Context, c *logix.Client) (*logix.Binding[Pump], error) {
func BindMain_Step(ctx context.Context, c *logix.Client) (*logix.Binding[int32], error) {
```

`MaxSpeed` is a constant in the project, so its binding has no method to write. `--tag` limits the code to the tags that you name, and what they need. The comments in the file say why a tag has no binding, or none that writes.

## 3. Use it

```bash
cat > main.go <<'GO'
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/otfabric/go-ethernetip/client"
	"github.com/otfabric/go-ethernetip/logix"

	"example.com/line/plant"
)

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(address string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := client.Dial(ctx, address)
	if err != nil {
		return err
	}
	defer c.Close()
	// WithExternalAccess has the controller tell which tags may be written.
	lc, err := logix.New(c, logix.WithExternalAccess())
	if err != nil {
		return err
	}

	pump, err := plant.BindPump1(ctx, lc) // compares the types with the controller
	if err != nil {
		return err
	}
	p, err := pump.Read(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("speed %d, running %t, limits %g to %g\n", p.Speed, p.Running, p.Limit.Low, p.Limit.High)

	speed, err := plant.BindLineSpeed(ctx, lc)
	if err != nil {
		return err
	}
	if err := speed.Write(ctx, 650); err != nil {
		return err
	}
	fmt.Println("line speed set")
	return nil
}
GO
go get github.com/otfabric/go-ethernetip@v0.28.0
go vet ./...
```

A processor in slot 0 behind an Ethernet module needs a route: `route, err := cip.ParseRoute("1/0")`, and `client.Dial(ctx, address, client.WithRoute(route))`.

## 4. Run it against the project

```bash
docker run -d --name plc -p 127.0.0.1:44818:44818 -v "$PWD:/work:ro" \
  ghcr.io/otfabric/ethernetipctl:0.19.0 \
  adapter --project plant.L5X --listen 0.0.0.0 --allow-any-client --format json
until docker logs plc | grep -q '"listening"'; do sleep 0.2; done
go run . 127.0.0.1
ethernetipctl tag read 127.0.0.1 LineSpeed
docker rm -f plc
```

```text
speed 1450, running true, limits 0.5 to 12.5
line speed set
LineSpeed = DINT[1]
  [0] 650
```

## 5. See it refuse another project

Somebody makes the speed of a pump a REAL, and downloads that. The old program must not read the four octets as an integer:

```bash
sed 's/Name="Speed" DataType="DINT" Dimension/Name="Speed" DataType="REAL" Dimension/; s/Name="Speed" DataType="DINT" Radix="Decimal" Value="1450"/Name="Speed" DataType="REAL" Radix="Float" Value="1450.0"/' plant.L5X > changed.L5X
docker run -d --name plc -p 127.0.0.1:44818:44818 -v "$PWD:/work:ro" \
  ghcr.io/otfabric/ethernetipctl:0.19.0 \
  adapter --project changed.L5X --listen 0.0.0.0 --allow-any-client --format json
until docker logs plc | grep -q '"listening"'; do sleep 0.2; done
go run . 127.0.0.1 || echo "refused"
docker rm -f plc
```

```text
Pump1.Speed: Go type int32, controller type REAL
refused
```

Nothing was read or written. The remedy is to generate again from the new project; the compiler then shows every place that used the old type:

```bash
ethernetipctl generate go --project changed.L5X --package plant --output plant/plant.go --force
grep 'Speed .*float32' plant/plant.go
```

```text
	Speed   float32 `logix:"Speed"`
```

## What the code checks, and what not

- A binding compares the types with the controller when it is made, and ends when the controller reports a change of its tags. After that, bind again.
- It writes only what the project **and** the controller allow.
- `plant.Fingerprint` is that of the project file. It does not show which project a controller runs.
- A write without an answer has an unknown outcome (`logix.ErrOutcomeUnknown`), and is not sent again.

The rules in full: go-ethernetip's [L5X guide](https://github.com/otfabric/go-ethernetip/blob/main/docs/L5X.md#go-code) and [what a binding guarantees](https://github.com/otfabric/go-ethernetip/blob/main/docs/LOGIX.md#what-a-binding-guarantees).
