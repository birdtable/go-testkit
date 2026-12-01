//go:build !windows

package testkit

import (
	"net"
	"path/filepath"
	"syscall"
	"testing"
)

// shortFolderMaySkip is false off Windows: socketFolder never skips here.
const shortFolderMaySkip = false

// socketFolder is ShortDir's folder, for a socket test whose socket's path must be within
// SocketPathMax. Off Windows ShortDir's root is /tmp, always short enough whatever TMPDIR is, so a
// test here never skips; any failure of ShortDir fails t.
func socketFolder(t *testing.T) string {
	t.Helper()
	return ShortDir(t)
}

// TestSocketsPlantRefusesADialWhileACopyOfItsDescriptorIsOpen:a dial to the plant's socket is
// refused while a copy of its descriptor is still open, as a child that another goroutine forks
// while the socket is open holds one until the child's exec. The socket never listens, so the copy
// answers nothing.
//
// What it costs when this fails: a consumer's test that dials the plant connects whenever a parallel
// test starts a process at the wrong moment, as Socket's own test did under load on macOS, and a
// consumer's refusal of a socket it should not connect to goes untested.
func TestSocketsPlantRefusesADialWhileACopyOfItsDescriptorIsOpen(t *testing.T) {
	t.Parallel()
	path := filepath.Join(ShortDir(t), "s")
	copied := -1
	err := bindSocket(path, func(fd uintptr) {
		// Copied under ForkLock and marked close-on-exec, so no child a parallel test starts keeps it.
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		var err error
		if copied, err = syscall.Dup(int(fd)); err != nil {
			t.Errorf("copying the socket's descriptor: %v", err)
			return
		}
		syscall.CloseOnExec(copied)
	})
	if err != nil || copied < 0 {
		t.Fatalf("bindSocket: %v, a copy of its descriptor: %d; want the socket made and copied", err, copied)
	}
	defer func() {
		if err := syscall.Close(copied); err != nil {
			t.Errorf("closing the copy: %v", err)
		}
	}()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", path)
	if err == nil {
		_ = c.Close()
		t.Errorf("a dial to the socket at %s connected while a copy of its descriptor was open; want it refused, as the socket never listens", path)
	}
}
