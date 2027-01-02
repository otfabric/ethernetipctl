// SPDX-License-Identifier: MIT

//go:build !race

package cmd

// raceDetector is whether the tests run with the race detector. It makes work on much data about
// ten times as long: a test that repeats such work in one goroutine repeats it less often with it,
// and as often as it says in every ordinary run.
const raceDetector = false
