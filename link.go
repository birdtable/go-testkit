package testkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// NoLinks is the one message of every test skipped for a link: the system refuses this account a
// symbolic link, as Windows does with Developer Mode off, so the test is not measured there and says so.
const NoLinks = "not measured: " + refusesLinks + ", and this test plants one"

// refusesLinks names a system that refuses this account a symbolic link, in NoLinks' words.
const refusesLinks = "this system refuses this account a symbolic link (on Windows, Developer Mode is off)"

// Links skips t with NoLinks on a system that refuses this account a symbolic link. A test whose every
// case plants a link calls it before its subtests, since a parent whose subtests all skip is reported
// as passed.
func Links(t testing.TB) {
	t.Helper()
	skipRefused(t, probeLinks(ownDir(t)))
}

// Link plants a symbolic link at link whose text is target, as os.Symlink does, for t. On a system that
// refuses this account a link it skips t with NoLinks; a link the system makes for the probe but not
// for t fails t. It is the one place a test makes a symbolic link.
//
// A target that is a folder must be there before its link: Windows makes a file link to a target that
// is not there, which does not work once a folder has that name. So where nothing is at the target
// when the link is made, Link looks again when t ends, and a folder there then fails t, on every
// system. A link to nothing, or to a file made later, passes. A folder that was made and removed
// again before that look, by the test or by a cleanup registered after this call, is not seen. The
// look is for the target alone, so a link that was removed before its folder was made fails t too.
func Link(t testing.TB, target, link string) {
	t.Helper()
	plant(t, probeLinks(ownDir(t)), target, link)
}

// noHardLinks is the message of a test skipped for a hard link.
const noHardLinks = "not measured: this system or its temp folder's disk refuses a hard link, and this test plants one"

// HardLink plants a hard link at link to the file at target, as os.Link does, for t. It first makes
// one in a temp folder of the test's own: where the system or that folder's disk refuses it, t is
// skipped and says so. A link that is refused after that fails t, as one between two disks is.
//
// A target that is itself a symbolic link fails t on every system, naming both: macOS links the file
// behind it, and Linux and Windows the symbolic link, so one test would be two different tests.
func HardLink(t testing.TB, target, link string) {
	t.Helper()
	plantHard(t, probeHardLinks(t, ownDir(t)), target, link)
}

// probeHardLinks makes a file and one hard link to it in dir, a temp folder of the test's own, and is
// the refusal of that link. A file that cannot be written fails t.
func probeHardLinks(t testing.TB, dir string) error {
	t.Helper()
	file := filepath.Join(dir, "target")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatalf("testkit: the file of the hard link probe could not be written: %v", err)
	}
	if err := os.Link(file, filepath.Join(dir, "link")); err != nil {
		return fmt.Errorf("the hard link probe: %w", err)
	}
	return nil
}

// plantHard is HardLink with the probe's answer given.
func plantHard(t testing.TB, refused error, target, link string) {
	t.Helper()
	// Before the skip, so such a test fails where no hard link is made too. A target that cannot be
	// looked at is left to os.Link, whose error says why.
	if fi, err := os.Lstat(target); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		t.Fatalf("testkit: the hard link %s could not be planted: its target %s is a symbolic link, which macOS follows and Linux and Windows do not: name the file itself", link, target)
	}
	if refused != nil {
		t.Skip(noHardLinks)
	}
	if err := os.Link(target, link); err != nil {
		t.Fatalf("the hard link %s could not be planted: %v", link, err)
	}
}

// probeLinks makes one link in dir, a temp folder of the test's own, and is the system's refusal of it.
func probeLinks(dir string) error {
	return os.Symlink("target", filepath.Join(dir, "link"))
}

// skipRefused skips t with NoLinks when the probe was refused.
func skipRefused(t testing.TB, refused error) {
	t.Helper()
	if refused != nil {
		t.Skip(NoLinks)
	}
}

// plant is Link with the probe's answer given.
func plant(t testing.TB, refused error, target, link string) {
	t.Helper()
	skipRefused(t, refused)
	// Looked for before the link is made, so a target that leads through the link itself is not there.
	at, err := targetPath(target, link)
	if err != nil {
		t.Fatalf("the link %s could not be planted: %v", link, err)
	}
	_, err = os.Stat(at)
	missing := errors.Is(err, fs.ErrNotExist)
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("the link %s could not be planted: %v", link, err)
	}
	if !missing {
		return
	}
	t.Cleanup(func() {
		if fi, err := os.Stat(at); err == nil && fi.IsDir() {
			t.Errorf("testkit: the link %s was made before its target %s, which is a folder now: make the target first", link, at)
		}
	})
}

// targetPath is where the text target of a link at link leads, as os.Symlink reads it to pick the
// kind of link on Windows: a relative text from the link's own folder, and there a text that starts
// with a separator from the link's volume. It does not shorten a "..", which after a linked folder
// is not the folder before it, and it is absolute, so a later change of working folder moves nothing.
func targetPath(target, link string) (string, error) {
	at := target
	if !filepath.IsAbs(target) {
		dir, _ := filepath.Split(link)
		if target != "" && os.IsPathSeparator(target[0]) {
			dir = filepath.VolumeName(link)
		}
		at = dir + target
	}
	if filepath.IsAbs(at) {
		return at, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("the working folder could not be read: %w", err)
	}
	return wd + string(os.PathSeparator) + at, nil
}
