// SPDX-License-Identifier: MIT

package adapter

import "testing"

// Without --listen the adapter serves loopback only (SEC-R01): it accepts every client,
// so serving a network is what --listen says.
func TestListenAddress(t *testing.T) {
	for _, c := range []struct {
		listen string
		port   uint16
		want   string
	}{
		{"", 44818, "127.0.0.1:44818"},
		{"0.0.0.0", 44818, "0.0.0.0:44818"},
		{"192.168.1.5:2000", 44818, "192.168.1.5:2000"},
		{"127.0.0.1:0", 44818, "127.0.0.1:0"},
	} {
		got, err := ListenAddress(c.listen, c.port)
		if err != nil || got != c.want {
			t.Errorf("ListenAddress(%q, %d) = %q, %v; want %q", c.listen, c.port, got, err, c.want)
		}
	}
	if _, err := ListenAddress("10.0.0.0/8", 44818); err == nil {
		t.Error("a prefix is accepted as --listen")
	}
}
