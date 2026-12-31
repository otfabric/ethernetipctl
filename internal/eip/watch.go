// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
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
	cfg    config.TagWatchConfig
	write  func(*types.TagWatchRound) error
	lc     *logix.Client
	told   bool // the controller tells changes of its tags
	last   []string
	round  uint64
	missed int // since the last record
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
	defer s.Close()
	if cfg.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Duration)
		defer cancel()
	}
	w := &watcher{cfg: cfg, write: write, lc: lc, told: true, last: make([]string, len(tags))}
	reads := make([]logix.TagRead, len(tags))
	for i, t := range tags {
		reads[i] = logix.TagRead{Tag: strings.TrimSpace(t), Count: 1}
	}
	if _, err = lc.CheckChanges(ctx); errors.Is(err, logix.ErrNoChangeMark) {
		w.told, err = false, nil
		_, _ = fmt.Fprintln(e.Stderr, "The controller does not tell whether its tags change: a download is not reported.")
	}
	if err == nil {
		err = lc.Poll(ctx, cfg.Interval, reads, func(r logix.Round) error { return w.next(ctx, r) })
	}
	_, _ = fmt.Fprintf(e.Stderr, "%d round(s), %d read(s) without a value\n", w.round, w.failed)
	switch {
	case errors.Is(err, errWatched) || ctx.Err() != nil && !isOutput(err):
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

// next writes the record of a round. The error it returns ends the watch.
func (w *watcher) next(ctx context.Context, r logix.Round) error {
	if ctx.Err() != nil {
		return ctx.Err() // ended in the middle of a round: it has no record
	}
	w.round++
	w.missed += r.Missed
	rec := &types.TagWatchRound{StartedAt: r.Time.UTC().Format("2006-01-02T15:04:05.000Z07:00"), Round: w.round, Tags: []types.TagReadItem{}}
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
	end := r.Err
	if end == nil {
		rec.ControllerChanged, end = w.changed(ctx)
		if end != nil && ctx.Err() != nil {
			end = ctx.Err()
		}
	}
	if end != nil {
		rec.ExchangeError = types.InfoOf(WrapError(end))
	}
	if len(rec.Tags) > 0 || rec.ControllerChanged || end != nil {
		rec.Missed, w.missed = w.missed, 0
		if err := w.write(rec); err != nil {
			return errs.Output(errs.CodeOutputWriteFailed, err)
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

// changed asks whether the controller's tags changed since the last round. When it cannot
// tell any more, as during a download, that is reported once.
func (w *watcher) changed(ctx context.Context) (bool, error) {
	was := w.told
	changed, err := w.lc.CheckChanges(ctx)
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
