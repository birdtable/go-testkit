package fake

import (
	"errors"
	"syscall"
)

// synchronize is the access right a wait on a process takes; Go's syscall package names it only
// among others.
const synchronize = 0x00100000

// errInvalidParameter is what OpenProcess gives for an id no process holds.
const errInvalidParameter = syscall.Errno(87)

// waitFor returns once the process pid has ended, true, or false at once where it cannot be watched.
// A process no handle holds once it ended is gone, and has ended; one a handle still holds is
// signalled, and the wait returns at once. ns is Linux's alone.
func waitFor(pid int, _ string) bool {
	h, err := syscall.OpenProcess(synchronize, false, uint32(pid)) //nolint:gosec // G115: a process id the test process gave, under its own uint32 limit
	if err != nil {
		return errors.Is(err, errInvalidParameter)
	}
	defer syscall.CloseHandle(h) //nolint:errcheck // a handle waited on alone
	ev, err := syscall.WaitForSingleObject(h, syscall.INFINITE)
	return err == nil && ev == syscall.WAIT_OBJECT_0
}

// namespace is the pid namespace of this process: Linux's alone, "" here.
func namespace() string { return "" }
