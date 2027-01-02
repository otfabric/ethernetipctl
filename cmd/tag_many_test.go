// SPDX-License-Identifier: MIT

package cmd

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/otfabric/go-ethernetip/logix"
)

// outcomes returns the outcome of each tag of a read-many or write-many result.
func outcomes(t *testing.T, m map[string]any) string {
	t.Helper()
	var out []string
	for _, x := range m["tags"].([]any) {
		out = append(out, x.(map[string]any)["outcome"].(string))
	}
	return strings.Join(out, " ")
}

func TestTagReadMany(t *testing.T) {
	f := startFixture(t)
	f.run(t, "tag", "read-many", "ADDR", "Count", "Values[2]", "Name").want(t, 0).has(t, "3 of 3 tags read", "Count                    read     DINT     42", `"line 1"`)
	r := f.run(t, "tag", "read-many", "ADDR", "Count", "Nope", "Motors[1]", "Program:Main.Local", "--format", "json", "--route", "1/0", "--connected").want(t, 7)
	m := r.json(t)
	if got := outcomes(t, m); got != "read refused read read" || m["count"] != 4.0 || m["failed"] != 1.0 || m["exchange_error"] != nil {
		t.Errorf("%s %v", got, m)
	}
	tags := m["tags"].([]any)
	if e := tags[1].(map[string]any)["error"].(map[string]any); e["kind"] != "refused" || e["code"] != "path_destination_unknown" || e["cip_status"] != 5.0 {
		t.Errorf("error of the unknown tag: %v", e)
	}
	if s := tags[2].(map[string]any); s["type"] != "struct" || s["handle"] != float64(0xBEEF) || len(s["data"].(string)) != 2*112 {
		t.Errorf("a structure: %v", s)
	}
	f.run(t, "tag", "read-many", "ADDR", "Count", "Nope", "--format", "table").want(t, 7).has(t, "OUTCOME", "refused  -", "42")
	// Every tag refused is still a result.
	f.run(t, "tag", "read-many", "ADDR", "Nope").want(t, 7).has(t, "0 of 1 tags read")
	for _, args := range [][]string{{"Bad Name"}, {"Count", "Flags.5"}, {"Count", "--route", "x"}} {
		f.run(t, append([]string{"tag", "read-many", "ADDR"}, args...)...).want(t, 3)
	}
	f.run(t, "tag", "read-many", "ADDR").want(t, 2)
	f.run(t, "tag", "read-many", "x/y", "Count").want(t, 3)
}

func TestTagWriteMany(t *testing.T) {
	f := startFixture(t)
	var writes atomic.Int32
	f.tags.OnWrite(func(string) { writes.Add(1) })
	f.run(t, "tag", "write-many", "ADDR", "Count=DINT:-7", "Values[1]=int:1,2,3", "Name=STRING:a=b:c", "--yes").want(t, 0).
		has(t, "3 of 3 tags written", "Count                    written  DINT[1] {-7}", `{"a=b:c"}`)
	f.run(t, "tag", "read-many", "ADDR", "Count", "Values[3]", "Name").want(t, 0).has(t, "-7", "3", `"a=b:c"`)
	if n := writes.Swap(0); n != 3 {
		t.Errorf("%d writes for 3 tags", n)
	}

	// One is refused; the others are written, and it is not tried again.
	r := f.run(t, "tag", "write-many", "ADDR", "Count=DINT:1", "Nope=DINT:1", "Speed=INT:1", "On=BOOL:true", "--yes", "--format", "json").want(t, 7)
	m := r.json(t)
	if got := outcomes(t, m); got != "written refused refused written" || m["failed"] != 2.0 {
		t.Errorf("%s %v", got, m)
	}
	if n := writes.Swap(0); n != 2 {
		t.Errorf("%d writes for the 2 tags that were not refused", n)
	}
	must(t, f.tags.SetAccess("Count", logix.AccessReadOnly))
	f.run(t, "tag", "write-many", "ADDR", "Count=DINT:9", "Flags=DINT:3", "--yes", "--format", "table").want(t, 7).has(t, "Count  refused", "Flags  written")
	writes.Store(0)

	// Nothing is sent when one argument is wrong, or without --yes.
	for _, args := range [][]string{
		{"Count"}, {"Count=DINT"}, {"=DINT:1"}, {"Count=:1"}, {"Count=DINT:"}, {"Flags=DINT:1", "Count=SINT:300"},
		{"Flags=DINT:1", "Bad Name=DINT:1"}, {"Flags.5=DINT:1"}, {"Flags=DINT:1", "flags=DINT:2"},
	} {
		f.run(t, append([]string{"tag", "write-many", "ADDR", "--yes"}, args...)...).want(t, 3)
	}
	r = f.run(t, "tag", "write-many", "ADDR", "Flags=DINT:1", "--format", "json").want(t, 2)
	if kind, code := r.errorCode(t); kind != "usage" || code != "confirmation_required" {
		t.Errorf("without --yes: %s %s", kind, code)
	}
	f.run(t, "tag", "write-many", "ADDR", "--yes").want(t, 2)
	f.run(t, "tag", "write-many", "x/y", "Flags=DINT:1", "--yes").want(t, 3)
	if n := writes.Load(); n != 0 {
		t.Errorf("%d writes by invalid invocations", n)
	}
}

// A connection that ends after the request leaves the writes of that message unknown and
// those after it not sent; nothing is sent again. Reads without any answer are an error.
func TestTagManyLostAnswer(t *testing.T) {
	var requests atomic.Int32
	d := startFakeDevice(t, func(net.Conn, encapHeader, []byte) bool { requests.Add(1); return false })
	args := []string{"tag", "write-many", d.addr, "--yes", "--format", "json", "--timeout", patience.String()}
	for i := range 60 {
		args = append(args, fmt.Sprintf("Setpoint%02d=DINT:%d", i, i))
	}
	m := run(t, args...).want(t, 7).json(t)
	got := outcomes(t, m)
	if n := strings.Count(got, "unknown"); n == 0 || n == 60 || got != strings.TrimSpace(strings.Repeat("unknown ", n)+strings.Repeat("not_sent ", 60-n)) {
		t.Errorf("outcomes %s", got)
	}
	e, _ := m["exchange_error"].(map[string]any)
	if e["code"] != "connection_lost" || m["failed"] != 60.0 || requests.Load() != 1 {
		t.Errorf("exchange_error %v, failed %v, %d requests", e, m["failed"], requests.Load())
	}
	run(t, "tag", "write-many", d.addr, "Count=DINT:1", "--yes").want(t, 7).has(t, "unknown", "Ended early: ")
	r := run(t, "tag", "read-many", d.addr, "Count", "Speed", "--format", "json").want(t, 4)
	if kind, code := r.errorCode(t); kind != "transport" || code != "connection_lost" {
		t.Errorf("read: %s %s", kind, code)
	}
}

// An answer that leaves one write open ends the writing: the tags of its packet have what was
// answered to them, and those after it are not sent. The result says what ended it.
func TestTagWriteManyEndsAtAnOpenWrite(t *testing.T) {
	var packets atomic.Int32
	d := startFakeDevice(t, func(c net.Conn, h encapHeader, data []byte) bool {
		packets.Add(1)
		n := int(binary.LittleEndian.Uint16(data[22:])) // after the service, its size and its path
		replies := make([][]byte, n)
		for i := range replies {
			replies[i] = extendedReply(0x4D, 0)
		}
		replies[1], replies[2] = extendedReply(0x4D, 0x1F), extendedReply(0x4D, 0x08)
		_, err := c.Write(reply(h, rrData(append(extendedReply(0x0A, 0x1E), severalReplies(replies...)...))))
		return err == nil
	})
	args := []string{"tag", "write-many", d.addr, "--yes", "--format", "json"}
	for i := range 60 {
		args = append(args, fmt.Sprintf("Setpoint%02d=DINT:%d", i, i))
	}
	m := run(t, args...).want(t, 7).json(t)
	got := outcomes(t, m)
	n := strings.Count(got, "written")
	if want := "written unknown refused" + strings.Repeat(" written", max(n-1, 0)) + strings.Repeat(" not_sent", 60-n-2); got != want || n < 2 || n == 58 {
		t.Errorf("outcomes %s", got)
	}
	e, _ := m["exchange_error"].(map[string]any)
	if e == nil || e["cip_status"] != 31.0 || !strings.Contains(fmt.Sprint(e["message"]), "the target answered with an error: Write_Tag [symbol Setpoint01]") || m["failed"] != float64(60-n) || packets.Load() != 1 {
		t.Errorf("exchange_error %v, failed %v, %d packets", e, m["failed"], packets.Load())
	}
	if e := m["tags"].([]any)[1].(map[string]any)["error"].(map[string]any); e["cip_status"] != 31.0 {
		t.Errorf("error of the open write: %v", e)
	}
}

// A write that no packet has room for is not sent, says why, and does not end the writing.
func TestTagWriteManyWithoutRoom(t *testing.T) {
	f := startFixture(t)
	long := "S" + strings.Repeat(".Member_of_forty_letters_and_not_one_mor", 20)
	m := f.run(t, "tag", "write-many", "ADDR", long+"=DINT:1", "Count=DINT:3", "--yes", "--format", "json").want(t, 7).json(t)
	if got := outcomes(t, m); got != "not_sent written" || m["exchange_error"] != nil {
		t.Errorf("%s, %v", got, m["exchange_error"])
	}
	if e, _ := m["tags"].([]any)[0].(map[string]any)["error"].(map[string]any); e == nil || e["message"] == "" {
		t.Errorf("no reason: %v", m["tags"])
	}
}
