package testkit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit/internal/homevars"
)

// SetTemp makes dir the temp folder of the test process until t ends: it sets TMPDIR, TMP and TEMP
// to dir on every system, through t.Setenv, which puts each back. Windows reads TMP and TEMP, not
// TMPDIR, so a test that sets one of them alone moves nothing on some system. It takes dir as given
// and makes no folder. The variables are the process's, so, as t.Setenv does, it panics in a
// parallel test or one whose parent is.
func SetTemp(t testing.TB, dir string) {
	t.Helper()
	for _, r := range homevars.Roles(homevars.Here) {
		if r.Name != "temp" {
			continue
		}
		for _, name := range r.Vars {
			t.Setenv(name, dir)
		}
	}
}

// SystemTemp is the temp folder of the test process, os.TempDir through filepath.Clean. os.TempDir
// gives TMPDIR as it stands, which on macOS ends in a slash, so a test that looks for the folder in
// an output misses it where the output names it without one. After SetTemp it is the folder that one
// set, cleaned. It makes nothing. It reads no link, so on macOS it may be under /var where another
// path to the same folder says /private/var.
func SystemTemp() string {
	return filepath.Clean(os.TempDir())
}
