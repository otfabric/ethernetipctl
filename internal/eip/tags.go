// SPDX-License-Identifier: MIT

package eip

import (
	"context"
	"errors"
	"strings"
	"time"

	ethernetip "github.com/otfabric/go-ethernetip"
	"github.com/otfabric/go-ethernetip/logix"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// The outcomes of `tag read-many`; those of `tag write-many` are
// logix.Outcome's, with an underscore.
const (
	outcomeRead    = "read"
	outcomeRefused = "refused"
	outcomeFailed  = "failed"
)

// CheckTagReadMany validates `tag read-many`.
func CheckTagReadMany(tags []string) error {
	for _, tag := range tags {
		tp, err := checkTag(tag)
		if err != nil {
			return err
		}
		if tp.Bit >= 0 {
			return bitErr(tag)
		}
	}
	return nil
}

// TagReadMany runs `tag read-many`: one element of each tag, one outcome for
// each. It fails only when no tag was answered at all.
func (e Env) TagReadMany(ctx context.Context, host string, tags []string, cfg config.MessagingConfig) (*types.TagReadManyResult, error) {
	if err := CheckTagReadMany(tags); err != nil {
		return nil, err
	}
	s, lc, err := e.openLogix(ctx, host, cfg)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	names := make([]string, len(tags))
	for i, t := range tags {
		names[i] = strings.TrimSpace(t)
	}
	start := time.Now()
	rs, err := lc.ReadMany(ctx, names)
	r := &types.TagReadManyResult{Messaging: messaging(s, cfg), Count: len(rs), Tags: make([]types.TagReadItem, 0, len(rs)), RTTMs: ms(time.Since(start))}
	answered := false
	for _, x := range rs {
		it, ok := readItem(x, err)
		if it.Outcome != outcomeRead {
			r.Failed++
		}
		answered = answered || ok
		r.Tags = append(r.Tags, it)
	}
	if err != nil {
		if !answered {
			return nil, WrapError(err)
		}
		r.ExchangeError = types.InfoOf(WrapError(err))
	}
	return r, nil
}

// readItem renders the outcome of one tag of an exchange that ended with end, and reports
// whether the controller answered for it.
func readItem(x logix.Result, end error) (types.TagReadItem, bool) {
	it := types.TagReadItem{Tag: x.Tag, Outcome: outcomeRead}
	if x.Err == nil && x.Value.Count == 0 {
		x.Err = end // the exchange ended before this tag had an answer
	}
	if x.Err != nil {
		it.Error = types.InfoOf(WrapError(x.Err))
		if _, ok := errors.AsType[*ethernetip.CIPError](x.Err); ok {
			it.Outcome = outcomeRefused
			return it, true
		}
		it.Outcome = outcomeFailed
		return it, false
	}
	it.Type, it.Handle = typeName(x.Value)
	if it.Values = valuesOf(x.Value); it.Values == nil {
		it.Data = Hex(x.Value.Data)
	}
	return it, true
}

// CheckTagWriteMany validates `tag write-many` before anything is sent: all
// arguments, or none is written.
func CheckTagWriteMany(args []string, yes bool) ([]logix.TagWrite, []types.TagWriteItem, error) {
	writes := make([]logix.TagWrite, 0, len(args))
	items := make([]types.TagWriteItem, 0, len(args))
	seen := map[string]bool{}
	for _, a := range args {
		tag, rest, ok := strings.Cut(a, "=")
		typ, value, ok2 := strings.Cut(rest, ":")
		if !ok || !ok2 {
			return nil, nil, invalid(errs.CodeInvalidInput, "invalid argument %q: expected <tag>=<TYPE>:<value>[,<value>...], such as Count=DINT:42", a)
		}
		// Confirmed below, so that a missing --yes does not hide a mistake in
		// a later argument.
		tp, v, vals, err := CheckTagWrite(tag, config.TagWriteConfig{Type: typ, Value: value, ValueGiven: true, Yes: true})
		if err != nil {
			return nil, nil, err
		}
		if tp.Bit >= 0 {
			return nil, nil, invalid(errs.CodeInvalidPath, "%q names a bit: write it with tag write", tag)
		}
		name := strings.TrimSpace(tag)
		key := strings.ToLower(name)
		if seen[key] {
			return nil, nil, invalid(errs.CodeInvalidInput, "%q is given twice", name)
		}
		seen[key] = true
		it := types.TagWriteItem{Tag: name, Count: len(vals), Values: vals}
		it.Type, _ = typeName(v)
		writes, items = append(writes, logix.TagWrite{Tag: name, Value: v}), append(items, it)
	}
	return writes, items, confirm(yes, "tag write-many")
}

// TagWriteMany runs `tag write-many`: one outcome for each tag. No write is
// sent twice. It fails only when nothing was sent.
func (e Env) TagWriteMany(ctx context.Context, host string, args []string, cfg config.TagWriteManyConfig) (*types.TagWriteManyResult, error) {
	writes, items, err := CheckTagWriteMany(args, cfg.Yes)
	if err != nil {
		return nil, err
	}
	ch := e.watch()
	s, lc, err := e.openLogix(ctx, host, cfg.MessagingConfig)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	start, before := time.Now(), ch.packets.Load()
	rs, err := lc.WriteTags(ctx, writes)
	if err != nil && ch.packets.Load() == before {
		return nil, WrapError(err) // the library cannot tell, and has "unknown" for the tags
	}
	r := &types.TagWriteManyResult{Messaging: messaging(s, cfg.MessagingConfig), Count: len(items), Tags: items, RTTMs: ms(time.Since(start))}
	for i, x := range rs {
		items[i].Outcome = strings.ReplaceAll(x.Outcome.String(), " ", "_")
		if x.Outcome == logix.OutcomeWritten {
			continue
		}
		r.Failed++
		if x.Outcome != logix.OutcomeNotSent {
			e, _ := errs.As(WrapError(x.Err))
			if x.Outcome == logix.OutcomeUnknown {
				e = answered(e)
			}
			items[i].Error = types.InfoOf(e)
		}
	}
	if err != nil {
		r.ExchangeError = types.InfoOf(WrapError(err))
	}
	return r, nil
}

// ManyExit is the exit code of a result with one outcome per tag.
func ManyExit(v any) int {
	if m, ok := v.(interface{ FailedTags() int }); ok && m.FailedTags() > 0 {
		return errs.ExitPartial
	}
	return errs.ExitOK
}
