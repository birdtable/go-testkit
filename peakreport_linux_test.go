package testkit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// exitCode is the code the testing package exits with after a test's panic, as exitWord's child does.
const exitCode = 2

// On Linux a child of RerunPeaks that ends before its Main returns gives no report of its peak, and
// its resident set size reads -1, with errors.ErrUnsupported when the run has no error of its own:
// never the wait's rusage, which is not the child's own there, and never 0.
func TestRerunPeaksReadsAChildThatEndsBeforeItsMainReturnsAsMinusOneOnLinux(t *testing.T) {
	t.Parallel()
	code, out, peaks, err := RerunPeaks(bounded(t), testCap, exitWord)
	if code != exitCode {
		t.Fatalf("the child that panics before its Main returns: code %d; want %d:\n%s", code, exitCode, out)
	}
	if peaks.RSS != -1 || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("RerunPeaks read a peak resident set size of %d bytes, %v, for a child that gave no report; want -1 and errors.ErrUnsupported", peaks.RSS, err)
	}
}

// On Linux a child of RerunViaPeaks that ends before its Main returns gives no report either, and its
// resident set size reads -1 with errors.ErrUnsupported, behind a wrapper that waits for it and
// behind env: never the wrapper's wait's rusage, which counts the child, the wrapper and the peak exec
// carries in from this process.
func TestRerunViaPeaksReadsAChildThatGivesNoReportAsMinusOneOnLinux(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, wrapper := range [][]string{{self, wrapWord}, {execWrapper}} {
		code, out, peaks, err := RerunViaPeaks(bounded(t), testCap, wrapper, exitWord)
		if code != exitCode {
			t.Fatalf("behind %q, the child that panics before its Main returns: code %d; want %d:\n%s", wrapper, code, exitCode, out)
		}
		if peaks.RSS != -1 || !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("behind %q, RerunViaPeaks read a peak resident set size of %d bytes, %v, for a child that gave no report; want -1 and errors.ErrUnsupported", wrapper, peaks.RSS, err)
		}
	}
}

// A child's report is written only by a process that is a Rerun child, its environment naming the
// helper and the file and its arguments running the helper alone, and only into the file it names,
// which it opens to write and never makes, through no symbolic link.
func TestAPeakReportIsWrittenOnlyByARerunChildIntoTheFileItWasGiven(t *testing.T) {
	t.Parallel()
	child := []string{"-test.run=" + helperRun, "-test.count=1"}
	cases := []struct {
		name  string
		start func(file string) []string
		args  []string
		plant func(t *testing.T, dir, file string) (read string)
		wrote bool
	}{
		{
			name:  "a Rerun child, into the empty file it was given",
			start: func(file string) []string { return []string{helperVar + `=["touch"]`, peakVar + "=" + file} },
			args:  child,
			wrote: true,
		},
		{
			name:  "a process whose environment names no helper",
			start: func(file string) []string { return []string{peakVar + "=" + file} },
			args:  child,
		},
		{
			name:  "a process whose arguments run more than the helper",
			start: func(file string) []string { return []string{helperVar + `=["touch"]`, peakVar + "=" + file} },
			args:  []string{"-test.run=.", "-test.count=1"},
		},
		{
			name:  "a file that is not there",
			start: func(file string) []string { return []string{helperVar + `=["touch"]`, peakVar + "=" + file} },
			args:  child,
			plant: func(t *testing.T, _, file string) string {
				t.Helper()
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				return file
			},
		},
		{
			name:  "a symbolic link to an empty file",
			start: func(file string) []string { return []string{helperVar + `=["touch"]`, peakVar + "=" + file} },
			args:  child,
			plant: func(t *testing.T, dir, file string) string {
				t.Helper()
				target := filepath.Join(dir, "target")
				if err := os.Rename(file, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, file); err != nil {
					t.Fatal(err)
				}
				return target
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			file := filepath.Join(dir, "peak")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			read := file
			if c.plant != nil {
				read = c.plant(t, dir, file)
			}
			reportPeak(c.start(file), c.args)()
			b, err := os.ReadFile(read)
			switch {
			case errors.Is(err, fs.ErrNotExist) && !c.wrote:
			case err != nil:
				t.Fatalf("reading %s: %v", read, err)
			case c.wrote:
				if n, err := strconv.ParseInt(string(b), 10, 64); err != nil || n <= 0 {
					t.Errorf("the report holds %q; want a peak above 0 bytes", b)
				}
			case len(b) != 0:
				t.Errorf("the report wrote %q to %s; want nothing written, and no file made", b, read)
			}
		})
	}
}

// The file a child of RerunPeaks reports into is in a folder of its own that only its owner can
// open, holds nothing until the child writes it, reads as no report while it is empty, and is gone
// with its folder once done.
func TestAPeakFileIsInAFolderOnlyItsOwnerCanOpen(t *testing.T) {
	t.Parallel()
	entry, read, done, err := askPeak()
	if err != nil {
		t.Fatalf("askPeak: %v", err)
	}
	file, named := strings.CutPrefix(entry, peakVar+"=")
	if !named || file == "" {
		done()
		t.Fatalf("askPeak gave the entry %q; want %s=<file>", entry, peakVar)
	}
	dir := filepath.Dir(file)
	info, err := os.Stat(dir)
	if err != nil {
		done()
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("the folder %s has mode %v; want -rwx------", dir, perm)
	}
	if info, err := os.Stat(file); err != nil || info.Size() != 0 || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("the file %s: %v, %v; want an empty file only its owner can open", file, info, err)
	}
	if n, err := read(); n != -1 || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("the empty file read %d, %v; want -1 and errors.ErrUnsupported", n, err)
	}
	done()
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder %s once done: %v; want it gone", dir, err)
	}
}

// On Linux a child of RerunViaPeaks that touches 64 MiB, started through a wrapper by a parent that
// held 64 MiB more than the band's top, reads its own peak within the band: behind a wrapper that
// starts it and waits for it, and behind env, which becomes it by exec. The wrapper's wait reads at
// least the parent's peak there, as the kernel carries it through the wrapper's exec, and env's exec
// keeps it in the child's own rusage; the child's report from Main counts the child alone.
//
// What it costs when this fails: a test that bounds the memory of a child it runs in a sandbox reads
// its own process's peak, which every test before it raised, and fails a child that kept to its bound.
func TestRerunViaPeaksReadsTheChildsOwnPeakNotItsParentsOnLinux(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, wrapper := range [][]string{{self, wrapWord}, {execWrapper}} {
		if peak := raisedGrandchild(t, wrapper...); peak < peakAtLeast || peak > peakAtMost {
			t.Errorf("behind %q, a peak resident set size of %d bytes for a child that touched %d, started by a parent that held %d; want its own, %d to %d bytes", wrapper, peak, touchedBytes, raisedBytes, peakAtLeast, peakAtMost)
		}
	}
}
