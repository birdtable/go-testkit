package testkit

import (
	"fmt"
	"syscall"
)

// pPID is waitid's idtype for the one process its id names.
const pPID = 1

// exitedUnreaped waits until the child pid has exited and leaves it unreaped, so its id is still its
// own: waitid with WEXITED and WNOWAIT, as peak_darwin.go's on macOS. Linux takes no siginfo to fill.
func exitedUnreaped(pid int) error {
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(pid), 0, syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		switch errno {
		case 0:
			return nil
		case syscall.EINTR:
		default:
			return fmt.Errorf("waiting for the child %d to exit: %w", pid, errno)
		}
	}
}
