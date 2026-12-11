// SPDX-License-Identifier: MIT

package adapter

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/otfabric/ethernetipctl/internal/types"
	"github.com/otfabric/go-ethernetip/server"
)

// The data of OnWrite is the server's, valid only during the call (SAFE-R02). The server
// may reuse it once the callback returns: neither the echo assembly nor the event may
// change with it.
func TestAssemblyWriteDoesNotKeepTheBorrowedData(t *testing.T) {
	srv, err := server.New()
	if err != nil {
		t.Fatal(err)
	}
	echo, err := srv.AddAssembly(100, server.AssemblyInput, 4)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []types.AdapterEvent
	e := newEmitter(func(ev types.AdapterEvent) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})

	buf := []byte{1, 2, 3, 4}
	onAssemblyWrite(e, 150, echo)(buf, true)
	copy(buf, []byte{0xEE, 0xEE, 0xEE, 0xEE}) // the server reuses its buffer
	e.close(time.Second)

	if d := echo.Data(); !bytes.Equal(d, []byte{1, 2, 3, 4}) {
		t.Errorf("echo assembly %x after the buffer was reused, want 01020304", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].Event != "assembly-write" || got[0].Instance != 150 || got[0].Data != "01020304" || got[0].Size != 4 || got[0].Run == nil || !*got[0].Run {
		t.Fatalf("events %+v", got)
	}
}
