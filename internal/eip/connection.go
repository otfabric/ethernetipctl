// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/client"
	"github.com/otfabric/go-ethernetip/implicit"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/number"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// ConnectionOf converts the description of a connection.
func ConnectionOf(info ethernetip.ConnectionInfo) types.Connection {
	return types.Connection{
		Class: info.Class, OTConnID: info.OTConnID, TOConnID: info.TOConnID,
		ConnectionSerial: info.Serial, OriginatorVendor: info.VendorID, OriginatorSerial: info.OriginatorSerial,
		OTRPIMs: ms(info.OTRPI), TORPIMs: ms(info.TORPI), Path: info.Path.String(),
	}
}

// Session runs `session`: RegisterSession and, with --connected, a Class 3 connection,
// held for --hold.
func (e Env) Session(ctx context.Context, host string, cfg config.SessionConfig) (*types.SessionResult, error) {
	t, err := e.ParseTarget(host)
	if err != nil {
		return nil, err
	}
	route, err := ParseRoute(cfg.Route)
	if err != nil {
		return nil, err
	}
	if cfg.Hold < 0 {
		return nil, invalid(errs.CodeInvalidValue, "invalid --hold %v", cfg.Hold)
	}
	start := time.Now()
	s, err := e.openTarget(ctx, t, route, cfg.Connected, client.ConnectionOptions{Large: cfg.Large, Size: cfg.Size})
	if err != nil {
		return nil, err
	}
	defer s.Close()
	r := &types.SessionResult{Target: t.String(), Session: s.Client.Session(), DurationMs: ms(time.Since(start))}
	if a := s.Client.LocalAddr(); a != nil {
		r.Local = a.String()
	}
	if s.Conn != nil {
		c := ConnectionOf(s.Conn.Info())
		r.Connection = &c
		r.Route = strings.TrimSpace(cfg.Route) // a session alone has none
	}
	if cfg.Hold > 0 {
		held := time.Now()
		select {
		case <-ctx.Done():
		case <-time.After(cfg.Hold):
		}
		r.HeldMs = ms(time.Since(held))
	}
	return r, nil
}

// connectionPath returns the connection path of an I/O connection: the Assembly class, the
// configuration instance (instance 0 when --config is 0, as go-ethernetip's scanner sends
// it for io), the consumed and produced connection points and the configuration data.
func connectionPath(p config.ConnectionPathConfig, configData []byte) (cip.Path, error) {
	if p.Output == 0 || p.Input == 0 {
		return nil, invalid(errs.CodeInvalidInput, "--output and --input (the assembly instances of the connection) are required")
	}
	path := cip.Path{cip.ClassSegment(cip.ClassAssembly), cip.InstanceSegment(p.Config),
		cip.ConnectionPointSegment(p.Output), cip.ConnectionPointSegment(p.Input)}
	if len(configData) > 0 {
		if len(configData)%2 != 0 {
			return nil, invalid(errs.CodeInvalidValue, "--config-data has %d octets: it must be an even number", len(configData))
		}
		path = append(path, cip.DataSegment{Data: configData})
	}
	// Forward_Open gives the connection path's size in one octet of words.
	if _, err := path.Words(); err != nil {
		return nil, invalid(errs.CodeInvalidValue, "--config-data has %d octets: the connection path, data included, holds at most 255 words", len(configData))
	}
	return path, nil
}

// electronicKey parses --key and --key-compatible; nil without --key.
func electronicKey(c config.IOConnConfig) (*cip.KeySegment, error) {
	s := strings.TrimSpace(c.Key)
	if s == "" {
		if c.KeyCompatible {
			return nil, invalid(errs.CodeInvalidInput, "--key-compatible needs --key")
		}
		return nil, nil
	}
	bad := func(why string) error {
		return invalid(errs.CodeInvalidValue, "invalid --key %s: %s (vendor/device-type/product-code/major.minor, e.g. 1/12/65001/2.3)", s, why)
	}
	parts := strings.Split(s, "/")
	if len(parts) != 4 {
		return nil, bad("four parts separated by /")
	}
	var ids [3]uint16
	for i, what := range []string{"vendor", "device type", "product code"} {
		n, err := number.Uint(strings.TrimSpace(parts[i]), 16)
		if err != nil {
			return nil, bad(what + " is not a number from 0 to 65535" + number.Hint(parts[i]))
		}
		ids[i] = uint16(n)
	}
	maj, minor, ok := strings.Cut(strings.TrimSpace(parts[3]), ".")
	if !ok {
		return nil, bad("the revision is major.minor")
	}
	ma, err1 := strconv.ParseUint(maj, 10, 7)
	mi, err2 := strconv.ParseUint(minor, 10, 8)
	if err1 != nil || err2 != nil {
		return nil, bad("the major revision is 0 to 127, the minor 0 to 255")
	}
	return &cip.KeySegment{VendorID: ids[0], DeviceType: ids[1], ProductCode: ids[2], Major: uint8(ma), Minor: uint8(mi), Compatible: c.KeyCompatible}, nil
}

// checkIO validates the description of an I/O connection.
func checkIO(c config.IOConnConfig) ([]byte, error) {
	if _, err := electronicKey(c); err != nil {
		return nil, err
	}
	var data []byte
	if c.ConfigData != "" {
		var err error
		if data, err = ParseHex(c.ConfigData); err != nil {
			return nil, err
		}
	}
	switch {
	case c.RPI <= 0:
		return nil, invalid(errs.CodeInvalidInput, "--rpi is required (e.g. 10ms)")
	case c.RPI < time.Microsecond || c.RPI > time.Duration(1<<32-1)*time.Microsecond:
		return nil, invalid(errs.CodeInvalidValue, "invalid --rpi %v", c.RPI)
	case c.TimeoutMultiplier > 7:
		return nil, invalid(errs.CodeInvalidValue, "invalid --timeout-multiplier %d: 0 to 7", c.TimeoutMultiplier)
	case int(c.OutputSize) > maxOutputSize:
		// The connection size carries the data and its header in 16 bits.
		return nil, invalid(errs.CodeInvalidValue, "invalid --output-size %d: at most %d", c.OutputSize, maxOutputSize)
	case int(c.InputSize) > maxInputSize:
		return nil, invalid(errs.CodeInvalidValue, "invalid --input-size %d: at most %d", c.InputSize, maxInputSize)
	}
	path, err := connectionPath(c.ConnectionPathConfig, data)
	if err != nil {
		return nil, err
	}
	if key, _ := electronicKey(c); key != nil {
		// The key goes first in the path, which Forward_Open sizes in one octet of words.
		if _, err := append(cip.Path{*key}, path...).Words(); err != nil {
			return nil, invalid(errs.CodeInvalidValue, "--config-data has %d octets: with --key, the connection path holds at most 255 words", len(data))
		}
	}
	return data, nil
}

// The largest I/O data sizes whose connection size (data, sequence count and,
// O->T, the run/idle header) fits Forward_Open's 16 bits.
var (
	maxOutputSize = 0xFFFF - implicit.FormatHeader32.Overhead(1)
	maxInputSize  = 0xFFFF - implicit.FormatModeless.Overhead(1)
)

// size16 is a connection size checkIO has bounded; the clamp only stops it
// from ever wrapping.
func size16(n int) uint16 { return uint16(max(min(n, 0xFFFF), 0)) }

// randomUint32 returns a random number for connection serials.
func randomUint32() uint32 {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return binary.LittleEndian.Uint32(b[:])
}

// triad returns the connection triad of the flags, random where they are 0.
func triad(t config.TriadConfig) cip.Triad {
	out := cip.Triad{Serial: t.ConnectionSerial, VendorID: t.OriginatorVendor, OriginatorSerial: t.OriginatorSerial}
	if out.Serial == 0 {
		out.Serial = uint16(randomUint32()&0xFFFF) | 1
	}
	if out.VendorID == 0 {
		out.VendorID = client.DefaultVendorID
	}
	if out.OriginatorSerial == 0 {
		out.OriginatorSerial = randomUint32() | 1
	}
	return out
}

// CheckForwardOpen validates `forward-open` before anything is sent. --config-data needs
// --yes: the target writes it to its configuration assembly.
func CheckForwardOpen(cfg config.ForwardOpenConfig) error {
	if _, err := ParseRoute(cfg.Route); err != nil {
		return err
	}
	if _, err := checkIO(cfg.IOConnConfig); err != nil {
		return err
	}
	if cfg.ConfigData != "" {
		return confirm(cfg.Yes, "forward-open with --config-data")
	}
	return nil
}

// ForwardOpen runs `forward-open`: a Forward_Open of a Class 1 cyclic I/O connection, which
// is closed again with Forward_Close unless --keep. No I/O data is exchanged.
func (e Env) ForwardOpen(ctx context.Context, host string, cfg config.ForwardOpenConfig) (*types.ForwardOpenResult, error) {
	t, err := e.ParseTarget(host)
	if err != nil {
		return nil, err
	}
	if err := CheckForwardOpen(cfg); err != nil {
		return nil, err
	}
	route, _ := ParseRoute(cfg.Route)
	configData, _ := checkIO(cfg.IOConnConfig)
	path, _ := connectionPath(cfg.ConnectionPathConfig, configData)
	if key, _ := electronicKey(cfg.IOConnConfig); key != nil {
		path = append(cip.Path{*key}, path...)
	}
	tr := triad(cfg.TriadConfig)
	ch := e.watch(host)
	c, err := e.dial(ctx, t, route)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	// The connection sizes: the data, plus the sequence count, plus the 32-bit run/idle
	// header O->T (or nothing more for a heartbeat); T->O is modeless.
	otFmt := implicit.FormatHeader32
	if cfg.OutputSize == 0 {
		otFmt = implicit.FormatHeartbeat
	}
	ot := otFmt.Overhead(1)
	if otFmt == implicit.FormatHeader32 {
		ot += int(cfg.OutputSize)
	}
	otSize := size16(ot)
	toSize := size16(int(cfg.InputSize) + implicit.FormatModeless.Overhead(1))
	toType := cip.ConnectionPointToPoint
	if cfg.Multicast {
		toType = cip.ConnectionMulticast
	}
	// checkIO keeps the RPI in 1 µs .. 2^32-1 µs.
	rpi := uint32(max(min(int64(cfg.RPI/time.Microsecond), math.MaxUint32), 0))
	fo := cip.ForwardOpen{
		Large:             cfg.Large || otSize > 0x1FF || toSize > 0x1FF,
		TOConnID:          client.NewConnectionID(),
		Triad:             tr,
		TimeoutMultiplier: cfg.TimeoutMultiplier,
		OTRPI:             rpi,
		OTParams:          cip.NetworkParams{Type: cip.ConnectionPointToPoint, Priority: cip.PriorityScheduled, Size: otSize},
		TORPI:             rpi,
		TOParams:          cip.NetworkParams{Type: toType, Priority: cip.PriorityScheduled, Size: toSize},
		Transport:         cip.NewTransportTrigger(1, cip.TriggerCyclic, false),
		Path:              path,
	}
	fo.PriorityTick, fo.TimeoutTicks = cip.Ticks(e.Timeout())
	start := time.Now()
	var reply cip.ForwardOpenReply
	if err := ch.send(func() (err error) { reply, _, err = c.ForwardOpen(ctx, fo); return err }); err != nil {
		return nil, mayExist(err, tr)
	}
	r := &types.ForwardOpenResult{
		Target: t.String(), Route: strings.TrimSpace(cfg.Route), Service: fo.Service().String(), Transport: fo.Transport.String(),
		OTSize: otSize, TOSize: toSize, RTTMs: ms(time.Since(start)),
		Connection: ConnectionOf(ethernetip.ConnectionInfo{
			Class: 1, OTConnID: reply.OTConnID, TOConnID: reply.TOConnID,
			Serial: reply.Serial, VendorID: reply.VendorID, OriginatorSerial: reply.OriginatorSerial,
			OTRPI: time.Duration(reply.OTAPI) * time.Microsecond, TORPI: time.Duration(reply.TOAPI) * time.Microsecond, Path: path,
		}),
	}
	if !cfg.Keep {
		fc := cip.ForwardClose{Triad: tr, Path: path, PriorityTick: fo.PriorityTick, TimeoutTicks: fo.TimeoutTicks}
		// Also after an interrupt: what was opened is closed.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.Timeout())
		err := c.ForwardClose(cctx, fc)
		cancel()
		if err != nil {
			return nil, leftOpen(err, tr)
		}
		if ctx.Err() != nil {
			return nil, errs.New(errs.KindInterrupted, errs.CodeContextCanceled, "interrupted: the connection was opened, and closed again", ctx.Err()).WithOutcome(errs.OutcomeWritten)
		}
		r.Closed = true
	}
	return r, nil
}

// leftOpen is the error of a Forward_Close that did not close the connection forward-open had
// opened: err, with what is still there and how to close it.
func leftOpen(err error, t cip.Triad) error {
	e := sentError(err)
	left := e.WithOutcome(errs.OutcomeWritten)
	if isGone(err) {
		left.Message = "the connection was opened, and the target does not have it any more: Forward_Close failed: " + e.Message
		return left
	}
	left.Message = fmt.Sprintf("the connection was opened and may still be open %s: Forward_Close failed: %s (%s)", mayKeep, e.Message, closesIt(t))
	return left
}

// isGone reports whether err is the answer to a Forward_Close that the target has no such connection:
// it timed out there, and is not kept.
func isGone(err error) bool {
	e, ok := errors.AsType[*ethernetip.CIPError](err)
	return ok && e.Status == cip.StatusConnectionFailure && len(e.Extended) > 0 && cip.ConnectionStatus(e.Extended[0]) == cip.ConnStatusNotFound
}

// closesIt is how to close the connection of a triad.
func closesIt(t cip.Triad) string { return named(t).ClosesIt() }

// named is what is known of a connection before it is open: its triad.
func named(t cip.Triad) types.Connection {
	return types.Connection{ConnectionSerial: t.Serial, OriginatorVendor: t.VendorID, OriginatorSerial: t.OriginatorSerial}
}

// mayKeep is what is said of a connection that was not closed: a target may time it out, and one
// that keeps it for its originator holds it until then.
const mayKeep = "at the target, which can keep it until it is closed"

// mayExist is the error of a Forward_Open. When it is not known what the target did with it, err
// says that there may be a connection, and how to close it.
func mayExist(err error, t cip.Triad) error {
	e, ok := errs.As(err)
	if !ok || e.Outcome != errs.OutcomeUnknown {
		return err
	}
	m := e.WithOutcome(e.Outcome)
	m.Message += "; the connection may be open " + mayKeep + " (" + closesIt(t) + ")"
	return m
}

// closedAfter is the error of a Forward_Open after which a Forward_Close had success, or found nothing.
// Over a new session, or behind a device on the route, that can come before the Forward_Open, so that
// the target may have the connection all the same: how to close it is said here too.
func closedAfter(err error, t cip.Triad) error {
	e, _ := errs.As(WrapError(err))
	m := e.WithOutcome(e.Outcome)
	m.Message += "; the Forward_Close after it was answered, so that the target should not hold the connection; if it refuses others with 0x0106, " + closesIt(t)
	return m
}

// CheckForwardClose validates `forward-close` before anything is sent. It needs --yes: the
// connection may be the one that another program drives outputs over.
func CheckForwardClose(cfg config.ForwardCloseConfig) (cip.Path, error) {
	if _, err := ParseRoute(cfg.Route); err != nil {
		return nil, err
	}
	if cfg.ConnectionSerial == 0 || cfg.OriginatorSerial == 0 {
		return nil, invalid(errs.CodeInvalidInput, "--connection-serial and --originator-serial (the triad forward-open printed) are required")
	}
	path, err := connectionPath(cfg.ConnectionPathConfig, nil)
	if err != nil {
		return nil, err
	}
	return path, confirm(cfg.Yes, "forward-close")
}

// ForwardClose runs `forward-close`.
func (e Env) ForwardClose(ctx context.Context, host string, cfg config.ForwardCloseConfig) (*types.ForwardCloseResult, error) {
	t, err := e.ParseTarget(host)
	if err != nil {
		return nil, err
	}
	path, err := CheckForwardClose(cfg)
	if err != nil {
		return nil, err
	}
	route, _ := ParseRoute(cfg.Route)
	tr := triad(cfg.TriadConfig)
	ch := e.watch(host)
	c, err := e.dial(ctx, t, route)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	fc := cip.ForwardClose{Triad: tr, Path: path}
	fc.PriorityTick, fc.TimeoutTicks = cip.Ticks(e.Timeout())
	start := time.Now()
	if err := ch.send(func() error { return c.ForwardClose(ctx, fc) }); err != nil {
		return nil, err
	}
	return &types.ForwardCloseResult{Target: t.String(), Route: strings.TrimSpace(cfg.Route), ConnectionSerial: tr.Serial,
		OriginatorVendor: tr.VendorID, OriginatorSerial: tr.OriginatorSerial, Path: path.String(), RTTMs: ms(time.Since(start))}, nil
}
