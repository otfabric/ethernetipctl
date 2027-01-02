//go:build interop

// SPDX-License-Identifier: MIT

// Package interop runs the container image of ethernetipctl as a simulated Logix
// controller, made of a project, against independent clients: the images of
// otfabric/ethernetip-interop, each with the client library of another author, on a Docker
// network of their own. It shows that these clients work with the simulated controller. It
// does not show that the simulated controller behaves as a real one.
//
// The image is built from this checkout, or named by ETHERNETIPCTL_INTEROP_IMAGE.
// ETHERNETIPCTL_INTEROP_CLIENTS restricts the run to some clients, comma-separated.
package interop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/otfabric/go-ethernetip/client"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/interop/testdata/plant"
)

// peer is an independent client, of ethernetip-interop v0.12.0, by the digest of its
// multi-arch index.
type peer struct {
	name, digest string
	// noList and noWrite say why the client has no tag list or no write of an element.
	noList, noWrite string
	// resends says why a write whose answer is lost is done again: a known difference of
	// the client, checked as such.
	resends string
}

var peers = []peer{
	{name: "pycomm3", digest: "sha256:963a494d2bffe4615c623f07d312880c6a9d56029e9ee9442414b09a882101aa"},
	{name: "libplctag", digest: "sha256:31ea8df30b4f908a1e5c15070a6d2f85876bd0ea944b33839452f085052ce42e",
		resends: "libplctag 2.7.4 puts a request without an answer back in its queue after 2 s and sends it again over a new connection (session.c, exchange_step and requeue_batch)"},
	{name: "gologix", digest: "sha256:186db2d82fcefe49980a1f1555ad01bf17f3995386f4b71803ee2543ba1a2d97"},
	{name: "pylogix", digest: "sha256:6746f93df268e675d18aebaecc6b8c3865af39037b3098fcddd6aebff5ef3191"},
	{name: "eiprs", digest: "sha256:55d183c0f91c9406f0edaaf1b0ea3e70bdab503737e703ff9d17c311cf79a2f8"},
	{name: "nodeeip", digest: "sha256:9b7330d84e77c9e66a05b8685caf8de20735b5a6917a1e27b55cc9d395fa262f"},
	{name: "cbsigma", digest: "sha256:e2e7f7b5e0951b1677908c598d9dd8a47dcc08f9c71b9d92d40f068543a5bd93"},
	{name: "cpppo", digest: "sha256:08107f3f1c6c229bf521f055de1c7289e162bb66ba46b97bc8061013d9b6a1c4", noList: "cpppo reads no tag list"},
	{name: "etherip", digest: "sha256:dc6178ddecb1735accaba7bc09c250762ceba6c530b3d9e83f67e446be9e290e", noList: "etherip reads no tag list"},
	{name: "lokieip", digest: "sha256:3a9d4727a8a91627063750c5b4719cb4a94e877cdd17860fe2670d3f2a0b0bff", noWrite: "the client image has no write operation"},
}

func (p peer) image() string { return "ghcr.io/otfabric/ethernetip-interop-" + p.name + "@" + p.digest }

const label = "ethernetipctl-interop.run=1"

var (
	image   = os.Getenv("ETHERNETIPCTL_INTEROP_IMAGE")
	network string
	subnet  string // of the network, "172.19.0.0/16"
	started atomic.Int32
)

func TestMain(m *testing.M) {
	code, err := setup(m)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "interop:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func setup(m *testing.M) (int, error) {
	if only := os.Getenv("ETHERNETIPCTL_INTEROP_CLIENTS"); only != "" {
		names := strings.Split(only, ",")
		peers = slices.DeleteFunc(peers, func(p peer) bool { return !slices.Contains(names, p.name) })
		if len(peers) != len(names) {
			return 0, fmt.Errorf("ETHERNETIPCTL_INTEROP_CLIENTS=%s: an unknown client", only)
		}
	}
	if image == "" {
		image = "ethernetipctl:interop"
		if _, err := docker("build", "-q", "-f", "../packaging/Dockerfile", "-t", image, ".."); err != nil {
			return 0, err
		}
	}
	network = fmt.Sprintf("ethernetipctl-interop-%d", time.Now().UnixNano())
	// Docker gives a container the address asked for (--ip) only on a network with a subnet
	// of the user's: the one Docker picks is asked for by name the second time.
	if _, err := docker("network", "create", "--label", label, network); err != nil {
		return 0, err
	}
	out, err := docker("network", "inspect", "-f", "{{(index .IPAM.Config 0).Subnet}}", network)
	if err != nil {
		return 0, err
	}
	subnet = strings.TrimSpace(out)
	if _, err := docker("network", "rm", network); err != nil {
		return 0, err
	}
	if _, err := docker("network", "create", "--label", label, "--subnet", subnet, network); err != nil {
		return 0, err
	}
	defer func() { _, _ = docker("network", "rm", network) }()
	return m.Run(), nil
}

func docker(args ...string) (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.Command("docker", args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// controller is a simulated controller in a container.
type controller struct{ name, ip string }

// start serves the project, with the arguments added, and waits until it listens.
func start(t *testing.T, args ...string) *controller {
	t.Helper()
	return startWith(t, nil, args...)
}

// startWith is start with options for docker run.
func startWith(t *testing.T, options []string, args ...string) *controller {
	t.Helper()
	return serve(t, image, "plant.L5X", options, args...)
}

// serve serves a project of testdata with an image.
func serve(t *testing.T, image, project string, options []string, args ...string) *controller {
	t.Helper()
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	c := &controller{name: fmt.Sprintf("%s-%d", network, started.Add(1))}
	run := append([]string{"run", "-d", "--name", c.name, "--network", network, "--label", label, "--read-only", "--cap-drop", "ALL", "-v", dir + ":/work:ro"}, options...)
	run = append(run, image, "adapter", "--project", project, "--listen", "0.0.0.0", "--format", "json")
	if _, err := docker(append(run, args...)...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the simulated controller:\n%s", c.log(t))
		}
		_, _ = docker("rm", "-f", c.name)
	})
	for deadline := time.Now().Add(30 * time.Second); c.count(t, "listening") == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the simulated controller does not listen")
		}
	}
	ip, err := docker("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", c.name)
	if err != nil {
		t.Fatal(err)
	}
	c.ip = strings.TrimSpace(ip)
	return c
}

func (c *controller) log(t *testing.T) string {
	t.Helper()
	out, err := docker("logs", c.name)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (c *controller) count(t *testing.T, event string) int {
	t.Helper()
	return strings.Count(c.log(t), `"event":"`+event+`"`)
}

// answer is the result document of a client.
type answer struct {
	OK     bool  `json:"ok"`
	Status *int  `json:"status"`
	Values []any `json:"values"`
	Tags   []struct {
		Name string `json:"name"`
	} `json:"tags"`
	raw string
}

// done reports a success: some clients give a CIP status beside it.
func (a answer) done() bool { return a.OK && (a.Status == nil || *a.Status == 0) }

func (a answer) is(v string) bool { return a.done() && fmt.Sprint(a.Values) == "["+v+"]" }

// run runs one operation of a client, in a container with the address ip, or any.
func (p peer) run(t *testing.T, c *controller, ip, op string, args ...string) answer {
	t.Helper()
	a := []string{"run", "--rm", "--network", network, "--label", label}
	if ip != "" {
		a = append(a, "--ip", ip)
	}
	out, err := docker(append(append(a, p.image(), "client", op, "--host", c.ip), args...)...)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	r := answer{raw: lines[len(lines)-1]}
	if jerr := json.Unmarshal([]byte(r.raw), &r); jerr != nil {
		t.Fatalf("%s %s: no result: %v, %v", p.name, op, err, jerr)
	}
	return r
}

func (p peer) read(t *testing.T, c *controller, tag string) answer {
	t.Helper()
	return p.run(t, c, "", "read-tag", "--tag", tag)
}

func (p peer) write(t *testing.T, c *controller, tag, value string) answer {
	t.Helper()
	return p.run(t, c, "", "write-tag", "--tag", tag, "--type", "DINT", "--values", value)
}

// tool reads a tag with ethernetipctl itself, which is no independent client: it shows
// what the controller has after a client wrote it.
func tool(t *testing.T, c *controller, tag string) string {
	t.Helper()
	out, err := docker("run", "--rm", "--network", network, "--label", label, image, "tag", "read", c.ip, tag, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Each client finds, reads and writes the tags of the project, and gets no more than its
// access permits.
func TestClients(t *testing.T) {
	for _, p := range peers {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			c := start(t, "--scenario", "scenario.yaml", "--allow-any-client")
			for _, x := range [][2]string{
				{"LineSpeed", "600"}, {"MaxSpeed", "1500"}, {"Produced", "12345"}, {"Program:Main.Step", "3"}, {"Program:Main.LineSpeed", "-7"},
				{"Pump1.Speed", "1450"}, {"PumpSpeed", "1450"},
			} {
				if r := p.read(t, c, x[0]); !r.is(x[1]) {
					t.Errorf("read %s: %s, want %s", x[0], r.raw, x[1])
				}
			}
			if r := p.read(t, c, "Secret"); r.done() {
				t.Errorf("read a tag without external access: %s", r.raw)
			}
			t.Run("list", func(t *testing.T) {
				if p.noList != "" {
					t.Skip(p.noList)
				}
				r := p.run(t, c, "", "tag-list")
				var names []string
				for _, x := range r.Tags {
					names = append(names, x.Name)
				}
				for _, want := range []string{"LineSpeed", "MaxSpeed", "Produced", "Pump1", "PumpSpeed", "Range"} {
					if !slices.Contains(names, want) {
						t.Errorf("no %s in the list: %s", want, r.raw)
					}
				}
				for _, not := range []string{"Secret", "Input", "Stop"} {
					if slices.Contains(names, not) {
						t.Errorf("%s in the list", not)
					}
				}
			})
			t.Run("write", func(t *testing.T) {
				if p.noWrite != "" {
					t.Skip(p.noWrite)
				}
				for _, x := range [][3]string{{"LineSpeed", "701", "LineSpeed"}, {"PumpSpeed", "1300", "Pump1.Speed"}, {"Program:Main.Step", "4", "Program:Main.Step"}} {
					if r := p.write(t, c, x[0], x[1]); !r.done() {
						t.Errorf("write %s: %s", x[0], r.raw)
					}
					if r := p.read(t, c, x[2]); !r.is(x[1]) {
						t.Errorf("read %s after the write of %s: %s", x[2], x[0], r.raw)
					}
					if got := tool(t, c, x[2]); !strings.Contains(got, x[1]) {
						t.Errorf("%s in the controller: %s, want %s", x[2], got, x[1])
					}
				}
				for _, x := range [][2]string{{"MaxSpeed", "1500"}, {"Produced", "12345"}} {
					if r := p.write(t, c, x[0], "9"); r.done() {
						t.Errorf("wrote %s, which no client may write: %s", x[0], r.raw)
					}
					if got := tool(t, c, x[0]); !strings.Contains(got, x[1]) {
						t.Errorf("%s changed: %s", x[0], got)
					}
				}
				if n := c.count(t, "tag-write"); n != 3 {
					t.Errorf("%d writes were done, want 3", n)
				}
			})
		})
	}
}

// Only the client that is named by its address is served.
func TestAdmission(t *testing.T) {
	// Addresses at the end of the subnet, which Docker gives to nobody by itself so soon.
	base := strings.Split(strings.Split(subnet, "/")[0], ".")
	at := func(n int) string { return fmt.Sprintf("%s.%s.%s.%d", base[0], base[1], base[2], n) }
	for i, p := range peers {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			named, other := at(200+i), at(220+i)
			c := start(t, "--allow-client", named)
			if r := p.run(t, c, other, "read-tag", "--tag", "LineSpeed"); r.done() {
				t.Errorf("a client that is not named was served: %s", r.raw)
			}
			if c.count(t, "client-refused") == 0 || c.count(t, "disconnected") != c.count(t, "connected") {
				t.Error("the refusal is not in the events")
			}
			if r := p.run(t, c, named, "read-tag", "--tag", "LineSpeed"); !r.is("600") {
				t.Errorf("the named client: %s", r.raw)
			}
		})
	}
}

// A write whose answer is lost was done. A client reports that it does not know, and does
// not send the write again: for a write that is not the same when done twice, a pulse or an
// increment, that would be a second one. The clients that do are known by name, and what
// they do is checked: a client that starts to, or stops, fails the test.
func TestLostAnswer(t *testing.T) {
	for _, p := range peers {
		if p.noWrite != "" {
			continue
		}
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			c := start(t, "--allow-any-client", "--scenario", "faults.yaml")
			r := p.write(t, c, "LineSpeed", "702")
			n, conns := c.count(t, "tag-write"), c.count(t, `connected`)
			t.Logf("%s says done: %v, after %d write(s) in the controller over %d connection(s)", p.name, r.done(), n, conns)
			if p.resends != "" {
				if !r.done() || n != 2 || conns != 2 {
					t.Errorf("known difference changed (%s): %d write(s) over %d connection(s), and the client got: %s", p.resends, n, conns, r.raw)
				}
			} else if r.done() || n != 1 {
				t.Errorf("%d write(s), and the client got: %s", n, r.raw)
			}
			if got := tool(t, c, "LineSpeed"); !strings.Contains(got, "702") {
				t.Errorf("the controller has %s", got)
			}
		})
	}
}

// The code that the tool generates from the project reads and writes the same simulated
// controller as the independent clients: each sees what the other wrote, and the generated
// code has no write for a constant and for a tag that is read only.
func TestGeneratedCode(t *testing.T) {
	want, err := os.ReadFile("testdata/plant/plant.go")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	got, err := docker("run", "--rm", "--label", label, "-v", dir+":/work:ro", image, "generate", "go", "--project", "plant.L5X", "--package", "plant",
		"--tag", "LineSpeed", "--tag", "MaxSpeed", "--tag", "Produced", "--tag", "Secret", "--tag", "Range", "--tag", "Program:Main.Step")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("testdata/plant/plant.go is not what the image generates:\n%s", got)
	}

	c := startWith(t, []string{"-p", "127.0.0.1::44818"}, "--allow-any-client")
	port, err := docker("port", c.name, "44818/tcp")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cl, err := client.Dial(ctx, strings.TrimSpace(port))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cl.Close() }()
	lc, err := logix.New(cl, logix.WithExternalAccess())
	if err != nil {
		t.Fatal(err)
	}

	speed, err := plant.BindLineSpeed(ctx, lc)
	if err != nil {
		t.Fatal(err)
	}
	limits, err := plant.BindRange(ctx, lc)
	if err != nil {
		t.Fatal(err)
	}
	for _, bind := range []struct {
		f    func(context.Context, *logix.Client) (*logix.ReadBinding[int32], error)
		want int32
	}{{plant.BindMaxSpeed, 1500}, {plant.BindProduced, 12345}} {
		b, err := bind.f(ctx, lc)
		if err != nil {
			t.Fatal(err)
		}
		if v, err := b.Read(ctx); err != nil || v != bind.want {
			t.Errorf("read %d, %v, want %d", v, err, bind.want)
		}
	}
	if err := limits.Write(ctx, plant.Limits{Low: -1.5, High: 2.5}); err != nil {
		t.Fatal(err)
	}
	if v, err := limits.Read(ctx); err != nil || v != (plant.Limits{Low: -1.5, High: 2.5}) {
		t.Errorf("Range: %+v, %v", v, err)
	}
	for i, p := range peers {
		value := int32(800 + 2*i)
		if err := speed.Write(ctx, value); err != nil {
			t.Fatal(err)
		}
		if r := p.read(t, c, plant.TagLineSpeed); !r.is(fmt.Sprint(value)) {
			t.Errorf("%s after the generated code wrote %d: %s", p.name, value, r.raw)
		}
		if p.noWrite != "" {
			continue
		}
		if r := p.write(t, c, plant.TagLineSpeed, fmt.Sprint(value+1)); !r.done() {
			t.Errorf("%s: %s", p.name, r.raw)
		}
		if v, err := speed.Read(ctx); err != nil || v != value+1 {
			t.Errorf("the generated code after %s wrote %d: %d, %v", p.name, value+1, v, err)
		}
	}
}
