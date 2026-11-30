//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package fake

import (
	"errors"
	"syscall"
)

// waitFor returns once the process pid has ended, true, or false at once where it cannot be watched.
// A process that is gone, or a zombie, before the watch is set has ended. kqueue's EVFILT_PROC tells
// NOTE_EXIT of any process the stand-in may see; ns is Linux's alone.
func waitFor(pid int, _ string) bool {
	kq, err := syscall.Kqueue()
	if err != nil {
		return false
	}
	defer syscall.Close(kq) //nolint:errcheck // a kqueue read from alone
	var ev syscall.Kevent_t
	syscall.SetKevent(&ev, pid, syscall.EVFILT_PROC, syscall.EV_ADD|syscall.EV_ONESHOT)
	ev.Fflags = syscall.NOTE_EXIT
	if _, err := syscall.Kevent(kq, []syscall.Kevent_t{ev}, nil, nil); err != nil {
		return errors.Is(err, syscall.ESRCH)
	}
	got := make([]syscall.Kevent_t, 1)
	for {
		n, err := syscall.Kevent(kq, nil, got, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil:
			return false
		case n > 0:
			return true
		}
	}
}

// namespace is the pid namespace of this process: Linux's alone, "" here.
func namespace() string { return "" }
