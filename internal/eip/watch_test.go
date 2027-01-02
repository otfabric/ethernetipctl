// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/cip"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/server"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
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

// A round that a signal ends has no record and is not counted, also when its values are
// there and the question whether the controller's tags changed has no answer yet: an
// exchange_error is for a failure, which the exit code has too. A round that is complete
// has its record.
func TestWatchInterruptedRound(t *testing.T) {
	for name, tc := range map[string]struct {
		inRead, answered bool
		rounds           int
	}{
		"while it reads":            {inRead: true},
		"while it asks":             {},
		"after the last answer":     {answered: true, rounds: 1},
		"as the connection is lost": {inRead: true, answered: true},
	} {
		for _, changes := range []bool{false, true} {
			t.Run(fmt.Sprint(name, " ", changes), func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				records := 0
				w := &watcher{cfg: config.TagWatchConfig{Interval: 100 * msec, Changes: changes}, last: make([]string, 1), told: true, now: time.Now, wait: wait}
				w.read = func(context.Context, []logix.TagRead) ([]logix.Result, error) {
					if tc.inRead {
						cancel()
						err := ethernetip.ErrConnectionLost
						if !tc.answered {
							err = ctx.Err()
						}
						return []logix.Result{{Err: err}}, err
					}
					return []logix.Result{{Value: logix.Value{Type: cip.TypeDINT, Count: 1, Data: []byte{1, 0, 0, 0}}}}, nil
				}
				w.check = func(context.Context) (bool, error) {
					cancel()
					if tc.answered {
						return false, nil
					}
					return false, ctx.Err()
				}
				w.write = func(r *types.TagWatchRound) error {
					records++
					if r.ExchangeError != nil {
						t.Errorf("a record with %+v", *r.ExchangeError)
					}
					return nil
				}
				err := w.poll(ctx, []logix.TagRead{{Tag: "A", Count: 1}})
				if !errors.Is(err, context.Canceled) || records != tc.rounds || w.round != uint64(tc.rounds) || w.failed != 0 {
					t.Errorf("%v, %d records, %d rounds, %d without a value; want %d rounds", err, records, w.round, w.failed, tc.rounds)
				}
			})
		}
	}
}

// When the question whether the controller's tags changed has no answer, its round counts
// and has a record with the values and that failure, which ends the watch.
func TestWatchFailedQuestion(t *testing.T) {
	var recs []types.TagWatchRound
	w := &watcher{cfg: config.TagWatchConfig{Interval: 100 * msec}, last: make([]string, 1), told: true, now: time.Now, wait: wait,
		read: func(context.Context, []logix.TagRead) ([]logix.Result, error) {
			return []logix.Result{{Value: logix.Value{Type: cip.TypeDINT, Count: 1, Data: []byte{1, 0, 0, 0}}}}, nil
		},
		check: func(context.Context) (bool, error) { return false, ethernetip.ErrTimeout },
		write: func(r *types.TagWatchRound) error { recs = append(recs, *r); return nil },
	}
	if err := w.poll(t.Context(), []logix.TagRead{{Tag: "A", Count: 1}}); !errors.Is(err, ethernetip.ErrTimeout) {
		t.Error(err)
	}
	if len(recs) != 1 || w.round != 1 || w.failed != 0 {
		t.Fatalf("%d records, %d rounds, %d without a value", len(recs), w.round, w.failed)
	}
	if e := recs[0].ExchangeError; e == nil || e.Code != errs.CodeRequestTimeout || len(recs[0].Tags) != 1 || recs[0].Tags[0].Outcome != outcomeRead {
		t.Errorf("%+v", recs[0])
	}
}

// The first question settles whether later ones have a use. A signal in it ends the watch
// as one, also when the connection was lost with it.
func TestWatchBegin(t *testing.T) {
	for name, tc := range map[string]struct {
		err, want error
		signal    bool
		told      bool
	}{
		"answered":                 {nil, nil, false, true},
		"no mark":                  {fmt.Errorf("x: %w", logix.ErrNoChangeMark), nil, false, false},
		"no answer":                {ethernetip.ErrTimeout, ethernetip.ErrTimeout, false, true},
		"a signal":                 {context.Canceled, context.Canceled, true, true},
		"a signal and a failure":   {ethernetip.ErrConnectionLost, context.Canceled, true, true},
		"a signal after an answer": {nil, nil, true, true},
	} {
		ctx, cancel := context.WithCancel(t.Context())
		w := &watcher{check: func(context.Context) (bool, error) {
			if tc.signal {
				cancel()
			}
			return false, tc.err
		}}
		if err := w.begin(ctx); !errors.Is(err, tc.want) || w.told != tc.told {
			t.Errorf("%s: %v, told %v", name, err, w.told)
		}
		cancel()
	}
}

// A failure that ended the watch stays one when a signal comes after it, while the
// session is closed: it has its exit code and its error object. A signal that ended it
// is no failure, whatever it met.
func TestWatchSignalAfterAFailure(t *testing.T) {
	for _, fails := range []bool{true, false} {
		ts := logix.NewTagServer()
		if err := ts.AddTag("A", cip.TypeDINT); err != nil {
			t.Fatal(err)
		}
		srv, err := server.New(server.WithIOAddress("127.0.0.1:0"))
		if err != nil {
			t.Fatal(err)
		}
		ts.Attach(srv)
		addr := serve(t, srv)
		ctx, cancel := context.WithCancel(t.Context())
		e := Env{Global: config.NewGlobal(), Stderr: io.Discard}
		code, err := e.TagWatch(ctx, addr, []string{"A"}, config.TagWatchConfig{Interval: 100 * msec}, func(r *types.TagWatchRound) error {
			switch {
			case r.ExchangeError != nil || !fails:
				cancel()
			case r.Round == 1:
				return srv.Close()
			}
			return nil
		})
		x, isErr := errs.As(err)
		if fails && (!isErr || x.Kind != errs.KindTransport) || !fails && (err != nil || code != errs.ExitOK) {
			t.Errorf("fails %v: exit %d, %v", fails, code, err)
		}
		cancel()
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
