//go:build linux || darwin

package testkit

import (
	"errors"
	"fmt"
	"math"
	"os"
	"syscall"
)

// errKillAt is nil on Linux and macOS, where RerunKillAt kills a child's tree.
var errKillAt error

// errSignalPid is signalPid's refusal.
var errSignalPid = errors.New("testkit: a signal to a pid below 2 by its size, or wider than a pid_t, is refused, since 0 names the caller's own process group, 1 init and -1 every process it may signal; nothing was sent")

// signalPid sends sig by send, syscall.Kill but in a test, to the process pid, or for a pid below 0 to
// the process group -pid. A pid that names no single process or group is errSignalPid, nothing sent.
func signalPid(send func(pid int, sig syscall.Signal) error, pid int, sig syscall.Signal) error {
	if pid > -2 && pid < 2 || pid > math.MaxInt32 || pid < -math.MaxInt32 {
		return fmt.Errorf("%w: pid %d", errSignalPid, pid)
	}
	return send(pid, sig)
}

// killGroup sends SIGKILL to the process group whose leader is pid. Each caller holds that child
// unreaped as it calls, so the number is still the child's own.
func killGroup(pid int) error { return killGroupBy(syscall.Kill, pid) }

// killGroupBy is killGroup by send. It checks pid before it negates it: a pid below 0, negated, would
// name a process and no group.
func killGroupBy(send func(pid int, sig syscall.Signal) error, pid int) error {
	if pid < 2 {
		return fmt.Errorf("%w: the group of pid %d", errSignalPid, pid)
	}
	return signalPid(send, -pid, syscall.SIGKILL)
}

// killedBy is whether state is of a process SIGKILL ended.
func killedBy(state *os.ProcessState) bool {
	if state == nil {
		return false
	}
	ws, ok := state.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}
