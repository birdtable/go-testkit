//go:build !windows

package testkit

import (
	"os"
	"path/filepath"
	"testing"
)

// letOthersWrite gives every account write to path, a folder or a file, by its mode, and puts the
// mode it had back when t ends.
func letOthersWrite(t *testing.T, path string, folder bool) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	open := os.FileMode(0o666)
	if folder {
		open = 0o777
	}
	if err := os.Chmod(path, open); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, fi.Mode().Perm()); err != nil {
			t.Error(err)
		}
	})
}

// trustedInfo refuses a file of another account's, and one its group or others can write, and lets
// in one of this account's that they cannot.
//
// What it costs when this fails: a child takes a program another account placed or can change.
func TestTrustedInfoRefusesAnotherAccountsFileAndOneOthersCanWrite(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "entry")
	f, err := createOwn(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	read := func() os.FileInfo {
		t.Helper()
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	if err := trustedInfo(read(), os.Getuid()); err != nil {
		t.Fatalf("a file of this account's alone, mode %v: %v", read().Mode(), err)
	}
	if trustedInfo(read(), os.Getuid()+1) == nil {
		t.Error("a file of another account's was let in")
	}
	for _, mode := range []os.FileMode{0o620, 0o602} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if trustedInfo(read(), os.Getuid()) == nil {
			t.Errorf("a file of mode %v was let in", mode)
		}
	}
}
