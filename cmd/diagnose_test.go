// SPDX-License-Identifier: MIT

package cmd

import (
	"fmt"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/types"
)

// A field of the detail of a check has the type of the field of its name in the results of
// the commands that show the same: one name, one type.
func TestDiagnoseDetailHasTheTypesOfTheOtherCommands(t *testing.T) {
	f := startFixture(t)
	fields := map[string]reflect.Type{}
	for _, r := range []any{types.SessionResult{}, types.Identity{}, types.ServicesResult{}} {
		jsonFields(reflect.TypeOf(r), fields)
	}
	compared := 0
	checks, _ := f.run(t, "diagnose", "ADDR", "--format", "json").want(t, 0).json(t)["checks"].([]any)
	for _, c := range checks {
		m, _ := c.(map[string]any)
		detail, _ := m["detail"].(map[string]any)
		for name, v := range detail {
			typ, ok := fields[name]
			if !ok {
				continue
			}
			compared++
			want := "float64"
			switch typ.Kind() {
			case reflect.String:
				want = "string"
			case reflect.Bool:
				want = "bool"
			case reflect.Slice:
				want = "[]interface {}"
			default:
			}
			if got := reflect.TypeOf(v).String(); got != want {
				t.Errorf("%s: %s is %s, want %s", m["name"], name, got, want)
			}
		}
	}
	if compared < 10 {
		t.Errorf("only %d fields compared", compared)
	}
	f.run(t, "diagnose", "ADDR").want(t, 0).has(t, "device_status=0x0000 ", "state=3 state_name=operational vendor_id=1\n", "interface_status=0x00000001 ", "serial_number=0x12345678", "services=Communications\n", "session=0x")
}

// The fields of each detail, by name and JSON type, are a contract. Those that had another name
// or type up to v0.19.0 (docs/json-output.md, "Upgrading a script that reads diagnose") have the
// one of today only: no detail has a field "status".
func TestDiagnoseDetailFields(t *testing.T) {
	want := map[string]map[string]string{
		"tcp-connect":      {"address": "string"},
		"register-session": {"session": "number"},
		"list-identity": {"product_name": "string", "vendor_id": "number", "revision": "string", "state": "number", "state_name": "string",
			"device_status": "number", "status_flags": "string"},
		"list-services":   {"services": "array"},
		"identity":        {"product_name": "string", "product_code": "number", "serial_number": "number"},
		"tcpip-interface": {"interface_status": "number", "ip": "string", "mask": "string", "gateway": "string"},
		"ethernet-link":   {"speed_mbps": "number", "link_active": "bool", "full_duplex": "bool", "mac": "string"},
		"connection-manager": {"open_requests": "number", "open_format_rejects": "number", "open_resource_rejects": "number", "open_other_rejects": "number",
			"close_requests": "number", "close_format_rejects": "number", "close_other_rejects": "number", "connection_timeouts": "number"},
	}
	f := startFixture(t)
	f.requireUDP(t)
	checks, _ := f.run(t, "diagnose", "ADDR", "--format", "json").want(t, 0).json(t)["checks"].([]any)
	if len(checks) != len(want) {
		t.Errorf("%d checks, want %d", len(checks), len(want))
	}
	for _, c := range checks {
		m, _ := c.(map[string]any)
		name, _ := m["name"].(string)
		if m["status"] != "ok" {
			t.Errorf("%s: status %v", name, m["status"])
		}
		got := map[string]string{}
		detail, _ := m["detail"].(map[string]any)
		for field, v := range detail {
			switch v.(type) {
			case string:
				got[field] = "string"
			case float64:
				got[field] = "number"
			case bool:
				got[field] = "bool"
			case []any:
				got[field] = "array"
			default:
				got[field] = fmt.Sprintf("%T", v)
			}
		}
		if !reflect.DeepEqual(got, want[name]) {
			t.Errorf("%s: detail has %v, want %v", name, got, want[name])
		}
	}
}

// numbers serves every attribute with data.
func numbers(t *testing.T, data []byte) string {
	t.Helper()
	return startFakeDevice(t, func(c net.Conn, h encapHeader, req []byte) bool {
		b := []byte(nil)
		if h.command == cmdSendRRData {
			b = rrData(cipReplyTo(req, 0, data))
		}
		_, err := c.Write(reply(h, b))
		return err == nil
	}).addr
}

// An attribute that is a number, answered with octets that are none, is an error of the
// device in every command: diagnose does not call it a refusal, object does not leave it out.
func TestAttributesThatAreNoNumber(t *testing.T) {
	for _, data := range [][]byte{nil, {1, 2, 3}, make([]byte, 9)} {
		addr := numbers(t, data)
		size := fmt.Sprintf("a number of %d octets", len(data))
		isError := func(what string, v any) {
			t.Helper()
			e, _ := v.(map[string]any)
			if msg, _ := e["message"].(string); e["kind"] != "protocol" || e["code"] != "protocol_violation" || !strings.Contains(msg, size) {
				t.Errorf("%s of %x: %v", what, data, v)
			}
		}
		last := func(cmd, list string, code int) map[string]any {
			t.Helper()
			args := []string{cmd, addr, "--format", "json"}
			if cmd == "object" {
				args = append(args, "1")
			}
			m := run(t, args...).want(t, code).json(t)
			l, _ := m[list].([]any)
			x, _ := l[len(l)-1].(map[string]any)
			return x
		}
		isError("diagnose", last("diagnose", "checks", 1)["error"])
		isError("connections", last("connections", "counters", 0)["error"])
		a := last("object", "class_attributes", 0)
		isError("object", a["error"])
		if got, _ := a["data"].(string); got != fmt.Sprintf("%x", data) || a["value"] != nil {
			t.Errorf("object of %x: %v", data, a)
		}
		// Get_Attributes_All is no number: any answer is its data.
		m := run(t, "object", addr, "1", "--format", "json").want(t, 0).json(t)
		if got, ok := m["instance_data"].(string); !ok || got != fmt.Sprintf("%x", data) || m["instance_error"] != nil {
			t.Errorf("object of %x: instance_data %v", data, m["instance_data"])
		}
		if text := run(t, "object", addr, "1").want(t, 0).has(t, size); len(data) == 0 {
			text.has(t, "(no data)")
		}
	}
}
