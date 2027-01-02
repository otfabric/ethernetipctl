// SPDX-License-Identifier: MIT

package eip

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/client"
	"github.com/otfabric/go-ethernetip/implicit"
	"github.com/otfabric/go-ethernetip/scanner"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// DefaultIOAddress is the local address of the I/O endpoint: UDP 2222 on every interface,
// the port targets send to.
const DefaultIOAddress = ":2222"

// CheckIO validates `io` before anything is sent, and returns the output data.
func CheckIO(cfg config.IOConfig) ([]byte, error) {
	if _, err := checkIO(cfg.IOConnConfig); err != nil {
		return nil, err
	}
	if _, err := multicastInterface(cfg); err != nil {
		return nil, err
	}
	if _, err := ParseRoute(cfg.Route); err != nil {
		return nil, err
	}
	if cfg.IOAddress != "" {
		if err := config.CheckIOAddress(cfg.IOAddress); err != nil {
			return nil, errs.InvalidInput(errs.CodeInvalidAddress, err.Error(), err)
		}
	}
	switch {
	case cfg.OutputSize > maxScannerSize || cfg.InputSize > maxScannerSize:
		// The scanner's own limit, checked here so that nothing is sent.
		return nil, invalid(errs.CodeInvalidValue, "invalid --output-size %d or --input-size %d: at most %d for io", cfg.OutputSize, cfg.InputSize, maxScannerSize)
	case cfg.Duration < 0:
		return nil, invalid(errs.CodeInvalidValue, "invalid --duration %v: 0 (until interrupted) or more", cfg.Duration)
	}
	out := make([]byte, cfg.OutputSize)
	if cfg.OutputData != "" {
		data, err := ParseHex(cfg.OutputData)
		if err != nil {
			return nil, err
		}
		if len(data) != int(cfg.OutputSize) {
			return nil, invalid(errs.CodeInvalidValue, "--output-data has %d octets, --output-size is %d", len(data), cfg.OutputSize)
		}
		out = data
	}
	if cfg.OutputSize > 0 || cfg.OutputData != "" {
		if err := confirm(cfg.Yes, "an I/O connection with output data (--output-size above 0)"); err != nil {
			return nil, err
		}
	}
	if cfg.ConfigData != "" {
		// The target writes the configuration data to its configuration assembly.
		if err := confirm(cfg.Yes, "an I/O connection with --config-data"); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// maxScannerSize is the largest I/O data size go-ethernetip's scanner
// accepts.
const maxScannerSize = 65000

// The most input samples, and octets of sample data as hex, that wait for the output:
// when the output is slower than the target, the oldest samples are dropped and counted.
// The latest sample is always kept.
var (
	maxQueuedSamples = 1024
	maxQueuedData    = 4 << 20
)

// sampleQueued is called with the length of the queue after each sample; tests set it.
var sampleQueued = func(int) {}

// sampler turns the inputs of an I/O connection into records, from the endpoint's
// goroutine to the command's.
type sampler struct {
	mu      sync.Mutex
	changes bool
	last    []byte
	lastRun bool
	seen    bool
	queue   []types.IOSample
	data    int // octets of Data in queue
	dropped uint64
	seq     uint64
	notify  chan struct{}
}

// input is the scanner's OnInput callback. data is the scanner's, valid only during
// the call (SAFE-R02): the sampler keeps its own copy (last, for --changes) and the
// hex text of the sample, never the slice.
func (s *sampler) input(data []byte, run bool, _ uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changes && s.seen && run == s.lastRun && bytes.Equal(data, s.last) {
		return
	}
	s.seen, s.lastRun, s.last = true, run, append(s.last[:0], data...)
	s.seq++
	smp := types.IOSample{
		ReceivedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		Seq:        s.seq, Run: run, Size: len(data), Data: Hex(data),
	}
	s.queue = append(s.queue, smp)
	s.data += len(smp.Data)
	for len(s.queue) > 1 && (len(s.queue) > maxQueuedSamples || s.data > maxQueuedData) {
		s.data -= len(s.queue[0].Data)
		s.queue[0] = types.IOSample{}
		s.queue = s.queue[1:]
		s.dropped++
	}
	sampleQueued(len(s.queue))
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *sampler) take() []types.IOSample {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.queue
	s.queue, s.data = nil, 0
	return q
}

// droppedSamples returns the number of samples dropped because the output was slower.
func (s *sampler) droppedSamples() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}

// IO runs `io`: opens an I/O connection with the scanner and writes every input sample
// until --duration, --count, a signal or the end of the connection. It returns the exit
// code of a completed stream. The records are *types.IOSample, and at the end a *types.IOLeft when
// the connection may still be open at the target.
func (e Env) IO(ctx context.Context, host string, cfg config.IOConfig, write func(any) error, stderr io.Writer) (int, error) {
	t, err := e.ParseTarget(host)
	if err != nil {
		return 0, err
	}
	out, err := CheckIO(cfg)
	if err != nil {
		return 0, err
	}
	configData, _ := checkIO(cfg.IOConnConfig)
	route, _ := ParseRoute(cfg.Route) // CheckIO checked it
	ch := e.watch(host)
	c, err := e.dial(ctx, t, route)
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Close() }()
	ioAddr := cfg.IOAddress
	if ioAddr == "" {
		ioAddr = DefaultIOAddress
	}
	sc, err := scanner.New(c, scanner.WithLocalAddr(ioAddr), scanner.WithCloseTimeout(e.Timeout()), scanner.WithLogger(e.Logger()))
	if err != nil {
		return 0, errs.New(errs.KindTransport, errs.CodeListenFailed, fmt.Sprintf("cannot open the I/O endpoint %s: %v", ioAddr, err), err)
	}
	// Close is Shutdown within the timeout above, without what that says of goroutines of the command.
	closeIO := sync.OnceValue(sc.Close)
	defer func() { _ = closeIO() }()
	smp := &sampler{changes: cfg.Changes, notify: make(chan struct{}, 1)}
	sCfg := scannerConfig(cfg, out, configData, smp.input)
	sCfg.MulticastInterface, _ = multicastInterface(cfg)
	tr := nextTriad(c)
	// The numbers that close the connection are said before it is asked for: whoever ends this process
	// from here on may leave it at the target.
	_, _ = fmt.Fprintf(stderr, "opening an I/O connection to %s: triad %s\n", t, named(tr).Triad())
	format.Written(ctx, stderr)
	var ioc *scanner.IO
	before := ch.packets.Load()
	if err := ch.send(func() (err error) { ioc, err = sc.Open(ctx, sCfg); return openError(err) }); err != nil {
		// The scanner closes what a Forward_Open without an answer may have opened, and once more now.
		// Without an error, and with a request after the Forward_Open, that was answered.
		if closeIO() == nil && ch.packets.Load() > before+1 {
			return 0, closedAfter(err, tr)
		}
		return 0, mayExist(err, tr)
	}
	// The target took --config-data with the connection; it confirms no outputs.
	outcome := errs.OutcomeWritten
	if cfg.OutputSize > 0 {
		outcome = errs.OutcomeUnknown
	}
	// end is done as soon as the stream is to end, also while a record waits for the output:
	// its cause says why. The connection is closed then, before anything else is done: the
	// target's outputs are not to be driven on for the sake of a record or a message.
	end, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	if cfg.Duration > 0 {
		defer time.AfterFunc(cfg.Duration, func() { stop(errDuration) }).Stop()
	}
	var last ioEnd
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		select {
		case <-ioc.Done():
			stop(errIOEnded)
		case <-end.Done():
		}
		last = ioEnd{stats: ioc.Stats(), state: ioc.State(), err: ioc.Err(), timeout: e.Timeout()}
		if last.close = closeIO(); isGone(last.close) {
			last.close = nil
		}
	}()
	defer func() { stop(nil); <-closed }()
	info := ioc.Info()
	conn := ConnectionOf(info)
	_, _ = fmt.Fprintf(stderr, "I/O connection to %s open: O->T 0x%08X, T->O 0x%08X, API %v/%v, triad %s, path %s\n",
		t, info.OTConnID, info.TOConnID, info.OTRPI, info.TORPI, conn.Triad(), info.Path)
	var (
		written uint64
		o       output
	)
	flush := func() (bool, error) {
		for _, s := range smp.take() {
			if written == 0 {
				s.Connection = &conn
			}
			if err := o.write(end, func() error { return write(&s) }); err != nil {
				return true, err
			}
			written++
			if cfg.Count > 0 && written >= uint64(cfg.Count) {
				return true, nil
			}
		}
		return false, nil
	}
	counted := false
	for ended := false; err == nil && !counted && !ended; {
		select {
		case <-smp.notify:
		case <-end.Done():
		}
		// At the end the samples queued until now are written, and no later ones.
		ended = end.Err() != nil
		counted, err = flush()
	}
	why := context.Cause(end) // before stop has one
	stop(nil)
	<-closed
	summary := last.summary(smp, written, conn)
	if errors.Is(err, errNotTaken) {
		return notTaken(stderr, summary), nil
	}
	_, _ = fmt.Fprint(stderr, summary)
	if err == nil && last.close != nil {
		left := types.IOLeft{Connection: conn, CloseError: last.closeError(), ClosesIt: conn.ClosesIt()}
		if err = o.write(end, func() error { return write(&left) }); errors.Is(err, errNotTaken) {
			return notTaken(stderr, ""), nil
		}
	}
	if err == nil && !counted && errors.Is(why, errIOEnded) {
		err = WrapError(last.err)
	}
	if e, ok := errs.As(err); ok {
		err = e.WithOutcome(outcome)
	}
	return errs.ExitOK, err
}

// Why an I/O stream ends, besides a signal and --count.
var (
	errDuration = errors.New("--duration is over")
	errIOEnded  = errors.New("the I/O connection ended")
)

// ioEnd is an I/O connection at the end of its stream.
type ioEnd struct {
	stats implicit.Stats
	state ethernetip.State
	err   error // why it ended by itself
	close error // why it may still be open at the target
	// timeout is how long its close waited at most.
	timeout time.Duration
}

// summary is the text about the connection at the end of the stream.
func (x *ioEnd) summary(smp *sampler, written uint64, conn types.Connection) string {
	s := fmt.Sprintf("%d sample(s) written; sent %d, received %d, dropped %d, duplicates %d; state %s",
		written, x.stats.Sent, x.stats.Received, x.stats.Dropped, x.stats.Duplicates, x.state)
	if n := smp.droppedSamples(); n > 0 {
		s += fmt.Sprintf("; %d sample(s) not written: the output did not keep up", n)
	}
	if x.close != nil {
		s += "\nthe connection may still be open " + mayKeep + ": " + x.closeError() + " (" + conn.ClosesIt() + ")"
	}
	return s + "\n"
}

// afterLoss returns the error of the attempt to open another session, when the one of the Forward_Close
// was lost and there was such an attempt: err wraps the two then, in this order. The loss itself wraps
// ErrConnectionLost and its cause.
func afterLoss(err error) error {
	// Not by errors.Unwrap: the library has an error that is looked into with errors.As alone.
	several, ok := errors.AsType[interface {
		error
		Unwrap() []error
	}](err)
	if !ok {
		return nil
	}
	of := several.Unwrap()
	if len(of) > 1 && of[0] != ethernetip.ErrConnectionLost && errors.Is(of[0], ethernetip.ErrConnectionLost) {
		return of[len(of)-1]
	}
	for _, e := range of {
		if again := afterLoss(e); again != nil {
			return again
		}
	}
	return nil
}

// isLate reports whether err is that of a time that was over.
func isLate(err error) bool {
	return errors.Is(err, ethernetip.ErrTimeout) || errors.Is(err, context.DeadlineExceeded)
}

// closeError says for the user why the close had no success, in one line: that the target refused it,
// that it was not sent, or that it was and what came of it is not known.
func (x *ioEnd) closeError() string {
	err := x.close
	s := trimPrefix(err.Error())
	if refused, ok := errors.AsType[*ethernetip.CIPError](err); ok {
		s = trimPrefix(refused.Error())
	} else if errors.Is(err, ethernetip.ErrConnectionLost) {
		s = "the connection to the target was lost before it answered Forward_Close"
		if again := afterLoss(err); again != nil {
			s += ", and " + x.noSession(again)
		}
	} else if errors.Is(err, ethernetip.ErrConnectFailed) || errors.Is(err, ethernetip.ErrNotConnected) {
		s = "Forward_Close was not sent: " + x.noSession(err)
	} else if isLate(err) {
		s = fmt.Sprintf("the target did not answer Forward_Close within %v", x.timeout)
	}
	return format.OneLine(s)
}

// noSession says why there is no session for the close: err is that of the attempt to open it.
func (x *ioEnd) noSession(err error) string {
	s, why := "there is no session with the target", ""
	op, dialed := dialError(err)
	if dialed {
		s = "the target cannot be reached"
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		why = errno.Error()
	} else if refused, ok := errors.AsType[*ethernetip.EncapError](err); ok {
		why = trimPrefix(refused.Error())
	} else if isLate(err) {
		why = fmt.Sprintf("no answer within %v", x.timeout)
	} else if dialed && op.Err != nil {
		why = op.Err.Error()
	}
	if why != "" {
		s += " (" + why + ")"
	}
	return s
}

// openError is the error of Scanner.Open without what its text says of a Forward_Close that had no
// success: another one follows, and the command says itself what came of it.
func openError(err error) error {
	if of := errors.Unwrap(err); of != nil && strings.HasPrefix(err.Error(), of.Error()+" (the target may hold the connection") {
		return of
	}
	return err
}

// nextTriad is the triad of the next connection that c opens: the scanner does not tell it when
// that fails, and then the target may have the connection. The serial numbers of a client follow
// each other.
func nextTriad(c *client.Client) cip.Triad {
	t := c.NewTriad()
	if t.Serial == math.MaxUint16 {
		t = c.NewTriad() // no connection has the number 0, which forward-close takes for none
	}
	t.Serial++
	return t
}

// scannerConfig is the scanner's configuration of an I/O connection. The
// output data and the run/idle state are part of it, not set after Open:
// the connection produces as soon as it is open, and its first datagrams
// would otherwise carry zeros in run, whatever --output-data and --idle say.
func scannerConfig(cfg config.IOConfig, out, configData []byte, onInput func([]byte, bool, uint64)) scanner.IOConfig {
	sc := scanner.IOConfig{
		ConfigInstance: cfg.Config, ConfigData: configData,
		OutputInstance: cfg.Output, InputInstance: cfg.Input,
		OutputSize: int(cfg.OutputSize), InputSize: int(cfg.InputSize),
		RPI: cfg.RPI, Multicast: cfg.Multicast, Large: cfg.Large, TimeoutMultiplier: cfg.TimeoutMultiplier,
		Idle:    cfg.Idle,
		OnInput: onInput,
	}
	sc.Key, _ = electronicKey(cfg.IOConnConfig)
	if cfg.OutputSize > 0 {
		sc.Output = out
	}
	return sc
}

// multicastInterface resolves --multicast-interface: an interface name, or an IPv4
// address of one. nil without the flag.
func multicastInterface(cfg config.IOConfig) (*net.Interface, error) {
	name := strings.TrimSpace(cfg.MulticastInterface)
	if name == "" {
		return nil, nil
	}
	if !cfg.Multicast {
		return nil, invalid(errs.CodeInvalidInput, "--multicast-interface needs --multicast")
	}
	if ip, err := netip.ParseAddr(name); err == nil {
		if !ip.Is4() {
			return nil, invalid(errs.CodeInvalidValue, "invalid --multicast-interface %s: an IPv4 address or an interface name", name)
		}
		// An interface's addresses read as prefixes, 192.168.1.20/24.
		ifs, _ := net.Interfaces()
		for i := range ifs {
			addrs, _ := ifs[i].Addrs()
			for _, a := range addrs {
				if strings.HasPrefix(a.String(), ip.String()+"/") {
					return &ifs[i], nil
				}
			}
		}
		return nil, invalid(errs.CodeInvalidValue, "invalid --multicast-interface %s: no interface has this address", name)
	}
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return nil, invalid(errs.CodeInvalidValue, "invalid --multicast-interface %s: no such interface", name)
	}
	return ifi, nil
}
