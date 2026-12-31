// SPDX-License-Identifier: MIT

//go:build e2e && !windows

package e2e

import (
	"os"
	"os/exec"
	"syscall"
)

var interrupts = []interrupt{
	{"SIGINT", func(p *os.Process) error { return p.Signal(syscall.SIGINT) }},
	{"SIGTERM", func(p *os.Process) error { return p.Signal(syscall.SIGTERM) }},
}

func prepare(*exec.Cmd) {}
