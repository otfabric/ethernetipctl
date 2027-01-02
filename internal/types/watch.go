// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strconv"

	"github.com/otfabric/ethernetipctl/internal/format"
)

// TagWatchRound is one record of `tag watch`.
type TagWatchRound struct {
	// StartedAt is when the round began, by the clock of this computer.
	StartedAt string `json:"started_at"`
	// Round counts all rounds from 1, those without a record too.
	Round uint64 `json:"round"`
	// Missed is how many rounds were left out since the last record because one before took
	// longer than the interval.
	Missed int `json:"missed"`
	// ControllerChanged says that the controller reports a change of its tags since the round
	// before, or stopped telling.
	ControllerChanged bool `json:"controller_changed"`
	// Failed counts the tags of the round that were not read, also when --changes leaves
	// them out of Tags.
	Failed int           `json:"failed"`
	Tags   []TagReadItem `json:"tags"`
	// ExchangeError is why the round ended early. The watch ends with it.
	ExchangeError *ErrorInfo `json:"exchange_error,omitempty"`
}

// WriteText implements format.TextMarshaler.
func (r *TagWatchRound) WriteText(b format.TextWriter) {
	_, _ = fmt.Fprintf(b, "%s round %d", r.StartedAt, r.Round)
	if r.Missed > 0 {
		_, _ = fmt.Fprintf(b, ", %d missed", r.Missed)
	}
	if r.ControllerChanged {
		_, _ = b.WriteString(", the tags of the controller changed")
	}
	_ = b.WriteByte('\n')
	for i := range r.Tags {
		r.Tags[i].writeLine(b)
	}
	exchangeLine(b, r.ExchangeError)
}

// TableHeaders implements format.TableMarshaler.
func (r *TagWatchRound) TableHeaders() []string {
	return []string{"STARTED_AT", "ROUND", "TAG", "OUTCOME", "TYPE", "VALUE"}
}

// TableRows implements format.TableMarshaler.
func (r *TagWatchRound) TableRows(row func(cells ...string)) {
	for _, it := range r.Tags {
		row(r.StartedAt, strconv.FormatUint(r.Round, 10), it.Tag, it.Outcome, dash(it.Type), it.valueText())
	}
	if r.ControllerChanged {
		row(r.StartedAt, strconv.FormatUint(r.Round, 10), "-", "controller_changed", "-", "-")
	}
	if r.ExchangeError != nil {
		row(r.StartedAt, strconv.FormatUint(r.Round, 10), "-", "ended", "-", printable(r.ExchangeError.Message))
	}
}
