// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"testing"

	ethernetip "github.com/otfabric/go-ethernetip"

	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/runner"
)

// failsOnce is a stdout whose first write fails and whose later ones do not.
type failsOnce struct {
	bytes.Buffer
	failed bool
}

func (w *failsOnce) Write(b []byte) (int, error) {
	if !w.failed {
		w.failed = true
		return 0, errors.New("no space")
	}
	return w.Buffer.Write(b)
}

// A result that stdout did not take is told of as a JSON object when stdout takes that.
func TestOutputWriteFailedInJSON(t *testing.T) {
	f := startFixture(t)
	var stdout failsOnce
	var stderr syncBuffer
	r := result{code: Run(t.Context(), []string{"identify", f.addr, "--format", "json"}, &stdout, &stderr)}
	r.stdout, r.stderr = stdout.String(), stderr.String()
	if kind, code := r.want(t, 10).errorCode(t); kind != "output" || code != "output_write_failed" {
		t.Errorf("%s %s", kind, code)
	}
}

// The codes that no device and no file causes have the JSON object, the exit code and the
// kind of docs/exitcodes.md as well.
func TestRareCodesInJSON(t *testing.T) {
	encode := format.Write(&bytes.Buffer{}, format.FormatJSON, math.NaN())
	for _, c := range []struct {
		err        error
		exit       int
		kind, code string
	}{
		{eip.WrapError(fmt.Errorf("read: %w", ethernetip.ErrBusy)), 6, "protocol", "request_busy"},
		{eip.WrapError(errors.New("strange")), 10, "internal", "internal_unexpected"},
		{errors.New("strange"), 10, "internal", "internal_unexpected"},
		{errs.Output(errs.CodeJSONEncodeFailed, encode), 10, "output", "json_encode_failed"},
	} {
		inv := &runner.Invocation{}
		inv.SetOutputFormat(format.FormatJSON)
		var stdout, stderr bytes.Buffer
		if exit := runner.RenderFatal(inv, c.err, &stdout, &stderr, false); exit != c.exit {
			t.Errorf("%s: exit %d, want %d", c.code, exit, c.exit)
		}
		var env struct {
			Error struct{ Kind, Code, Message string }
		}
		if err := json.Unmarshal(stdout.Bytes(), &env); err != nil || env.Error.Kind != c.kind || env.Error.Code != c.code || env.Error.Message == "" || stderr.Len() != 0 {
			t.Errorf("%s: %v, %s, %s", c.code, err, stdout.String(), stderr.String())
		}
	}
}
