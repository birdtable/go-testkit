package testkit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTarget makes an empty file named target in a temp folder of t's own, and is its path.
func writeTarget(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatalf("the target could not be written: %v", err)
	}
	return p
}

// HardLink makes a second name of the target file.
//
// What it costs when this fails: a test of what a second name of a file does runs on two files.
func TestHardLinkGivesTheFileASecondName(t *testing.T) {
	t.Parallel()
	target := writeTarget(t)
	link := filepath.Join(filepath.Dir(target), "link")
	HardLink(t, target, link)
	a, errA := os.Lstat(target)
	b, errB := os.Lstat(link)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Errorf("the link is not the target's file: %v, %v", errA, errB)
	}
}

// A target that is a symbolic link fails the test, naming both, and nothing is planted.
//
// What it costs when this fails: the test links the file on macOS and the symbolic link on Linux and
// Windows, and is green on both while it tests two different things.
func TestAHardLinkToASymbolicLinkFailsTheTestNamingBoth(t *testing.T) {
	t.Parallel()
	Links(t)
	file := writeTarget(t)
	target := filepath.Join(filepath.Dir(file), "symbolic")
	link := filepath.Join(filepath.Dir(file), "link")
	Link(t, file, target)
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		HardLink(tb, target, link)
	})
	if r.skipped != "" || !strings.Contains(r.failed, target) || !strings.Contains(r.failed, link) || !strings.Contains(r.failed, "is a symbolic link") {
		t.Errorf("skipped with %q and failed with %q, want a failure that names the link %s and its target %s", r.skipped, r.failed, link, target)
	}
	if _, err := os.Lstat(link); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a symbolic link as the target planted a link: %v", err)
	}
	// The look comes before the skip, so the test fails where no hard link is made too.
	refused := record(t, func(tb testing.TB) {
		tb.Helper()
		plantHard(tb, errors.New("refused"), target, link)
	})
	if refused.skipped != "" || !strings.Contains(refused.failed, "is a symbolic link") {
		t.Errorf("with the probe refused: skipped with %q and failed with %q, want the failure and no skip", refused.skipped, refused.failed)
	}
}

// With the probe refused, HardLink skips with its message and plants nothing. The refused case runs on
// a recording TB, as a subtest that skips is a skip in the run's report.
//
// What it costs when this fails: a test on a disk that makes no hard link fails for the disk, or goes
// on without its link and passes.
func TestARefusedHardLinkProbeSkipsAndPlantsNothing(t *testing.T) {
	t.Parallel()
	target := writeTarget(t)
	link := filepath.Join(filepath.Dir(target), "link")
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		plantHard(tb, errors.New("refused"), target, link)
		tb.Error("the test went on past a refused probe")
	})
	if r.skipped != noHardLinks || r.failed != "" {
		t.Errorf("a refused probe: skipped with %q and failed with %q, want a skip with noHardLinks", r.skipped, r.failed)
	}
	if _, err := os.Lstat(link); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused probe planted a link: %v", err)
	}
}

// A link that is refused after the probe was not fails the test, and is no skip.
//
// What it costs when this fails: a test whose own link could not be made, as between two disks, is
// reported as skipped and nobody sees that it never ran.
func TestAHardLinkRefusedAfterTheProbeFailsTheTest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		plantHard(tb, nil, filepath.Join(dir, "absent"), link)
	})
	if r.skipped != "" || !strings.Contains(r.failed, link) {
		t.Errorf("skipped with %q and failed with %q, want a failure that names %s", r.skipped, r.failed, link)
	}
}
