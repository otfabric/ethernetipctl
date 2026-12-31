// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strconv"
	"strings"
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

// MarshalTextOutput implements format.TextMarshaler.
func (r *TagWatchRound) MarshalTextOutput() (string, error) {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "%s round %d", r.StartedAt, r.Round)
	if r.Missed > 0 {
		_, _ = fmt.Fprintf(&b, ", %d missed", r.Missed)
	}
	if r.ControllerChanged {
		b.WriteString(", the tags of the controller changed")
	}
	b.WriteByte('\n')
	for _, it := range r.Tags {
		_, _ = fmt.Fprintf(&b, "  %-24s %-8s %-8s %s\n", it.Tag, it.Outcome, dash(it.Type), it.valueText())
	}
	exchangeLine(&b, r.ExchangeError)
	return b.String(), nil
}

// TableHeaders implements format.TableMarshaler.
func (r *TagWatchRound) TableHeaders() []string {
	return []string{"STARTED_AT", "ROUND", "TAG", "OUTCOME", "TYPE", "VALUE"}
}

// TableRows implements format.TableMarshaler.
func (r *TagWatchRound) TableRows() [][]string {
	rows := make([][]string, 0, len(r.Tags)+2)
	for _, it := range r.Tags {
		rows = append(rows, []string{r.StartedAt, strconv.FormatUint(r.Round, 10), it.Tag, it.Outcome, dash(it.Type), it.valueText()})
	}
	if r.ControllerChanged {
		rows = append(rows, []string{r.StartedAt, strconv.FormatUint(r.Round, 10), "-", "controller_changed", "-", "-"})
	}
	if r.ExchangeError != nil {
		rows = append(rows, []string{r.StartedAt, strconv.FormatUint(r.Round, 10), "-", "ended", "-", printable(r.ExchangeError.Message)})
	}
	return rows
}
