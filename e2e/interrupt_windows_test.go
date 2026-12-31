// SPDX-License-Identifier: MIT

//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"syscall"
)

// Windows has no signals. A console event stands for one: Go's runtime reports Ctrl-C and
// Ctrl-Break both as os.Interrupt. Only Ctrl-Break can be sent to one process group and
// not to every process of the console, the test included.
var interrupts = []interrupt{{"Ctrl-Break", ctrlBreak}}

var generateConsoleCtrlEvent = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

func ctrlBreak(p *os.Process) error {
	if ok, _, err := generateConsoleCtrlEvent.Call(syscall.CTRL_BREAK_EVENT, uintptr(p.Pid)); ok == 0 {
		return os.NewSyscallError("GenerateConsoleCtrlEvent", err)
	}
	return nil
}

// prepare gives the process a group of its own, which its number then names.
func prepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
