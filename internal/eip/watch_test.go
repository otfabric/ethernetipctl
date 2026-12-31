// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/types"
)

const msec = time.Millisecond

// watchRun is a watch by a clock of its own: nothing in it depends on the machine.
type watchRun struct {
	reads []time.Duration // how long each read takes, 1 ms after the last of them
	halts map[int]time.Duration
	fails int // the read that has no answer, from 1
}

// run gives when each round began, with the rounds missed before it, the total left out,
// and the error that ended the watch.
func (x watchRun) run(t *testing.T, cfg config.TagWatchConfig) (rounds string, left int, err error) {
	t.Helper()
	zero := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clock, waits, reads := zero, 0, 0
	var out []string
	w := &watcher{cfg: cfg, last: make([]string, 1), told: true,
		now: func() time.Time { return clock },
		read: func(context.Context, []logix.TagRead) ([]logix.Result, error) {
			if d := clock.Sub(zero); cfg.Duration > 0 && d >= cfg.Duration {
				t.Errorf("a round began %v after the start, and the watch is for %v", d, cfg.Duration)
			}
			took := msec
			if reads < len(x.reads) {
				took = x.reads[reads]
			}
			reads++
			clock = clock.Add(took)
			v := logix.Value{Type: cip.TypeDINT, Count: 1, Data: []byte{1, 0, 0, 0}}
			if reads == x.fails {
				return []logix.Result{{Err: ethernetip.ErrTimeout}}, ethernetip.ErrTimeout
			}
			return []logix.Result{{Value: v}}, nil
		},
		check: func(context.Context) (bool, error) { return false, nil },
		wait: func(_ context.Context, d time.Duration) error {
			if d < 0 {
				t.Errorf("a wait of %v", d)
			}
			waits++
			clock = clock.Add(d + x.halts[waits]) // the process stands still after the timer fired
			return nil
		},
		write: func(r *types.TagWatchRound) error {
			at, err := time.Parse(time.RFC3339, r.StartedAt)
			if err != nil {
				t.Error(err)
			}
			out = append(out, fmt.Sprintf("%d/%d", at.Sub(zero).Milliseconds(), r.Missed))
			return nil
		},
	}
	err = w.poll(t.Context(), []logix.TagRead{{Tag: "A", Count: 1}})
	return strings.Join(out, " "), w.left, err
}

// No round begins after --duration, also when the process stood still between the decision
// to go on and the round. One that began in time is finished. What was left out before a
// round is counted with it.
func TestWatchDuration(t *testing.T) {
	for name, tc := range map[string]struct {
		run      watchRun
		count    uint32
		duration time.Duration
		rounds   string
		left     int
		wantErr  error
	}{
		"in time":                       {watchRun{}, 0, 400 * msec, "0/0 100/0 200/0 300/0", 0, errWatched},
		"not a multiple":                {watchRun{}, 0, 250 * msec, "0/0 100/0 200/0", 0, errWatched},
		"shorter than the interval":     {watchRun{}, 0, msec, "0/0", 0, errWatched},
		"a halt across the end":         {watchRun{halts: map[int]time.Duration{3: 100 * msec}}, 0, 400 * msec, "0/0 100/0 200/0", 0, errWatched},
		"a halt far across the end":     {watchRun{halts: map[int]time.Duration{1: time.Hour}}, 0, 400 * msec, "0/0", 0, errWatched},
		"a halt until just before":      {watchRun{halts: map[int]time.Duration{3: 99 * msec}}, 0, 400 * msec, "0/0 100/0 200/0 399/0", 0, errWatched},
		"a halt within":                 {watchRun{halts: map[int]time.Duration{1: 150 * msec}}, 0, 500 * msec, "0/0 250/0 300/1 400/0", 1, errWatched},
		"a slow round":                  {watchRun{reads: []time.Duration{250 * msec}}, 0, 500 * msec, "0/0 300/2 400/0", 2, errWatched},
		"a round that ends after":       {watchRun{reads: []time.Duration{msec, 900 * msec}}, 0, 400 * msec, "0/0 100/0", 0, errWatched},
		"no answer until after the end": {watchRun{reads: []time.Duration{msec, 900 * msec}, fails: 2}, 0, 400 * msec, "0/0 100/0", 0, ethernetip.ErrTimeout},
		"count comes first":             {watchRun{}, 2, 400 * msec, "0/0 100/0", 0, errWatched},
		"no duration":                   {watchRun{halts: map[int]time.Duration{1: time.Hour}}, 3, 0, "0/0 3600100/0 3600200/36000", 36000, errWatched},
	} {
		t.Run(name, func(t *testing.T) {
			rounds, left, err := tc.run.run(t, config.TagWatchConfig{Interval: 100 * msec, Count: tc.count, Duration: tc.duration})
			if rounds != tc.rounds || left != tc.left || !errors.Is(err, tc.wantErr) {
				t.Errorf("%s, %d left out, %v\nwant %s, %d, %v", rounds, left, err, tc.rounds, tc.left, tc.wantErr)
			}
		})
	}
}

// The wait between two rounds ends with the context.
func TestWatchWait(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if err := wait(t.Context(), 0); err != nil {
		t.Error(err)
	}
}
