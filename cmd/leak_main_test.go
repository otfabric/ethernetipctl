// SPDX-License-Identifier: MIT

package cmd

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"

	"github.com/otfabric/ethernetipctl/internal/leakcheck"
)

// TestBusy has the tests that work on much data all the time. What a test that waits for an answer
// allows for it is short, and would end while these have the processors. So this one is not parallel:
// the parallel tests go on when it has ended, with all of its own.
func TestBusy(t *testing.T) {
	processors := make(chan struct{}, runtime.GOMAXPROCS(0))
	for name, test := range map[string]func(*testing.T){
		"CommandsWithoutANetworkAreInterrupted": testCommandsWithoutANetworkAreInterrupted,
		"DocumentedCommandLines":                testDocumentedCommandLines,
		"EndlessTagListIsBounded":               testEndlessTagListIsBounded,
		"FilesStayPrintable":                    testFilesStayPrintable,
		"HostileDeviceEndlessFragmentedRead":    testHostileDeviceEndlessFragmentedRead,
		"HostileEDSFiles":                       testHostileEDSFiles,
		"HostileProjectFiles":                   testHostileProjectFiles,
		"OutputEndsInTheMiddle":                 testOutputEndsInTheMiddle,
		"ProjectCompareWithALongTypeName":       testProjectCompareWithALongTypeName,
		"RandomReports":                         testRandomReports,
		"SnapshotAboveALimitWritesNothing":      testSnapshotAboveALimitWritesNothing,
		"TagDecodeOfMembersOverTheSameOctets":   testTagDecodeOfMembersOverTheSameOctets,
		"TagDecodeWithLongMemberNames":          testTagDecodeWithLongMemberNames,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			processors <- struct{}{}
			defer func() { <-processors }()
			test(t)
		})
	}
}

// TestMain fails the package when a goroutine of go-ethernetip or of the tool started by
// its tests is still running once they have all passed (TEST-006).
func TestMain(m *testing.M) {
	flag.Parse()
	// Most of the parallel tests wait, and need no processor meanwhile. Any other number is as good,
	// and takes longer.
	if p := flag.Lookup("test.parallel"); p.Value.String() == p.DefValue {
		if err := p.Value.Set(strconv.Itoa(max(runtime.GOMAXPROCS(0), 32))); err != nil {
			panic(err)
		}
	}
	before := leakcheck.Take()
	code := m.Run()
	if code == 0 {
		if left := before.Leaked(); len(left) > 0 {
			fmt.Fprintln(os.Stderr, leakcheck.Report(left))
			code = 1
		}
	}
	os.Exit(code)
}
