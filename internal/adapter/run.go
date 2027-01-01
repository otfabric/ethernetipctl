// SPDX-License-Identifier: MIT

package adapter

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/server"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// Resolve returns the model `adapter` serves: the model file of --config, or the defaults,
// with the identity flags, --assembly, --echo and --logix applied.
func Resolve(ctx context.Context, cfg *config.AdapterConfig) (*Model, error) {
	if err := checkLimits(cfg); err != nil {
		return nil, err
	}
	m := &Model{Identity: DefaultIdentity}
	if cfg.Config != "" {
		loaded, err := Load(ctx, cfg.Config)
		if err != nil {
			return nil, fileErr(ctx, err, "invalid adapter model")
		}
		m = loaded
	}
	if cfg.ProductName != "" {
		m.Identity.ProductName = cfg.ProductName
	}
	if cfg.VendorID != 0 {
		m.Identity.VendorID = cfg.VendorID
	}
	if cfg.ProductCode != 0 {
		m.Identity.ProductCode = cfg.ProductCode
	}
	if cfg.Serial != 0 {
		m.Identity.SerialNumber = cfg.Serial
	}
	if cfg.Revision != "" {
		m.Identity.Revision = cfg.Revision
	}
	if len(cfg.Assemblies) > 0 {
		m.Assemblies = nil
		for _, s := range cfg.Assemblies {
			a, err := ParseAssembly(s)
			if err != nil {
				return nil, errs.InvalidInput(errs.CodeInvalidConfig, err.Error(), err)
			}
			m.Assemblies = append(m.Assemblies, a)
		}
	} else if cfg.Config == "" {
		m.Assemblies = append([]Assembly(nil), DefaultAssemblies...)
	}
	if cfg.Echo {
		m.Echo = EchoPairs(m.Assemblies)
	}
	if cfg.Logix && m.Logix == nil {
		m.Logix = DemoLogix()
	}
	if err := m.Check(); err != nil {
		return nil, errs.InvalidInput(errs.CodeInvalidConfig, fmt.Sprintf("invalid adapter model: %v", err), err)
	}
	return m, nil
}

// fileErr is the error of a model or scenario file, or of the interrupt that ended the reading.
func fileErr(ctx context.Context, err error, what string) error {
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return eip.WrapError(err)
	}
	return errs.InvalidInput(errs.CodeInvalidConfig, what+": "+err.Error(), err)
}

// The largest values of --max-io-timeout and --max-io-production: above what the connections of
// the adapter can ask for, with an RPI of 1 hour and the largest multiplier (4 << 7), and with
// 128 connections at 1 ms.
const (
	maxMaxIOTimeout    = 512 * time.Hour
	maxMaxIOProduction = 1_000_000
)

// checkLimits checks the times and limits of the flags.
func checkLimits(cfg *config.AdapterConfig) error {
	bad := func(format string, args ...any) error {
		return errs.InvalidInput(errs.CodeInvalidValue, fmt.Sprintf(format, args...), nil)
	}
	switch {
	case cfg.Duration < 0:
		return bad("invalid --duration %v: 0 (until interrupted) or more", cfg.Duration)
	case cfg.MaxIOTimeout < 0 || cfg.MaxIOTimeout > maxMaxIOTimeout:
		return bad("invalid --max-io-timeout %v: 0 (%v) to %v", cfg.MaxIOTimeout, server.DefaultMaxIOTimeout, maxMaxIOTimeout)
	case cfg.MaxIOProduction < 0 || cfg.MaxIOProduction > maxMaxIOProduction:
		return bad("invalid --max-io-production %d: 0 (%d) to %d", cfg.MaxIOProduction, server.DefaultMaxIOProduction, maxMaxIOProduction)
	}
	return nil
}

// DefaultListenHost is the host the adapter listens on without --listen: loopback only.
// The adapter accepts every client, write, I/O connection and Reset, so serving a
// network is a choice the command line makes (--listen 0.0.0.0, or one interface).
const DefaultListenHost = "127.0.0.1"

// ListenAddress returns the TCP address to listen on: --listen with the port of --port
// when it names none, on DefaultListenHost without --listen. Port 0 picks a free port.
func ListenAddress(listen string, port uint16) (string, error) {
	if listen == "" {
		listen = DefaultListenHost
	}
	host, p, err := net.SplitHostPort(listen)
	if err == nil && p == "0" {
		listen = host
	}
	t, err := config.ParseHost(listen, port)
	if err != nil {
		return "", errs.InvalidInput(errs.CodeInvalidAddress, "invalid --listen: "+err.Error(), err)
	}
	if p == "0" {
		return net.JoinHostPort(t.Host, "0"), nil
	}
	return t.Addr(), nil
}

// Loopback tells whether the address of --listen is reached from this computer alone.
func Loopback(listen string) bool {
	listen = strings.TrimSpace(listen)
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		host = listen
	}
	if host == "" {
		return listen == "" // ":44818" is every interface
	}
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

// eventQueue is the number of events that wait for the output; drainTimeout how long Run
// waits at the end for the output to take the events still queued.
const (
	eventQueue   = 1024
	drainTimeout = time.Second
)

// emitter passes the events of the server's goroutines, in order, to one goroutine that
// calls log. emit never waits for log: the server's callbacks must not block. When the
// queue is full an event is dropped and counted, and a "dropped" event with the count
// takes its place in the order once the queue has room again.
type emitter struct {
	log  func(types.AdapterEvent)
	ch   chan types.AdapterEvent
	done chan struct{}

	mu      sync.Mutex
	closed  bool
	dropped uint64
}

// newEmitter starts the goroutine that writes the events.
func newEmitter(log func(types.AdapterEvent)) *emitter {
	e := &emitter{log: log, ch: make(chan types.AdapterEvent, eventQueue), done: make(chan struct{})}
	go e.write()
	return e
}

func (e *emitter) emit(ev types.AdapterEvent) {
	ev.Timestamp = timestamp()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	if e.dropped > 0 {
		select {
		case e.ch <- droppedEvent(e.dropped):
			e.dropped = 0
		default:
			e.dropped++
			return
		}
	}
	select {
	case e.ch <- ev:
	default:
		e.dropped++
	}
}

// write calls log for every event, then for the count of the events dropped since the
// last one queued.
func (e *emitter) write() {
	defer close(e.done)
	for ev := range e.ch {
		e.log(ev)
	}
	e.mu.Lock()
	n := e.dropped
	e.mu.Unlock()
	if n > 0 {
		e.log(droppedEvent(n))
	}
}

// close stops taking events and waits up to wait for log to write those still queued;
// when the output does not take them in time, the rest is left to the goroutine.
func (e *emitter) close(wait time.Duration) {
	e.mu.Lock()
	if !e.closed {
		e.closed = true
		close(e.ch)
	}
	e.mu.Unlock()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-e.done:
	case <-t.C:
	}
}

func droppedEvent(n uint64) types.AdapterEvent {
	return types.AdapterEvent{Timestamp: timestamp(), Event: "dropped",
		Detail: strconv.FormatUint(n, 10) + " event(s) not written: the output did not keep up"}
}

// onAssemblyWrite returns the OnWrite callback of output or configuration assembly
// in: it copies the data into the echo assembly, if any, and emits an
// "assembly-write" event. The data is the server's, valid only during the call
// (SAFE-R02): SetData copies it, and the event keeps its hex text, never the slice.
func onAssemblyWrite(e *emitter, in uint32, echo *server.Assembly) func(data []byte, run bool) {
	return func(data []byte, run bool) {
		if echo != nil {
			_ = echo.SetData(data)
		}
		r := run
		e.emit(types.AdapterEvent{Event: "assembly-write", Instance: in, Size: len(data), Data: hex.EncodeToString(data), Run: &r})
	}
}

// closeTimeout bounds the server's Close: how long it waits for its goroutines that are
// inside code of the tool's (callbacks, the --debug log) before it stops waiting and
// counts them. A variable for the tests.
var closeTimeout = server.DefaultCloseTimeout

// abandonedEvent reports the n goroutines of the server that Close stopped waiting for
// because they had not returned from the tool's code within closeTimeout (a --debug log
// that stderr does not take, for example). They end when that code returns, or with
// the process.
func abandonedEvent(n uint64) types.AdapterEvent {
	return types.AdapterEvent{Timestamp: timestamp(), Event: "abandoned",
		Detail: strconv.FormatUint(n, 10) + " server goroutine(s) still in the tool's code when the server closed"}
}

// logDroppedEvent reports the n entries of the server's log (the --debug trace on stderr)
// that go-ethernetip left out: it writes them on a goroutine of its own, at most 256
// waiting, and drops those beyond.
func logDroppedEvent(n uint64) types.AdapterEvent {
	return types.AdapterEvent{Timestamp: timestamp(), Event: "log-dropped",
		Detail: strconv.FormatUint(n, 10) + " server log entr(ies) not written: the log did not keep up"}
}

func timestamp() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00") }

// metrics turns the server's callbacks into events.
type metrics struct {
	ethernetip.NopMetrics
	e        *emitter
	requests bool
}

func addrText(a net.Addr) string {
	if a == nil {
		return ""
	}
	return a.String()
}

func (m *metrics) OnConnect(remote net.Addr) {
	m.e.emit(types.AdapterEvent{Event: "connected", Remote: addrText(remote)})
}

func (m *metrics) OnDisconnect(remote net.Addr, err error) {
	ev := types.AdapterEvent{Event: "disconnected", Remote: addrText(remote)}
	if err != nil {
		ev.Detail = err.Error()
	}
	m.e.emit(ev)
}

func (m *metrics) OnHandled(remote net.Addr, service cip.Service, status cip.GeneralStatus, _ time.Duration) {
	if !m.requests {
		return
	}
	m.e.emit(types.AdapterEvent{Event: "request", Remote: addrText(remote), Service: service.String(), Status: fmt.Sprintf("0x%02X %s", uint8(status), status)})
}

func connection(info ethernetip.ConnectionInfo) *types.Connection {
	return &types.Connection{Class: info.Class, OTConnID: info.OTConnID, TOConnID: info.TOConnID,
		ConnectionSerial: info.Serial, OriginatorVendor: info.VendorID, OriginatorSerial: info.OriginatorSerial,
		OTRPIMs: float64(info.OTRPI.Microseconds()) / 1000, TORPIMs: float64(info.TORPI.Microseconds()) / 1000, Path: info.Path.String()}
}

func (m *metrics) OnConnectionOpened(remote net.Addr, info ethernetip.ConnectionInfo) {
	m.e.emit(types.AdapterEvent{Event: "connection-opened", Remote: addrText(remote), Conn: connection(info)})
}

func (m *metrics) OnConnectionClosed(remote net.Addr, info ethernetip.ConnectionInfo, err error) {
	ev := types.AdapterEvent{Event: "connection-closed", Remote: addrText(remote), Conn: connection(info)}
	if err != nil {
		ev.Detail = err.Error()
	}
	m.e.emit(ev)
}

// Prepared is an adapter whose files were read and checked, and that does not listen yet.
type Prepared struct {
	cfg   *config.AdapterConfig
	model *Model
	sim   *simulation // with --project; model is then empty
}

// Prepare reads and checks what `adapter` serves: a project with its scenario, or a model.
func Prepare(ctx context.Context, cfg *config.AdapterConfig) (*Prepared, error) {
	if err := checkProjectFlags(cfg); err != nil {
		return nil, err
	}
	if cfg.IOAddress != "" {
		if err := config.CheckIOAddress(cfg.IOAddress); err != nil {
			return nil, errs.InvalidInput(errs.CodeInvalidAddress, err.Error(), err)
		}
	}
	if cfg.Project == "" {
		m, err := Resolve(ctx, cfg)
		if err != nil {
			return nil, err
		}
		return &Prepared{cfg: cfg, model: m}, nil
	}
	if err := checkLimits(cfg); err != nil {
		return nil, err
	}
	s, err := loadSimulation(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &Prepared{cfg: cfg, model: &Model{}, sim: s}, nil
}

// build builds the server of a prepared adapter.
func build(p *Prepared, logger ethernetip.Logger, e *emitter) (*server.Server, error) {
	m, cfg := p.model, p.cfg
	var id cip.Identity
	if p.sim != nil {
		id = p.sim.controller.Identity()
	} else {
		var err error
		if id, err = m.Identity.identity(); err != nil {
			return nil, errs.InvalidInput(errs.CodeInvalidConfig, err.Error(), err)
		}
	}
	opts := []server.Option{
		server.WithIdentity(id),
		server.WithLogger(logger),
		server.WithMetrics(&metrics{e: e, requests: cfg.Requests}),
		server.WithCloseTimeout(closeTimeout),
		server.WithResetHandler(func(t uint8) cip.GeneralStatus {
			e.emit(types.AdapterEvent{Event: "reset", Detail: "type " + strconv.Itoa(int(t))})
			return cip.StatusSuccess
		}),
	}
	if cfg.IOAddress != "" {
		opts = append(opts, server.WithIOAddress(cfg.IOAddress))
	}
	if cfg.MaxIOTimeout > 0 {
		opts = append(opts, server.WithMaxIOTimeout(cfg.MaxIOTimeout))
	}
	if cfg.MaxIOProduction > 0 {
		opts = append(opts, server.WithMaxIOProduction(cfg.MaxIOProduction))
	}
	if p.sim != nil && p.sim.clients != nil {
		opts = append(opts, server.WithAuthorizer(p.sim.authorizer(e)))
	}
	srv, err := server.New(opts...)
	if err != nil {
		return nil, errs.InvalidInput(errs.CodeInvalidConfig, fmt.Sprintf("invalid adapter: %v", err), err)
	}
	if p.sim != nil {
		if err := p.sim.attach(srv, e); err != nil {
			return nil, errs.InvalidInput(errs.CodeInvalidConfig, fmt.Sprintf("invalid scenario: %v", err), err)
		}
		return srv, nil
	}
	asm := map[uint32]*server.Assembly{}
	for _, a := range m.Assemblies {
		x, err := srv.AddAssembly(a.Instance, assemblyKinds[a.Kind], a.Size)
		if err != nil {
			return nil, errs.InvalidInput(errs.CodeInvalidConfig, fmt.Sprintf("assembly %d: %v", a.Instance, err), err)
		}
		if a.Data != "" {
			d, _ := parseHex(a.Data)
			_ = x.SetData(d)
		}
		asm[a.Instance] = x
	}
	targets := map[uint32]*server.Assembly{}
	for _, ec := range m.Echo {
		targets[ec.Output] = asm[ec.Input]
	}
	for _, a := range m.Assemblies {
		if a.Kind != "output" && a.Kind != "config" {
			continue
		}
		asm[a.Instance].OnWrite(onAssemblyWrite(e, a.Instance, targets[a.Instance]))
	}
	if m.Logix != nil {
		ts, err := m.Logix.buildTagServer()
		if err != nil {
			return nil, errs.InvalidInput(errs.CodeInvalidConfig, fmt.Sprintf("invalid logix model: %v", err), err)
		}
		ts.OnWrite(func(name string) { e.emit(types.AdapterEvent{Event: "tag-write", Tag: name}) })
		m.Logix.installAccess(ts, func(service, name string, st cip.GeneralStatus) {
			e.emit(types.AdapterEvent{Event: "tag-refused", Service: service, Tag: name, Status: fmt.Sprintf("0x%02X %s", uint8(st), st)})
		})
		ts.Attach(srv)
	}
	return srv, nil
}

// Run prepares the adapter of cfg and serves it (Prepared.Run).
func Run(ctx context.Context, cfg *config.AdapterConfig, global *config.Global, logger ethernetip.Logger, log func(types.AdapterEvent)) error {
	p, err := Prepare(ctx, cfg)
	if err != nil {
		return err
	}
	return p.Run(ctx, global, logger, log)
}

// Run serves the adapter until ctx ends or --duration elapses. log receives every event
// from one goroutine of its own, through a queue of 1024 events: while log does not keep
// up the server goes on serving, events beyond the queue are dropped, and a "dropped"
// event counts them. When the server left out entries of logger (it writes them on a
// goroutine of its own, at most 256 waiting), a "log-dropped" event after "stopping"
// counts them. At the end Run waits at most a second for log to take the events still
// queued; log may be called after Run returned when it took longer.
func (p *Prepared) Run(ctx context.Context, global *config.Global, logger ethernetip.Logger, log func(types.AdapterEvent)) error {
	cfg := p.cfg
	addr, err := ListenAddress(cfg.Listen, global.Port)
	if err != nil {
		return err
	}
	e := newEmitter(log)
	defer e.close(drainTimeout)
	srv, err := build(p, logger, e)
	if err != nil {
		return err
	}
	if err := srv.Listen(addr); err != nil {
		return errs.New(errs.KindTransport, errs.CodeListenFailed, fmt.Sprintf("cannot listen on %s: %v", addr, err), err)
	}
	detail := "io " + srv.IOAddr().String()
	if u := srv.UDPAddr(); u != nil {
		detail += " udp " + u.String()
	} else {
		detail += " (ListIdentity over UDP unavailable)"
	}
	if p.sim != nil {
		e.emit(p.sim.describe())
	}
	e.emit(types.AdapterEvent{Event: "listening", Address: srv.Addr().String(), Detail: detail})
	done := make(chan error, 1)
	go func() { done <- srv.Serve() }()
	if p.sim != nil && p.sim.player != nil {
		pctx, end := context.WithCancel(ctx)
		played := make(chan struct{})
		go func() { defer close(played); p.sim.play(pctx, e) }()
		defer func() { end(); <-played }()
	}
	var stop <-chan time.Time
	if cfg.Duration > 0 {
		t := time.NewTimer(cfg.Duration)
		defer t.Stop()
		stop = t.C
	}
	select {
	case <-ctx.Done():
	case <-stop:
	case err := <-done:
		_ = srv.Close()
		return errs.New(errs.KindTransport, errs.CodeListenFailed, fmt.Sprintf("the server stopped: %v", err), err)
	}
	e.emit(types.AdapterEvent{Event: "stopping"})
	_ = srv.Close()
	if n := srv.Abandoned(); n > 0 {
		e.emit(abandonedEvent(n))
	}
	if n := srv.DroppedLogEntries(); n > 0 && logger != ethernetip.NopLogger() {
		e.emit(logDroppedEvent(n))
	}
	if p.sim != nil {
		for _, ev := range p.sim.faultEvents() {
			e.emit(ev)
		}
	}
	if err := <-done; err != nil && !errors.Is(err, ethernetip.ErrClosed) {
		return errs.New(errs.KindTransport, errs.CodeListenFailed, fmt.Sprintf("the server stopped: %v", err), err)
	}
	return nil
}
