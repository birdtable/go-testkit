//go:build linux || darwin

package testkit

import (
	"os"
	"syscall"
)

// errKillAt is nil on Linux and macOS, where RerunKillAt kills a child's tree.
var errKillAt error

// killGroup sends SIGKILL to the process group whose leader is pid.
func killGroup(pid int) error { return syscall.Kill(-pid, syscall.SIGKILL) }

// killedBy is whether state is of a process SIGKILL ended.
func killedBy(state *os.ProcessState) bool {
	if state == nil {
		return false
	}
	ws, ok := state.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}
