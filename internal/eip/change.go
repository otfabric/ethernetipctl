// SPDX-License-Identifier: MIT

package eip

import (
	"errors"
	"net"
	"slices"
	"strings"
	"sync/atomic"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/encap"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/errs"
)

// change follows the one request of a command that changes the target, so that its error
// says what became of it (errs.Error.Outcome). It is the Metrics of the client, which tell
// whether the request went out. An error of anything before the request has no outcome: the
// runner gives it errs.OutcomeNotSent.
type change struct {
	ethernetip.NopMetrics
	packets atomic.Int64
}

// OnPacketSent implements ethernetip.Metrics: it is called once the whole packet is written,
// before the request returns. Of less than a packet the target carries out nothing.
func (c *change) OnPacketSent(_ net.Addr, cmd encap.Command, _ int) {
	if cmd == encap.CommandSendRRData || cmd == encap.CommandSendUnitData {
		c.packets.Add(1)
	}
}

// watch makes e follow a change with the client it opens next.
func (e *Env) watch() *change {
	e.change = &change{}
	return e.change
}

// send runs f, which sends the change, and returns its error with the outcome.
func (c *change) send(f func() error) error {
	before := c.packets.Load()
	err := f()
	if err == nil {
		return nil
	}
	e, _ := errs.As(WrapError(err))
	if c.packets.Load() == before {
		return e.WithOutcome(errs.OutcomeNotSent)
	}
	e = e.WithOutcome(outcomeOf(err))
	if e.Outcome == errs.OutcomeUnknown {
		e = answered(e)
	}
	return e
}

// answered returns e, when it is a CIP error status with which the target may have done the
// request all the same, with a message that does not call it a refusal.
func answered(e *errs.Error) *errs.Error {
	c := *e
	c.Message = strings.Replace(c.Message, refusedText, "the target answered with an error: ", 1)
	return &c
}

// noAnswer are the extended statuses with which a device on the way says that it passed a
// connection request on and got no answer.
var noAnswer = []cip.ConnectionStatus{cip.ConnStatusTimedOut, cip.ConnStatusUnconnectedTimedOut, cip.ConnStatusUnconnectedAckNoReply}

// outcomeOf tells a request that the target refused from one that it may have carried out,
// for a request that was sent. It is go-ethernetip's logix.OutcomeOf, and for the
// Connection Manager's own services, whose refusals all have the general status 0x01, the
// extended status.
func outcomeOf(err error) string {
	if e, ok := errors.AsType[*ethernetip.CIPError](err); ok && e.Status == cip.StatusConnectionFailure && len(e.Extended) > 0 {
		switch e.Service {
		case cip.ServiceForwardOpen, cip.ServiceLargeForwardOpen, cip.ServiceForwardClose:
			if !slices.Contains(noAnswer, cip.ConnectionStatus(e.Extended[0])) {
				return errs.OutcomeRefused
			}
			return errs.OutcomeUnknown
		default:
		}
	}
	if logix.OutcomeOf(err) == logix.OutcomeRefused {
		return errs.OutcomeRefused
	}
	return errs.OutcomeUnknown
}
