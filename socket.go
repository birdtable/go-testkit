package testkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Socket plants at path a file that is not a regular file, the same on every system, for a test of
// code that refuses one found in a folder: an AF_UNIX socket file. os.Lstat and os.Stat report it
// with fs.ModeSocket, and os.ReadDir its entry too, on Linux, macOS and Windows, where it is a reparse
// point (Windows 10 1803 and later). A read of it fails at its open, at once, never waiting: with
// ENXIO on Linux, EOPNOTSUPP on macOS and ERROR_CANT_ACCESS_FILE on Windows. It is never a
// listener: the socket is bound, never listens and is closed before Socket returns, and the file
// stays, so a connect to it is refused, even while another goroutine starts a process.
//
// A path of up to SocketPathMax bytes, as ShortDir's are, has the socket made at it, so it may be on
// any volume. A longer path, up to as long as the system allows a file, has it made in a folder of
// its own under os.TempDir and renamed to path, which must then be on os.TempDir's volume, as
// t.TempDir is; where it is not, t fails saying so. The socket's path in that folder may not pass
// SocketPathMax: where os.TempDir is too long for it, t fails naming the limit, before any socket is
// made. A path whose first byte is '@' fails t on every system, before anything is made: Linux binds
// such a name as an abstract socket, which has no file and no permissions. t's cleanup removes the
// plant, so the folder holding it can be removed once t ends. Something already at path, a folder of path's that is missing, or a socket
// the system will not make fails t.
func Socket(t testing.TB, path string) {
	t.Helper()
	if strings.HasPrefix(path, "@") {
		t.Fatalf("testkit: Socket: %s starts with '@', which Linux binds as an abstract socket, with no file and no permissions: give it a folder, as ./%s", path, path)
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("testkit: Socket: something is at %s already, or it cannot be read (%v)", path, err)
	}
	made := path
	if len(path) > SocketPathMax {
		dir, err := socketDir(os.TempDir())
		if err != nil {
			t.Fatalf("testkit: Socket: the folder to make the socket in: %v", err)
		}
		defer func() {
			if err := os.RemoveAll(dir); err != nil {
				t.Errorf("testkit: Socket: removing the folder it made the socket in: %v", err)
			}
		}()
		made = filepath.Join(dir, "s")
	}
	if err := bindSocket(made, func(uintptr) {}); err != nil {
		t.Fatalf("testkit: Socket: the system made no socket at %s: %v", made, err)
	}
	if made != path {
		if err := os.Rename(made, path); err != nil {
			t.Fatalf("testkit: Socket: %s is over SocketPathMax (%d), so the socket is made under os.TempDir and renamed there, which needs both on one filesystem: %v", path, SocketPathMax, err)
		}
	}
	t.Cleanup(func() {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("testkit: Socket's cleanup: %v", err)
		}
	})
}

// socketDir makes a new folder in root for Socket's socket, named "s" in it, and refuses one where
// that path would pass SocketPathMax, removing the folder, so the refusal names the limit and not
// the system's bind error.
func socketDir(root string) (string, error) {
	dir, err := os.MkdirTemp(root, "")
	if err != nil {
		return "", err
	}
	if made := filepath.Join(dir, "s"); len(made) > SocketPathMax {
		return "", errors.Join(fmt.Errorf("the socket's path %s would be %d bytes, over SocketPathMax (%d): give the system's temporary folder (TMPDIR, or TMP on Windows) a shorter path", made, len(made), SocketPathMax), os.Remove(dir))
	}
	return dir, nil
}

// bindSocket makes an AF_UNIX stream socket file at path: a socket bound there that never listens,
// then closed. A dial to a socket that does not listen is refused, so no copy of its descriptor can
// answer one either, as a copy of a listener does: a child another goroutine forks while the socket
// is open holds a copy until the child's exec. syscall.ForkLock is held from the socket's open to
// its mark close-on-exec, as the standard library holds it. look, for a test, is called with the
// descriptor once the socket is bound and before closeSocket closes it; Socket's does nothing.
func bindSocket(path string, look func(fd uintptr)) error {
	syscall.ForkLock.RLock()
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return err
	}
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: path}); err != nil {
		return errors.Join(err, closeSocket(fd))
	}
	look(uintptr(fd))
	if err := closeSocket(fd); err != nil {
		return fmt.Errorf("closing it: %w", err)
	}
	return nil
}
