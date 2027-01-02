# Guides

Each guide is a complete run, with one small project, [`plant.L5X`](plant.L5X). They need Docker; the commands are for `bash` on Linux and macOS.

1. [Test a PLC client without a controller](test-a-client.md)
2. [Go code from a Logix project](go-code-from-a-project.md)
3. [Compare a running controller with a project](compare-a-controller.md)

They were run with the tool of this checkout, the image `ghcr.io/otfabric/ethernetipctl:0.19.0` and go-ethernetip v0.28.0, and the interop suite runs their commands against that image in every pull request that changes code or a guide (`TestGuides`, [TESTING.md](../../TESTING.md)). The controller in them is simulated. That a client works with it does not show that it works with a real one.

To follow one, install the tool and take the project:

```console
$ curl -fsSL https://get.otfabric.io/ethernetipctl | sh
$ mkdir plant && cd plant
$ curl -fsSLO https://raw.githubusercontent.com/otfabric/ethernetipctl/main/docs/guides/plant.L5X
```

Your own project goes in its place: export it from Studio 5000 Logix Designer as L5X (**File > Save As**, type L5X). An ACD file is not read.
