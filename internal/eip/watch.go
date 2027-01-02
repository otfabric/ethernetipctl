// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// The bounds of `tag watch`: what it may ask of a controller.
const (
	maxWatchTags     = 100
	minWatchInterval = 100 * time.Millisecond
)

// CheckTagWatch validates `tag watch`.
func CheckTagWatch(tags []string, cfg config.TagWatchConfig) error {
	switch {
	case len(tags) > maxWatchTags:
		return invalid(errs.CodeInvalidInput, "%d tags: tag watch takes at most %d", len(tags), maxWatchTags)
	case cfg.Interval < minWatchInterval:
		return invalid(errs.CodeInvalidValue, "invalid --interval %v: %v or more", cfg.Interval, minWatchInterval)
	case cfg.Duration < 0:
		return invalid(errs.CodeInvalidValue, "invalid --duration %v: 0 (until interrupted) or more", cfg.Duration)
	}
	return CheckTagReadMany(tags)
}

// errWatched ends a watch that has all its rounds.
var errWatched = errors.New("watched")

// watcher turns the rounds of a poll into records.
type watcher struct {
	cfg   config.TagWatchConfig
	write func(*types.TagWatchRound) error
	// The controller and the clock: a test has its own.
	read  func(context.Context, []logix.TagRead) ([]logix.Result, error)
	check func(context.Context) (bool, error)
	now   func() time.Time
	wait  func(context.Context, time.Duration) error

	told   bool // the controller tells changes of its tags
	last   []string
	start  time.Time
	round  uint64
	missed int // since the last record
	left   int // rounds left out, of all
	failed int // reads without a value, of all rounds
}

// TagWatch runs `tag watch`: it writes a record for each round until --count, --duration, a
// signal or a failure of an exchange as a whole. It returns the exit code of a completed
// stream.
func (e Env) TagWatch(ctx context.Context, host string, tags []string, cfg config.TagWatchConfig, write func(*types.TagWatchRound) error) (int, error) {
	if err := CheckTagWatch(tags, cfg); err != nil {
		return 0, err
	}
	s, lc, err := e.openLogix(ctx, host, cfg.MessagingConfig)
	if err != nil {
		return 0, err
	}
	closeSession := sync.OnceFunc(s.Close)
	defer closeSession()
	w := &watcher{cfg: cfg, write: write, read: lc.ReadTags, check: lc.CheckChanges, now: time.Now, wait: wait, last: make([]string, len(tags))}
	reads := make([]logix.TagRead, len(tags))
	for i, t := range tags {
		reads[i] = logix.TagRead{Tag: strings.TrimSpace(t), Count: 1}
	}
	if err = w.begin(ctx); !w.told {
		_, _ = fmt.Fprintln(e.Stderr, "The controller does not tell whether its tags change: a download is not reported.")
	}
	if err == nil {
		err = w.poll(ctx, reads)
	}
	// From here err tells whether a signal ended the watch: one that comes while the session
	// is closed changes nothing.
	closeSession()
	summary := fmt.Sprintf("%d round(s), %d left out, %d read(s) without a value\n", w.round, w.left, w.failed)
	if errors.Is(err, errNotTaken) {
		return notTaken(e.Stderr, summary), nil
	}
	_, _ = fmt.Fprint(e.Stderr, summary)
	switch {
	case errors.Is(err, errWatched) || errors.Is(err, context.Canceled) && !isOutput(err):
		if w.failed > 0 {
			return errs.ExitPartial, nil
		}
		return errs.ExitOK, nil
	default:
		return 0, WrapError(err)
	}
}

func isOutput(err error) bool {
	e, ok := errs.As(err)
	return ok && e.Kind == errs.KindOutput
}

// begin asks for the mark that the later questions compare with, and learns whether the
// controller has one.
func (w *watcher) begin(ctx context.Context) error {
	_, err := w.check(ctx)
	if w.told = !errors.Is(err, logix.ErrNoChangeMark); !w.told {
		return nil
	}
	if err != nil && ctx.Err() != nil {
		return ctx.Err() // whatever else it met
	}
	return err
}

// next writes the record of a round. The error it returns ends the watch.
func (w *watcher) next(ctx context.Context, r logix.Round) error {
	if ctx.Err() != nil {
		return ctx.Err() // ended in the middle of a round: it has no record
	}
	end, changed := r.Err, false
	if end == nil {
		if changed, end = w.changed(ctx); end != nil && ctx.Err() != nil {
			return ctx.Err() // so has one without the last of its answers
		}
	}
	w.round++
	w.missed += r.Missed
	w.left += r.Missed
	rec := &types.TagWatchRound{StartedAt: r.Time.UTC().Format("2006-01-02T15:04:05.000Z07:00"), Round: w.round, ControllerChanged: changed, Tags: []types.TagReadItem{}}
	for i, x := range r.Results {
		it, _ := readItem(x, r.Err)
		if it.Outcome != outcomeRead {
			w.failed++
			rec.Failed++
		}
		now := itemKey(&it, x)
		if !w.cfg.Changes || w.last[i] != now {
			rec.Tags = append(rec.Tags, it)
		}
		w.last[i] = now
	}
	if end != nil {
		rec.ExchangeError = types.InfoOf(WrapError(end))
	}
	if len(rec.Tags) > 0 || rec.ControllerChanged || end != nil {
		rec.Missed, w.missed = w.missed, 0
		if err := w.put(ctx, rec); err != nil {
			return err
		}
	}
	switch {
	case end != nil:
		return end
	case w.cfg.Count > 0 && w.round >= uint64(w.cfg.Count):
		return errWatched
	}
	return nil
}

// poll reads the tags at once and then at every multiple of the interval, until ctx ends or
// next returns an error. It is the loop of logix.Client.Poll with a deadline: a round is let
// in by the same look at the clock that is its start, so that none begins after --duration,
// however long the process stood still before. One that was let in is never cut short: a
// controller that stops to answer is an error, and not the end of the time.
func (w *watcher) poll(ctx context.Context, tags []logix.TagRead) error {
	var due time.Duration // when the next round is to begin, from the start of the first
	missed := 0
	for {
		began := w.now()
		if w.round == 0 {
			w.start = began
		}
		if w.over(began.Sub(w.start)) {
			return errWatched
		}
		r := logix.Round{Time: began, Missed: missed}
		r.Results, r.Err = w.read(ctx, tags)
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.next(ctx, r); err != nil {
			return err
		}
		// The next multiple of the interval that is still to come.
		due, missed = due+w.cfg.Interval, 0
		if late := w.now().Sub(w.start) - due; late > 0 {
			n := (late + w.cfg.Interval - 1) / w.cfg.Interval
			due, missed = due+n*w.cfg.Interval, int(n)
		}
		if w.over(due) {
			return errWatched
		}
		if err := w.wait(ctx, due-w.now().Sub(w.start)); err != nil {
			return err
		}
	}
}

// over tells whether a time from the start is not before the end that --duration sets.
func (w *watcher) over(at time.Duration) bool { return w.cfg.Duration > 0 && at >= w.cfg.Duration }

// wait waits for d, or for the end of ctx.
func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return ctx.Err()
	}
}

// put writes a record. An output that nobody reads holds the watch, but not its end: when a
// signal comes or --duration is over, the record has writeGrace left.
func (w *watcher) put(ctx context.Context, rec *types.TagWatchRound) error {
	if w.cfg.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, w.cfg.Duration-w.now().Sub(w.start))
		defer cancel()
	}
	var o output
	return o.write(ctx, func() error { return w.write(rec) })
}

// changed asks whether the controller's tags changed since the last round. When it cannot
// tell any more, as during a download, that is reported once.
func (w *watcher) changed(ctx context.Context) (bool, error) {
	was := w.told
	changed, err := w.check(ctx)
	if w.told = !errors.Is(err, logix.ErrNoChangeMark); !w.told {
		return was, nil
	}
	return changed, err
}

// itemKey is what counts as the value of a tag: its type and octets, or why it has none.
func itemKey(it *types.TagReadItem, x logix.Result) string {
	if it.Error != nil {
		return fmt.Sprint(it.Outcome, it.Error.Code, x.Err)
	}
	return fmt.Sprintf("%v %v %s", x.Value.Type, x.Value.Handle, hex.EncodeToString(x.Value.Data))
}
