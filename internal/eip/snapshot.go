// SPDX-License-Identifier: MIT

package eip

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/otfabric/go-ethernetip/l5x"
	"github.com/otfabric/go-ethernetip/logix"
	"github.com/otfabric/go-ethernetip/logixsnapshot"

	"github.com/otfabric/ethernetipctl/internal/config"
	"github.com/otfabric/ethernetipctl/internal/errs"
	"github.com/otfabric/ethernetipctl/internal/types"
)

// CheckSnapshotTake validates `snapshot take` before anything is read.
func CheckSnapshotTake(tags []string, cfg config.SnapshotTakeConfig) error {
	if cfg.Output == "" {
		return invalid(errs.CodeInvalidValue, "invalid --output %q: a file, or - for stdout", cfg.Output)
	}
	if err := CheckTagReadMany(tags); err != nil {
		return err
	}
	if len(tags) > logixsnapshot.MaxTags {
		return invalid(errs.CodeSnapshotLimit, "%d tags: a snapshot has at most %d", len(tags), logixsnapshot.MaxTags)
	}
	if cfg.Output == "-" {
		return nil
	}
	if cfg.Project != "" && sameFile(cfg.Project, cfg.Output) {
		return invalid(errs.CodeInvalidFlagCombination, "--output %s is the project itself: --force does not replace it", cfg.Output)
	}
	return checkNew(cfg.Output, cfg.Force)
}

// SnapshotTake reads the tags and returns the file and the result about it, without what
// is only known of a written file.
func (e Env) SnapshotTake(ctx context.Context, host string, tags []string, cfg config.SnapshotTakeConfig) ([]byte, *types.SnapshotTakeResult, error) {
	if err := CheckSnapshotTake(tags, cfg); err != nil {
		return nil, nil, err
	}
	var p *l5x.Project
	if cfg.Project != "" {
		var err error
		if p, err = ReadProject(cfg.Project); err != nil {
			return nil, nil, err
		}
	}
	s, m, err := e.takeSnapshot(ctx, host, tags, p, cfg.MessagingConfig)
	if err != nil {
		return nil, nil, err
	}
	var b bytes.Buffer
	if err := s.Write(&b); err != nil {
		return nil, nil, snapshotErr("", err)
	}
	r := &types.SnapshotTakeResult{Messaging: *m, SnapshotInfo: snapshotInfo(s)}
	if r.Tags, r.Failed, err = snapshotTags(s); err != nil {
		return nil, nil, err
	}
	return b.Bytes(), r, nil
}

// SnapshotTakeFile runs `snapshot take` with a file as output. The file is written when all
// of it was read, and then in one step.
func (e Env) SnapshotTakeFile(ctx context.Context, host string, tags []string, cfg config.SnapshotTakeConfig) (*types.SnapshotTakeResult, error) {
	data, r, err := e.SnapshotTake(ctx, host, tags, cfg)
	if err != nil {
		return nil, err
	}
	f, err := WriteOutput(cfg.Output, "snapshot", data, cfg.Force)
	if err != nil {
		return nil, err
	}
	r.FileResult = *f
	return r, nil
}

func (e Env) takeSnapshot(ctx context.Context, host string, tags []string, p *l5x.Project, mc config.MessagingConfig) (*logixsnapshot.Snapshot, *types.Messaging, error) {
	s, _, err := e.openLogix(ctx, host, mc)
	if err != nil {
		return nil, nil, err
	}
	defer s.Close()
	opts := logixsnapshot.Options{Project: p}
	if mc.Connected {
		opts.Client = []logix.ClientOption{logix.WithMaxData(connectedMaxData)}
	}
	for _, t := range tags {
		opts.Tags = append(opts.Tags, strings.TrimSpace(t))
	}
	snap, err := logixsnapshot.Take(ctx, s.Doer(), opts)
	if err != nil {
		return nil, nil, snapshotErr("", err)
	}
	m := messaging(s, mc)
	return snap, &m, nil
}

// snapshotErr classifies an error of package logixsnapshot; path is "" for a controller.
func snapshotErr(path string, err error) error {
	code := ""
	switch {
	case errors.Is(err, logixsnapshot.ErrVersion):
		code = errs.CodeUnsupportedSnapshot
	case errors.Is(err, logixsnapshot.ErrLimit):
		code = errs.CodeSnapshotLimit
	case path != "" && errors.Is(err, logixsnapshot.ErrFormat):
		code = errs.CodeInvalidSnapshot
	case path != "":
		// The file was opened and cannot be read: a directory, a failing disk.
		code = errs.CodeInputFileOpenFailed
	case errors.Is(err, logix.ErrChanged):
		// Before the CIP status that may come with it.
		return errs.New(errs.KindProtocol, errs.CodeControllerChanged, fmt.Sprintf("the controller changed, run it again: %s", snapshotText(err)), err)
	default:
		return WrapError(err)
	}
	if path != "" {
		return errs.InvalidInput(code, fmt.Sprintf("%s: %s", path, snapshotText(err)), err)
	}
	return errs.InvalidInput(code, snapshotText(err), err)
}

// snapshotText is an error of the library without the names of its packages.
func snapshotText(err error) string {
	return strings.NewReplacer("logixsnapshot: ", "", "logix: ", "", "ethernetip: ", "").Replace(err.Error())
}

// ReadSnapshot reads and checks a snapshot, and returns the hash of the file.
func ReadSnapshot(path string) (*logixsnapshot.Snapshot, *types.SnapshotFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, errs.InvalidInput(errs.CodeInputFileOpenFailed, fmt.Sprintf("cannot open %s: %v", path, err), err)
	}
	defer func() { _ = f.Close() }()
	sum := sha256.New()
	s, err := logixsnapshot.Parse(io.TeeReader(f, sum))
	if err != nil {
		return nil, nil, snapshotErr(path, err)
	}
	return s, &types.SnapshotFile{File: path, SHA256: hex.EncodeToString(sum.Sum(nil))}, nil
}

// SnapshotInspect runs `snapshot inspect`.
func SnapshotInspect(path string) (*types.SnapshotInspectResult, error) {
	s, f, err := ReadSnapshot(path)
	if err != nil {
		return nil, err
	}
	r := &types.SnapshotInspectResult{SnapshotFile: *f, SnapshotInfo: snapshotInfo(s)}
	if r.Tags, r.Failed, err = snapshotTags(s); err != nil {
		return nil, err
	}
	return r, nil
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000Z") }

func snapshotInfo(s *logixsnapshot.Snapshot) types.SnapshotInfo {
	i := types.SnapshotInfo{Version: logixsnapshot.Version, Started: stamp(s.Started), Finished: stamp(s.Finished), Changes: "not-told", Count: len(s.Tags)}
	if s.ChangesTold {
		i.Changes = "none"
	}
	if c := s.Controller; c != nil {
		i.Controller = &types.SnapshotController{Vendor: c.Vendor, DeviceType: c.DeviceType, ProductCode: c.ProductCode,
			Revision: fmt.Sprintf("%d.%d", c.Major, c.Minor), Serial: fmt.Sprintf("0x%08X", c.Serial), Name: c.Name}
	}
	if p := s.Project; p != nil {
		i.Project = &types.SnapshotProject{Fingerprint: p.Fingerprint, Complete: p.Complete}
	}
	return i
}

// snapshotTags lists the tags of a snapshot, and counts those that were not read in full.
func snapshotTags(s *logixsnapshot.Snapshot) ([]types.SnapshotTag, int, error) {
	out, failed := make([]types.SnapshotTag, 0, len(s.Tags)), 0
	// Beside itself, a snapshot differs only in what it could not read.
	self, err := logixsnapshot.Compare(s, s)
	if err != nil {
		return nil, 0, snapshotErr("", err)
	}
	for i := range s.Tags {
		t := &s.Tags[i]
		x := types.SnapshotTag{Name: t.Name, Type: t.Type, Dims: ints(t.Dims), Access: logixAccessName(t.Access), State: string(t.State()),
			From: stamp(t.From), To: stamp(t.To), Unreadable: []types.SnapshotUnreadable{}}
		if t.State() != logixsnapshot.StateRead {
			failed++
		}
		for _, d := range self.Tags[i].Differences {
			if d.Code == logixsnapshot.DiffUnreadable || d.Code == logixsnapshot.DiffListed {
				x.Unreadable = append(x.Unreadable, types.SnapshotUnreadable{Name: d.Path, Reason: d.Before})
			}
		}
		if p := t.Project; p != nil {
			x.Project = &types.SnapshotTagProject{Outcome: p.Outcome, Codes: append([]string{}, p.Codes...)}
		}
		out = append(out, x)
	}
	return out, failed, nil
}

func logixAccessName(a logix.ExternalAccess) string { return accessWord(a.String()) }

// CheckSnapshotCompare validates `snapshot compare`: one other snapshot, or a controller.
func CheckSnapshotCompare(args []string, cfg config.SnapshotCompareConfig, routed bool) error {
	switch controller := strings.TrimSpace(cfg.Controller) != ""; {
	case controller && len(args) > 1:
		return invalid(errs.CodeInvalidFlagCombination, "compare with %q or with --controller, not with both", args[1])
	case !controller && len(args) < 2:
		return errs.New(errs.KindUsage, errs.CodeInvalidInput, "nothing to compare with: give a second snapshot, or --controller <host[:port]>", nil)
	case !controller && routed:
		return invalid(errs.CodeInvalidFlagCombination, "--route and --connected need --controller")
	}
	return nil
}

// SnapshotCompare runs `snapshot compare`. It writes nothing to a controller.
func (e Env) SnapshotCompare(ctx context.Context, args []string, cfg config.SnapshotCompareConfig) (*types.SnapshotCompareResult, error) {
	before, f, err := ReadSnapshot(args[0])
	if err != nil {
		return nil, err
	}
	r := &types.SnapshotCompareResult{Before: types.SnapshotSource{SnapshotFile: f, SnapshotInfo: snapshotInfo(before)}}
	var after *logixsnapshot.Snapshot
	if len(args) > 1 {
		if after, f, err = ReadSnapshot(args[1]); err != nil {
			return nil, err
		}
		r.After.SnapshotFile = f
	} else {
		names := make([]string, len(before.Tags))
		for i := range before.Tags {
			names[i] = before.Tags[i].Name
		}
		if err := CheckTagReadMany(names); err != nil {
			return nil, err
		}
		if after, r.After.Messaging, err = e.takeSnapshot(ctx, strings.TrimSpace(cfg.Controller), names, nil, cfg.MessagingConfig); err != nil {
			return nil, err
		}
	}
	r.After.SnapshotInfo = snapshotInfo(after)
	c, err := logixsnapshot.Compare(before, after)
	if err != nil {
		return nil, snapshotErr("", err)
	}
	r.Outcome, r.Schema, r.Values = string(c.Outcome), c.Schema.String(), c.Values.String()
	r.Identity, r.Project = c.Identity.String(), c.Project.String()
	r.Types = make([]types.SnapshotTypeDiff, 0, len(c.Types))
	for _, t := range c.Types {
		r.Types = append(r.Types, types.SnapshotTypeDiff{Name: t.Name, Differences: differences(t.Differences)})
	}
	r.Tags = make([]types.SnapshotTagDiff, 0, len(c.Tags))
	r.Summary = map[string]int{}
	for _, o := range snapshotOutcomes {
		r.Summary[string(o)] = 0
	}
	for i := range c.Tags {
		t := &c.Tags[i]
		r.Summary[string(t.Outcome)]++
		r.Tags = append(r.Tags, types.SnapshotTagDiff{Name: t.Name, Outcome: string(t.Outcome), Schema: t.Schema.String(), Values: t.Values.String(), Differences: differences(t.Differences)})
	}
	return r, nil
}

var snapshotOutcomes = []logixsnapshot.Outcome{logixsnapshot.OutcomeEqual, logixsnapshot.OutcomeChanged, logixsnapshot.OutcomeIncompatible,
	logixsnapshot.OutcomeMissing, logixsnapshot.OutcomeAdded, logixsnapshot.OutcomeUnreadable, logixsnapshot.OutcomeIndeterminate}

func differences(ds []logixsnapshot.Difference) []types.SnapshotDifference {
	out := make([]types.SnapshotDifference, 0, len(ds))
	for _, d := range ds {
		if d.Code == logixsnapshot.DiffAccess {
			d.Before, d.After = accessWord(d.Before), accessWord(d.After)
		}
		out = append(out, types.SnapshotDifference{Code: d.Code, Name: d.Path, Before: d.Before, After: d.After})
	}
	return out
}

// SnapshotCompareExit returns what makes the exit code of `snapshot compare`: 0 when every
// tag is equal, or with --schema-only when the types are compatible.
func SnapshotCompareExit(cfg config.SnapshotCompareConfig) func(any) int {
	return func(v any) int {
		r, ok := v.(*types.SnapshotCompareResult)
		if ok && (r.Outcome == string(logixsnapshot.OutcomeEqual) || cfg.SchemaOnly && r.Schema == logixsnapshot.SchemaCompatible.String()) {
			return errs.ExitOK
		}
		return errs.ExitFindings
	}
}
