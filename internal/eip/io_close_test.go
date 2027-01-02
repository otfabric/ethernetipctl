// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
)

// onlyAs is an error as the library has one around what a request that was sent ended with: it has no
// Unwrap.
type onlyAs struct{ err error }

func (e onlyAs) Error() string        { return e.err.Error() }
func (e onlyAs) Is(target error) bool { return errors.Is(e.err, target) }
func (e onlyAs) As(target any) bool   { return errors.As(e.err, target) }

// What is said of a close without success tells apart that nothing was sent, that the target may have
// closed the connection, and that it refused.
func TestCloseErrorSaysWhatBecameOfTheClose(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	reset := &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}
	late := fmt.Errorf("%w: %w", ethernetip.ErrTimeout, context.DeadlineExceeded)
	const lost = "the connection to the target was lost before it answered Forward_Close"
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: %w", ethernetip.ErrConnectFailed, refused), "Forward_Close was not sent: the target cannot be reached (connection refused)"},
		{fmt.Errorf("%w: %w", ethernetip.ErrConnectFailed, &net.OpError{Op: "dial", Err: errors.New("no route")}), "Forward_Close was not sent: the target cannot be reached (no route)"},
		{fmt.Errorf("Forward_Close not sent: %w: %w", ethernetip.ErrConnectFailed, late), "Forward_Close was not sent: there is no session with the target (no answer within 2s)"},
		{fmt.Errorf("%w: %w", ethernetip.ErrConnectFailed, io.EOF), "Forward_Close was not sent: there is no session with the target"},
		{ethernetip.ErrNotConnected, "Forward_Close was not sent: there is no session with the target"},
		{fmt.Errorf("Forward_Close without an outcome, it may have been sent: %w", late), "the target did not answer Forward_Close within 2s"},
		{fmt.Errorf("%w: peer closed", ethernetip.ErrConnectionLost), lost},
		{fmt.Errorf("%w: %w", ethernetip.ErrConnectionLost, reset), lost},
		{fmt.Errorf("%w; no session to send it again: %w", fmt.Errorf("%w: peer closed", ethernetip.ErrConnectionLost), refused), lost + ", and the target cannot be reached (connection refused)"},
		// The reason is that of the attempt to open another session, and not that of the loss.
		{fmt.Errorf("%w; no session to send it again: %w", fmt.Errorf("%w: %w", ethernetip.ErrConnectionLost, reset), refused), lost + ", and the target cannot be reached (connection refused)"},
		{errors.Join(fmt.Errorf("%w; no session to send it again: %w", fmt.Errorf("%w: %w", ethernetip.ErrConnectionLost, reset), late)), lost + ", and there is no session with the target (no answer within 2s)"},
		{onlyAs{fmt.Errorf("%w; no session to send it again: %w", fmt.Errorf("%w: %w", ethernetip.ErrConnectionLost, reset), refused)}, lost + ", and the target cannot be reached (connection refused)"},
		{fmt.Errorf("x: %w", &ethernetip.CIPError{Service: cip.ServiceForwardClose, Path: cip.ConnectionManagerPath(), Status: cip.StatusPrivilegeViolation}),
			"Forward_Close @6/1: privilege violation (0x0F)"},
		{errors.New("ethernetip: two\nlines"), "two; lines"},
	} {
		if got := (&ioEnd{close: c.err, timeout: 2 * time.Second}).closeError(); got != c.want {
			t.Errorf("%v\n got %s\nwant %s", c.err, got, c.want)
		}
	}
}
