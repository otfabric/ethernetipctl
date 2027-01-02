// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/encap"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
)

type doerFunc func(ctx context.Context, r cip.Request) (cip.Response, error)

func (f doerFunc) Do(ctx context.Context, r cip.Request) (cip.Response, error) { return f(ctx, r) }

func (f doerFunc) MultipleService(ctx context.Context, _ []cip.Request) ([]cip.Response, error) {
	_, err := f(ctx, cip.Request{})
	return nil, err
}

// An error before the packet of the change says that it was not sent, whatever was sent before
// it: packets count, and only those with a request.
func TestChangeIsSentWithItsPacket(t *testing.T) {
	lost := errors.New("lost")
	for name, c := range map[string]struct {
		sends encap.Command
		want  string
	}{
		"nothing": {0, errs.OutcomeNotSent}, "the session": {encap.CommandRegisterSession, errs.OutcomeNotSent},
		"unconnected": {encap.CommandSendRRData, errs.OutcomeUnknown}, "connected": {encap.CommandSendUnitData, errs.OutcomeUnknown},
	} {
		ch := &change{}
		ch.OnPacketSent(nil, encap.CommandSendRRData, 24) // the request of a connection
		err := ch.send(func() error {
			if c.sends != 0 {
				ch.OnPacketSent(nil, c.sends, 24)
			}
			return lost
		})
		if e, ok := errs.As(err); !ok || e.Outcome != c.want || !errors.Is(err, lost) {
			t.Errorf("%s: %+v, want %s", name, err, c.want)
		}
		if err := ch.send(func() error { return nil }); err != nil {
			t.Errorf("%s: %v", name, err)
		}

		v, verr := TagValue("DINT", "1")
		if verr != nil {
			t.Fatal(verr)
		}
		lc, lerr := logix.New(doerFunc(func(context.Context, cip.Request) (cip.Response, error) {
			if c.sends != 0 {
				ch.OnPacketSent(nil, c.sends, 24)
			}
			return cip.Response{}, lost
		}))
		if lerr != nil {
			t.Fatal(lerr)
		}
		rs, err := ch.writeTags(t.Context(), lc, []logix.TagWrite{{Tag: "T", Value: v}})
		if !errors.Is(err, lost) || (rs == nil) != (c.want == errs.OutcomeNotSent) {
			t.Errorf("%s: %+v, %v", name, rs, err)
		}
	}
}

// What goes out while a change runs is the change: it may have been carried out, also when the error
// is of a class that says for a tag that the write was not sent. One of logix.Write is believed.
func TestWhatWentOutWasSent(t *testing.T) {
	for _, class := range []error{ethernetip.ErrNotConnected, ethernetip.ErrConnectFailed, ethernetip.ErrInvalidOption} {
		ch := &change{}
		f := func() error {
			ch.OnPacketSent(nil, encap.CommandSendRRData, 24)
			return fmt.Errorf("%w: the session ended after the reply", class)
		}
		for want, err := range map[string]error{errs.OutcomeUnknown: ch.send(f), errs.OutcomeNotSent: ch.sendTag(f)} {
			if e, ok := errs.As(err); !ok || e.Outcome != want || !errors.Is(err, class) {
				t.Errorf("%+v, want %s", err, want)
			}
		}
	}
	ch := &change{}
	if err := ch.sendTag(func() error { return nil }); err != nil {
		t.Error(err)
	}
}

// The extended status of a connection request tells of a refusal where the request was one: to
// the Connection Manager, and not of another class with the same service code.
func TestOutcomeLooksAtTheClass(t *testing.T) {
	cm, tag := cip.ObjectPath(cip.ClassConnectionManager, 1), cip.ObjectPath(cip.ClassSymbol, 7)
	flags, err := logix.ParseTag("Flags")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		service  cip.Service
		path     cip.Path
		extended []uint16
		want     string
	}{
		{0x4E, cm, []uint16{0x0107}, errs.OutcomeRefused},
		{0x54, cm, []uint16{0x0100}, errs.OutcomeRefused},
		{0x5B, cm, []uint16{0x0100}, errs.OutcomeRefused},
		{0x4E, tag, []uint16{0x0107}, errs.OutcomeUnknown},
		{0x4E, flags.Path, []uint16{0x0107}, errs.OutcomeUnknown},
		{0x54, tag, []uint16{0x0100}, errs.OutcomeUnknown},
		{0x5B, cip.ObjectPath(0x64, 1), []uint16{0x0100}, errs.OutcomeUnknown},
		{0x4E, nil, []uint16{0x0107}, errs.OutcomeUnknown},
		{0x4D, cm, []uint16{0x0107}, errs.OutcomeUnknown},
		{0x4E, cm, nil, errs.OutcomeUnknown},
		{0x54, cm, []uint16{0x0203}, errs.OutcomeUnknown},
		{0x54, cm, []uint16{0x0204}, errs.OutcomeUnknown},
		{0x54, cm, []uint16{0x0207}, errs.OutcomeUnknown},
	} {
		err := &ethernetip.CIPError{Service: c.service, Path: c.path, Status: cip.StatusConnectionFailure, Extended: c.extended}
		if got := outcomeOf(err); got != c.want {
			t.Errorf("service 0x%02X of %v with %04X: %s, want %s", uint8(c.service), c.path, c.extended, got, c.want)
		}
	}
}

// Of a port that a variable gives a change is told of, but not of the one that is the default, nor
// where the host names its own.
func TestThePortOfAVariableIsToldOf(t *testing.T) {
	for _, c := range []struct {
		host, variable string
		port           uint16
		want           string
	}{
		{"192.0.2.1", "ETHERNETIPCTL_PORT", 44818, ""},
		{"192.0.2.1", "ETHERNETIPCTL_PORT", 44819, "the port 44819 is that of ETHERNETIPCTL_PORT\n"},
		{"192.0.2.1:44820", "ETHERNETIPCTL_PORT", 44819, ""},
		{"192.0.2.1", "", 44819, ""},
	} {
		var stderr strings.Builder
		e := Env{Global: &config.Global{Port: c.port}, Stderr: &stderr, PortVariable: c.variable}
		if ch := e.watch(c.host); ch == nil || e.change != ch || stderr.String() != c.want {
			t.Errorf("%+v: %q", c, stderr.String())
		}
	}
}
