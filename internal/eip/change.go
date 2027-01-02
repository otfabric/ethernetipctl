// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync/atomic"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/encap"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/config"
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

// watch makes e follow a change of host with the client it opens next.
func (e *Env) watch(host string) *change {
	if e.PortVariable != "" && e.Port() != config.DefaultPort && !strings.Contains(host, ":") {
		// Another port can be another device. --route does not take its variable here at all.
		_, _ = fmt.Fprintf(e.Stderr, "the port %d is that of %s\n", e.Port(), e.PortVariable)
	}
	e.change = &change{}
	return e.change
}

// send runs f, which sends the change, and returns its error with the outcome. What goes out
// while f runs is the change, so that it was sent when a packet was, whatever the error says: one
// of a connection can be about what came after the answer.
func (c *change) send(f func() error) error {
	before := c.packets.Load()
	err := f()
	if err == nil {
		return nil
	}
	if c.packets.Load() == before {
		e, _ := errs.As(WrapError(err))
		return e.WithOutcome(errs.OutcomeNotSent)
	}
	return sentError(err)
}

// sendTag is send for a write of package logix, which can ask for something before it: its error
// tells when the write itself was not sent.
func (c *change) sendTag(f func() error) error {
	err := c.send(f)
	if e, ok := errs.As(err); ok && logix.OutcomeOf(err) == logix.OutcomeNotSent {
		return e.WithOutcome(errs.OutcomeNotSent)
	}
	return err
}

// writeTags is WriteTags of lc. Its results are nil when err came before the first packet:
// the library cannot tell, and has "unknown" for the tags.
func (c *change) writeTags(ctx context.Context, lc *logix.Client, writes []logix.TagWrite) ([]logix.WriteResult, error) {
	before := c.packets.Load()
	rs, err := lc.WriteTags(ctx, writes)
	if err != nil && c.packets.Load() == before {
		return nil, err
	}
	return rs, err
}

// sentError is the error of a request that was sent, with its outcome. A CIP error status with
// which the target may have done the request all the same is not called a refusal.
func sentError(err error) *errs.Error {
	w, _ := errs.As(WrapError(err))
	e := w.WithOutcome(outcomeOf(err))
	if e.Outcome == errs.OutcomeUnknown {
		e.Message = strings.Replace(e.Message, refusedText, "the target answered with an error: ", 1)
	}
	return e
}

// noAnswer are the extended statuses with which a device on the way says that it passed a
// connection request on and got no answer.
var noAnswer = []cip.ConnectionStatus{cip.ConnStatusTimedOut, cip.ConnStatusUnconnectedTimedOut, cip.ConnStatusUnconnectedAckNoReply}

// outcomeOf tells a request that the target refused from one that it may have carried out,
// for a request that was sent. It is go-ethernetip's logix.OutcomeOf, and for the
// Connection Manager's own services, whose refusals all have the general status 0x01, the
// extended status. A service code alone does not tell them: 0x4E is Forward_Close there and
// Read_Modify_Write_Tag for a tag.
func outcomeOf(err error) string {
	if e, ok := errors.AsType[*ethernetip.CIPError](err); ok && e.Status == cip.StatusConnectionFailure && len(e.Extended) > 0 && toConnectionManager(e.Path) {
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

// toConnectionManager reports whether p is the path of a request to the Connection Manager.
func toConnectionManager(p cip.Path) bool {
	class, ok := p.Class()
	return ok && class == cip.ClassConnectionManager
}
