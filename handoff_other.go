//go:build !windows

package testkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// openFolder opens the folder dir for reading with O_NOFOLLOW, so a link there is refused by the
// system, not followed, and O_DIRECTORY, so anything else that is not a folder is too.
func openFolder(dir string) (*os.File, error) {
	return os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0) //nolint:gosec // G304: the folder a parent named, which trusted then reads on this handle
}

// trusted is nil when f, read on its own handle, is this account's and no other account can write
// it, and why not otherwise.
func trusted(f *os.File) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	return trustedInfo(fi, os.Getuid())
}

// trustedInfo is nil when fi is owned by the account uid and has no write bit for its group or
// others, and why not otherwise.
func trustedInfo(fi fs.FileInfo, uid int) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return errors.New("its owner cannot be read")
	case int64(st.Uid) != int64(uid):
		return fmt.Errorf("it is the account %d's, not this one's (%d)", st.Uid, uid)
	case fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("another account can write it: its mode is %v", fi.Mode().Perm())
	}
	return nil
}

// makeFolder makes the folder dir, for this account alone.
func makeFolder(dir string) error {
	return os.Mkdir(dir, 0o700)
}

// createOwn makes the file path, new, for this account alone to read and write.
func createOwn(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: an entry in the folder this process made
}
