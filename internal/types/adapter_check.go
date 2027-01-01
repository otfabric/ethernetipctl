// SPDX-License-Identifier: MIT

package types

import (
	"fmt"
	"strconv"
	"strings"
)

// Outcomes of AdapterCheckResult.
const (
	// AdapterReady: everything is served but safety parts, which never are.
	AdapterReady = "ready"
	// AdapterIncomplete: the adapter can serve the project, but not all of it.
	AdapterIncomplete = "incomplete"
)

// AdapterCheckResult is the result of `adapter --check`.
type AdapterCheckResult struct {
	ProjectSource
	// Outcome is "ready" or "incomplete". What cannot be served at all is an error.
	Outcome string `json:"outcome"`
	// Served are the full names of the tags, those that no client may access included.
	Served []string `json:"served"`
	// LeftOut counts the findings that a client does not find.
	LeftOut int `json:"left_out"`
	// Safety counts those of them that are safety parts: they do not make the outcome
	// "incomplete".
	Safety   int              `json:"safety_left_out"`
	Findings []AdapterFinding `json:"findings"`
	// Clients are the addresses and networks let in; AnyClient says that all are.
	Clients   []string `json:"clients"`
	AnyClient bool     `json:"any_client"`
	Steps     int      `json:"steps"`
	Faults    int      `json:"faults"`
}

// AdapterFinding is something of a project that the simulated controller does not have
// (LeftOut), or has in another way than the project tells.
type AdapterFinding struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	LeftOut bool   `json:"left_out"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

// LeftOutText says how much is left out, and how much of it because it is safety.
func (r *AdapterCheckResult) LeftOutText() string {
	s := strconv.Itoa(r.LeftOut) + " left out"
	if r.Safety > 0 {
		s += fmt.Sprintf(" (%d safety)", r.Safety)
	}
	return s
}

func (f *AdapterFinding) level() string {
	if f.LeftOut {
		return "left-out"
	}
	return "note"
}

// MarshalTextOutput implements format.TextMarshaler.
func (r *AdapterCheckResult) MarshalTextOutput() (string, error) {
	var b strings.Builder
	clients := strings.Join(r.Clients, " ")
	if r.AnyClient {
		clients = "every client"
	}
	_, _ = fmt.Fprintf(&b, "%s: %s, %s: %d tag(s) served, %s, %d note(s)\n", printable(r.File), extent(r.Complete), r.Outcome, len(r.Served), r.LeftOutText(), len(r.Findings)-r.LeftOut)
	_, _ = fmt.Fprintf(&b, "  lets in %s; %d step(s), %d fault(s)\n", clients, r.Steps, r.Faults)
	for i := range r.Findings {
		f := &r.Findings[i]
		_, _ = fmt.Fprintf(&b, "  %-8s line %-6d %-10s %s %s: %s\n", f.level(), f.Line, f.Code, f.Kind, printable(f.Name), printable(f.Message))
	}
	return b.String(), nil
}

// TableHeaders implements format.TableMarshaler.
func (r *AdapterCheckResult) TableHeaders() []string {
	return []string{"LEVEL", "LINE", "CODE", "KIND", "NAME", "MESSAGE"}
}

// TableRows implements format.TableMarshaler.
func (r *AdapterCheckResult) TableRows() [][]string {
	rows := make([][]string, 0, len(r.Findings))
	for i := range r.Findings {
		f := &r.Findings[i]
		rows = append(rows, []string{f.level(), strconv.Itoa(f.Line), f.Code, f.Kind, printable(f.Name), printable(f.Message)})
	}
	return rows
}
