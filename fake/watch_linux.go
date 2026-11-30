package fake

import (
	"errors"
	"os"
	"syscall"
)

// waitFor returns once the process pid has ended, true, or false at once where it cannot be watched:
// a kernel with no pidfd_open (before 5.3), or a stand-in in another pid namespace than ns, its test
// process's, where pid names another process or none. A process that is gone before the watch is set
// has ended; a zombie's pidfd is ready at once.
func waitFor(pid int, ns string) bool {
	if own := namespace(); ns == "" || own != ns {
		return false
	}
	fd, _, errno := syscall.Syscall(pidfdOpen, uintptr(pid), 0, 0)
	switch {
	case errno == syscall.ESRCH:
		return true
	case errno != 0:
		return false
	}
	defer syscall.Close(int(fd)) //nolint:errcheck // a pidfd read from alone
	ep, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		return false
	}
	defer syscall.Close(ep) //nolint:errcheck // an epoll read from alone

	ready := syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(fd)} //nolint:gosec // G115: a descriptor the kernel gave, under its own int32 limit
	if err := syscall.EpollCtl(ep, syscall.EPOLL_CTL_ADD, int(fd), &ready); err != nil {
		return false
	}
	got := make([]syscall.EpollEvent, 1)
	for {
		n, err := syscall.EpollWait(ep, got, -1)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil:
			return false
		case n > 0:
			return true
		}
	}
}

// namespace is the pid namespace of this process, as the link /proc/self/ns/pid names it, or "" where
// it cannot be read.
func namespace() string {
	ns, err := os.Readlink("/proc/self/ns/pid")
	if err != nil {
		return ""
	}
	return ns
}
