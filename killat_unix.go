//go:build linux || darwin

package testkit

import (
	"os"
	"os/exec" //nolint:depguard // the child Rerun starts, given the process group RerunKillAt kills
	"syscall"
)

// errKillAt is nil on Linux and macOS, where RerunKillAt kills a child's tree.
var errKillAt error

// ownTree starts the child as the leader of a process group of its own: the tree RerunKillAt kills.
func ownTree(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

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
