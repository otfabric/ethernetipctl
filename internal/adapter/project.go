// SPDX-License-Identifier: MIT

package adapter

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/l5x"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/logixsim"
	"github.com/otfabric/go-ethernetip/server"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// Scenario is the file of --scenario: values that the simulated controller sets by itself,
// and faults. It is read once, before the adapter listens: no client changes it.
type Scenario struct {
	// Repeat starts the steps again after this time ("1m"); empty plays them once.
	Repeat string  `json:"repeat,omitempty" yaml:"repeat,omitempty"`
	Steps  []Step  `json:"steps,omitempty" yaml:"steps,omitempty"`
	Faults []Fault `json:"faults,omitempty" yaml:"faults,omitempty"`
}

// Step sets values together, At a time after the start ("10s").
type Step struct {
	At  string     `json:"at" yaml:"at"`
	Set []SetValue `json:"set" yaml:"set"`
}

// SetValue is a value of a tag, a member or an element, written as `tag write` takes it.
type SetValue struct {
	Tag   string `json:"tag" yaml:"tag"`
	Type  string `json:"type" yaml:"type"`
	Value string `json:"value" yaml:"value"`
}

// Fault is a fault for the reads and writes of a tag, or of all (logixsim.Fault).
type Fault struct {
	Kind   string `json:"kind" yaml:"kind"`
	Tag    string `json:"tag,omitempty" yaml:"tag,omitempty"`
	Reads  bool   `json:"reads,omitempty" yaml:"reads,omitempty"`
	Writes bool   `json:"writes,omitempty" yaml:"writes,omitempty"`
	Skip   int    `json:"skip,omitempty" yaml:"skip,omitempty"`
	Times  int    `json:"times,omitempty" yaml:"times,omitempty"`
	Status uint8  `json:"status,omitempty" yaml:"status,omitempty"`
	Delay  string `json:"delay,omitempty" yaml:"delay,omitempty"`
}

// Bounds of a scenario file, beside MaxModelSize. A value of an array is a list of elements,
// all kept until their step; a tag has up to 1048576 in a dimension. Every request looks at
// every fault.
const (
	MaxScenarioValues   = 65536
	MaxScenarioElements = 1 << 20
	MaxFaults           = 256
)

// simulation is a project that is ready to be served.
type simulation struct {
	source     types.ProjectSource
	controller *logixsim.Controller
	player     *logixsim.Player // nil without steps
	scenario   *Scenario        // nil without --scenario
	faults     []*logixsim.Injected
	clients    []netip.Prefix // nil: every client
	excluded   []l5x.Exclusion
}

// simulationConflict returns the first flag given that describes an adapter without a project.
func simulationConflict(cfg *config.AdapterConfig) string {
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"config", cfg.Config != ""}, {"logix", cfg.Logix}, {"assembly", len(cfg.Assemblies) > 0}, {"echo", cfg.Echo},
		{"product-name", cfg.ProductName != ""}, {"vendor-id", cfg.VendorID != 0}, {"product-code", cfg.ProductCode != 0},
		{"serial", cfg.Serial != 0}, {"revision", cfg.Revision != ""},
		{"max-io-timeout", cfg.MaxIOTimeout != 0}, {"max-io-production", cfg.MaxIOProduction != 0}, // there is no I/O assembly
	} {
		if f.set {
			return f.name
		}
	}
	return ""
}

func badCombination(format string, args ...any) error {
	return errs.InvalidInput(errs.CodeInvalidFlagCombination, fmt.Sprintf(format, args...), nil)
}

// checkProjectFlags checks the flags of a project against each other, before a file is read.
func checkProjectFlags(cfg *config.AdapterConfig) error {
	if cfg.Project == "" {
		for _, f := range []struct {
			name string
			set  bool
		}{
			{"scenario", cfg.Scenario != ""}, {"check", cfg.Check}, {"allow-client", len(cfg.AllowClients) > 0}, {"allow-any-client", cfg.AllowAnyClient},
		} {
			if f.set {
				return badCombination("--%s is for --project", f.name)
			}
		}
		return nil
	}
	if name := simulationConflict(cfg); name != "" {
		return badCombination("--%s does not go with --project: the project says what the adapter has, and its identity that it is simulated", name)
	}
	if cfg.AllowAnyClient && len(cfg.AllowClients) > 0 {
		return badCombination("--allow-client and --allow-any-client exclude each other")
	}
	if !cfg.AllowAnyClient && len(cfg.AllowClients) == 0 {
		return badCombination("--project serves the clients that are named and no others: name them with --allow-client <address or network> (127.0.0.1 for this computer), or let everyone in with --allow-any-client")
	}
	return nil
}

// parseClients parses the values of --allow-client: an IPv4 address, or a network in CIDR
// form. The server listens on IPv4 only: an IPv6 address would let in nobody.
func parseClients(values []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		p, err := netip.ParsePrefix(v)
		if err != nil {
			a, aerr := netip.ParseAddr(v)
			if aerr != nil || a.Zone() != "" {
				return nil, errs.InvalidInput(errs.CodeInvalidAddress, fmt.Sprintf("invalid --allow-client %q: an IPv4 address, or a network such as 192.168.1.0/24", v), err)
			}
			p = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen())
		}
		if p.Addr().Is6() && !p.Addr().Is4In6() {
			return nil, errs.InvalidInput(errs.CodeInvalidAddress, fmt.Sprintf("invalid --allow-client %q: the adapter serves IPv4 only, no client has an IPv6 address there", v), nil)
		}
		if p.Addr().Is4In6() || p != p.Masked() {
			return nil, errs.InvalidInput(errs.CodeInvalidAddress, fmt.Sprintf("invalid --allow-client %q: %s is no network address", v, p.Addr()), nil)
		}
		out = append(out, p)
	}
	return out, nil
}

// admitted reports whether the address of a peer is among the named clients.
func (s *simulation) admitted(remote net.Addr) bool {
	if s.clients == nil {
		return true
	}
	var ip netip.Addr
	switch a := remote.(type) {
	case *net.TCPAddr:
		ip = a.AddrPort().Addr()
	case *net.UDPAddr:
		ip = a.AddrPort().Addr()
	default:
		return false
	}
	ip = ip.Unmap().WithZone("")
	return slices.ContainsFunc(s.clients, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// authorizer admits the named clients: their TCP connections, with all that comes over
// them, and their ListIdentity over UDP. A TCP connection that is refused is an event.
func (s *simulation) authorizer(e *emitter) server.Authorizer {
	return func(_ context.Context, op server.Operation) error {
		if op.Kind != server.OpConnection && op.Kind != server.OpDiscovery || s.admitted(op.Peer.Remote) {
			return nil
		}
		if op.Kind == server.OpConnection {
			e.emit(types.AdapterEvent{Event: "client-refused", Remote: addrText(op.Peer.Remote), Detail: "not named by --allow-client"})
		}
		return errNotNamed
	}
}

var errNotNamed = errors.New("the client is not named by --allow-client")

// loadSimulation reads the project and the scenario and makes the controller. Nothing
// listens yet.
func loadSimulation(ctx context.Context, cfg *config.AdapterConfig) (*simulation, error) {
	s := &simulation{}
	var err error
	if !cfg.AllowAnyClient {
		if s.clients, err = parseClients(cfg.AllowClients); err != nil {
			return nil, err
		}
	}
	p, err := eip.ReadProject(ctx, cfg.Project)
	if err != nil {
		return nil, err
	}
	s.source, s.excluded = eip.ProjectSourceOf(cfg.Project, p), p.Excluded
	if s.controller, err = logixsim.New(p); err != nil {
		return nil, errs.InvalidInput(errs.CodeInvalidL5X, fmt.Sprintf("%s: %v", cfg.Project, err), err)
	}
	if cfg.Scenario != "" {
		if err := s.load(ctx, cfg.Scenario); err != nil {
			return nil, fileErr(ctx, err, "invalid scenario: "+cfg.Scenario)
		}
	}
	return s, nil
}

// load reads the scenario file and checks it against the tags.
func (s *simulation) load(ctx context.Context, path string) error {
	f := &Scenario{}
	if err := decodeFile(ctx, path, f); err != nil {
		return err
	}
	if len(f.Steps) == 0 && len(f.Faults) == 0 {
		return errors.New("neither steps nor faults")
	}
	if len(f.Faults) > MaxFaults {
		return fmt.Errorf("%d faults, above %d", len(f.Faults), MaxFaults)
	}
	s.scenario = f
	steps, err := f.steps()
	if err != nil {
		return err
	}
	if len(steps.Steps) > 0 {
		if s.player, err = s.controller.Play(steps); err != nil {
			return err
		}
	}
	for i, x := range f.Faults {
		lf, err := x.fault()
		if err == nil {
			var in *logixsim.Injected
			if in, err = s.controller.Inject(lf); err == nil {
				s.faults = append(s.faults, in)
				continue
			}
		}
		return fmt.Errorf("fault %d: %w", i, err)
	}
	return nil
}

// steps returns the steps for the library, which checks their order, names and types.
// Errors count steps from 0, as those of the library do.
func (f *Scenario) steps() (logixsim.Scenario, error) {
	var out logixsim.Scenario
	var err error
	if f.Repeat != "" {
		if out.Repeat, err = duration("repeat", f.Repeat); err != nil {
			return out, err
		}
		if len(f.Steps) == 0 {
			return out, errors.New("repeat without steps")
		}
	}
	n, elements := 0, 0
	for i, x := range f.Steps {
		var st logixsim.Step
		if st.At, err = duration("at", x.At); err != nil {
			return out, fmt.Errorf("step %d: %w", i, err)
		}
		if len(x.Set) == 0 {
			return out, fmt.Errorf("step %d: sets nothing", i)
		}
		if n += len(x.Set); n > MaxScenarioValues {
			return out, fmt.Errorf("more than %d values", MaxScenarioValues)
		}
		for _, w := range x.Set {
			if elements += eip.TagElements(w.Type, w.Value); elements > MaxScenarioElements {
				return out, fmt.Errorf("the values have more than %d elements", MaxScenarioElements)
			}
			v, err := eip.TagValue(w.Type, w.Value)
			if err != nil {
				return out, fmt.Errorf("step %d: %s: %w", i, w.Tag, err)
			}
			st.Set = append(st.Set, logix.TagWrite{Tag: w.Tag, Value: v})
		}
		out.Steps = append(out.Steps, st)
	}
	return out, nil
}

// FaultKinds are the names of the faults.
func FaultKinds() []string {
	var out []string
	for k := logixsim.FaultRefuse; k <= logixsim.FaultDisconnectAfter; k++ {
		out = append(out, k.String())
	}
	return out
}

func (f *Fault) fault() (logixsim.Fault, error) {
	out := logixsim.Fault{Tag: f.Tag, Reads: f.Reads, Writes: f.Writes, Skip: f.Skip, Times: f.Times, Status: cip.GeneralStatus(f.Status)}
	i := slices.Index(FaultKinds(), f.Kind)
	if i < 0 {
		return out, fmt.Errorf("kind %q: one of %s", f.Kind, strings.Join(FaultKinds(), ", "))
	}
	out.Kind = logixsim.FaultRefuse + logixsim.FaultKind(i)
	if f.Delay == "" {
		return out, nil
	}
	var err error
	out.Delay, err = duration("delay", f.Delay)
	return out, err
}

func duration(name, s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%s %q: a time such as 500ms, 10s or 1m", name, s)
	}
	return d, nil
}

// check is the report of --check.
func (s *simulation) check() *types.AdapterCheckResult {
	r := s.controller.Report()
	out := &types.AdapterCheckResult{ProjectSource: s.source, Outcome: types.AdapterReady, Served: append([]string{}, r.Served...),
		Findings: []types.AdapterFinding{}, Clients: []string{}, AnyClient: s.clients == nil}
	for _, f := range r.Findings {
		code := s.code(f)
		out.Findings = append(out.Findings, types.AdapterFinding{Kind: f.Kind.String(), Name: f.Name, Code: code, LeftOut: f.LeftOut, Message: f.Msg, Line: f.Line})
		switch {
		case !f.LeftOut:
		case code == l5x.ExcludedSafety:
			out.LeftOut++
			out.Safety++
		default:
			out.LeftOut++
			out.Outcome = types.AdapterIncomplete
		}
	}
	for _, c := range s.clients {
		out.Clients = append(out.Clients, clientText(c))
	}
	if s.scenario != nil {
		out.Steps, out.Faults = len(s.scenario.Steps), len(s.scenario.Faults)
	}
	return out
}

// code is the code of a finding; for what the project reader excluded, the reader's own: a
// safety part is excluded on purpose, a tag of an unknown class because nothing says what
// it is.
func (s *simulation) code(f logixsim.Finding) string {
	if f.Code == logixsim.CodeExcluded {
		for _, x := range s.excluded {
			if x.Name == f.Name && x.Line == f.Line {
				return x.Code
			}
		}
	}
	return f.Code
}

func clientText(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

// Check runs `adapter --check`: everything is read and made, and nothing listens.
func Check(ctx context.Context, cfg *config.AdapterConfig) (*types.AdapterCheckResult, error) {
	p, err := Prepare(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return p.sim.check(), nil
}

// CheckExit is the exit code of `adapter --check`: 1 when something of the project is not
// served, safety parts aside.
func CheckExit(v any) int {
	if r, ok := v.(*types.AdapterCheckResult); ok && r.Outcome == types.AdapterReady {
		return errs.ExitOK
	}
	return errs.ExitFindings
}

// attach serves the project on srv, which does not listen yet. The steps at 0 are done
// here, so that no client sees the values before them.
func (s *simulation) attach(srv *server.Server, e *emitter) error {
	s.controller.Tags().OnWrite(func(name string) { e.emit(types.AdapterEvent{Event: "tag-write", Tag: name}) })
	s.controller.Attach(srv)
	if s.player == nil {
		return nil
	}
	return s.player.Advance(0)
}

// play plays the steps until ctx ends, and reports their end.
func (s *simulation) play(ctx context.Context, e *emitter) {
	switch err := s.player.Run(ctx); {
	case ctx.Err() != nil:
	case err != nil:
		e.emit(types.AdapterEvent{Event: "scenario-ended", Detail: err.Error()})
	default:
		e.emit(types.AdapterEvent{Event: "scenario-ended", Detail: "all steps done"})
	}
}

// describe is the "project" event.
func (s *simulation) describe() types.AdapterEvent {
	c := s.check()
	d := fmt.Sprintf("simulated controller: %d tag(s) served, %s", len(c.Served), c.LeftOutText())
	if len(c.Findings) > 0 {
		d += " (--check lists them)"
	}
	if s.scenario != nil {
		d += fmt.Sprintf(", %d step(s), %d fault(s)", c.Steps, c.Faults)
	}
	if c.AnyClient {
		d += ", every client is let in"
	} else {
		d += ", clients " + strings.Join(c.Clients, " ")
	}
	return types.AdapterEvent{Event: "project", Detail: d}
}

// faultEvents say how often each fault was applied.
func (s *simulation) faultEvents() []types.AdapterEvent {
	out := make([]types.AdapterEvent, 0, len(s.faults))
	for i, in := range s.faults {
		out = append(out, types.AdapterEvent{Event: "fault", Tag: s.scenario.Faults[i].Tag,
			Detail: fmt.Sprintf("fault %d, %s: applied to %d request(s)", i, s.scenario.Faults[i].Kind, in.Hits())})
	}
	return out
}
