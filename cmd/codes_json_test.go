// SPDX-License-Identifier: MIT

package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	ethernetip "github.com/otfabric/go-ethernetip"

	"github.com/otfabric/ethernetipctl/internal/eip"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/format"
	"github.com/otfabric/ethernetipctl/internal/runner"
)

// A result that stdout did not take, or took in part, is told of on stderr. Nothing more goes to
// stdout, also when it takes that: an error object there would be read as a part of the result.
func TestOutputWriteFailedInJSON(t *testing.T) {
	f := startFixture(t)
	for _, take := range []int{0, 10} {
		for _, args := range [][]string{{"identify", f.addr}, {"tag", "list", f.addr}, {"snapshot", "take", f.addr, "Count", "--output", "-"}, {"tag", "watch", f.addr, "Count", "--count", "3", "--interval", "100ms"}} {
			stdout := takesOnce{take: take}
			var stderr syncBuffer
			r := result{code: Run(t.Context(), append(args, "--format", "json"), &stdout, &stderr)}
			r.stdout, r.stderr = stdout.String(), stderr.String()
			r.want(t, 10).errHas(t, "broken pipe")
			if len(r.stdout) != take || stdout.writes != 1 || strings.Count(r.stderr, "broken pipe") != 1 {
				t.Errorf("%v: %d writes, stdout %q, stderr %q", args, stdout.writes, r.stdout, r.stderr)
			}
		}
	}
	// What became of a change is told there too.
	stdout := takesOnce{take: 10}
	var stderr syncBuffer
	code := Run(t.Context(), []string{"write", f.addr, "@4/150/3", "--data", strings.Repeat("00", 32), "--yes", "--format", "json"}, &stdout, &stderr)
	result{code: code, stderr: stderr.String()}.want(t, 10).errHas(t, outcomeTexts["written"])
}

// takesOnce is a stdout that takes the first octets of the first write, fails, and would take
// all that comes after.
type takesOnce struct {
	syncBuffer
	take, writes int
}

func (w *takesOnce) Write(b []byte) (int, error) {
	w.writes++
	if w.writes > 1 {
		return w.syncBuffer.Write(b)
	}
	n, _ := w.syncBuffer.Write(b[:w.take])
	return n, errors.New("broken pipe")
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
