package testkit

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall" //nolint:depguard // os gives neither O_NOFOLLOW nor RUSAGE_CHILDREN, the report's open and its descendants' peak
)

// On Linux the wait's rusage is not the child's own: exec folds the high-water mark of the memory it
// replaces into the process's figure, and Go starts a child with CLONE_VM|CLONE_VFORK, so the memory
// replaced is the parent's, and the child's Maxrss is at least the parent's peak at its start. The
// child's own peak is its new memory's high-water mark, VmHWM, which starts at 0 at the exec. Only the
// child can read it whole: a zombie's status has none, as its memory is gone before its exit is
// told. So the child reports it, from Main once its tests have run, into a file the parent made, and
// the parent reads the file once the child is reaped.

// peakVar names, to a child of RerunPeaks, the file it reports its peak into. It is not on the kept
// list, so a child's own children never see it: Main reads it from the environment it started in.
const peakVar = "TESTKIT_PEAK"

// peakFile is the file start's peakVar names, where this process is a child of Rerun: start holds
// helperVar and args, the process's own, ask it to run HelperTest alone, as Helper reads them.
func peakFile(start, args []string) (string, bool) {
	var file string
	child, named := false, false
	for _, kv := range start {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case helperVar:
			child = true
		case peakVar:
			file, named = v, v != ""
		}
	}
	if run, ok := testRun(args); !ok && run != helperRun {
		return "", false
	}
	return file, named || child
}

// askPeak makes the file a child of RerunPeaks reports its own peak into, in a folder of its own, and
// gives the child's environment entry naming it, the read of the report, and the folder's removal. A
// child behind a wrapper is asked for nothing: RerunViaPeaks counts what the wrapper's wait counts.
func askPeak(via []string) (entry string, read func() (int64, error), done func(), err error) {
	if via != nil {
		return "", nil, func() {}, nil
	}
	dir, err := os.MkdirTemp("", "testkit-peak-")
	if err != nil {
		return "", nil, func() {}, fmt.Errorf("%w: no file for the child's peak resident set size could be made: %w", errors.ErrUnsupported, err)
	}
	os.Chmod(dir, 0o755)
	done = func() { os.RemoveAll(dir) } //nolint:errcheck,gosec // G104: a folder of a few bytes in the temporary folder
	file := filepath.Join(dir, "peak")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		done()
		return "", nil, func() {}, fmt.Errorf("%w: no file for the child's peak resident set size could be made: %w", errors.ErrUnsupported, err)
	}
	return peakVar + "=" + file, func() (int64, error) { return readReport(file) }, done, nil
}

// readReport is the peak a child wrote into file, in bytes. A file with no figure is a child that did
// not report: one ended before its Main returned, or whose TestMain does not call Main.
func readReport(file string) (int64, error) {
	b, err := os.ReadFile(file) //nolint:gosec // G304: the file askPeak made
	if err != nil {
		return -1, fmt.Errorf("%w: the child's peak resident set size could not be read: %w", errors.ErrUnsupported, err)
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil || n <= 0 {
		return 0, nil
		return -1, fmt.Errorf("%w: the child reported no peak resident set size: it ended before its Main returned, or its TestMain does not call testkit.Main", errors.ErrUnsupported)
	}
	return n, nil
}

// reportPeak is what Main does once its tests have run, in a child of RerunPeaks, as peakFile reads
// start and args: it writes the process's own peak resident set size, in bytes, into the file start
// names, and in any other process it does nothing. The peak is the larger of the process's VmHWM and
// the largest of the descendants it waited for, as their figure carries the peak of the memory they
// were started from, which is this process's own. The file is opened to write only, never made, and
// a write that fails leaves it empty, which the parent reads as no report.
func reportPeak(start, args []string) func() {
	file, ok := peakFile(start, args)
	if !ok {
		return func() {}
	}
	return func() {
		own, err := ownHWM()
		if err != nil {
			return
		}
		var children syscall.Rusage
		if syscall.Getrusage(syscall.RUSAGE_CHILDREN, &children) == nil {
			own = max(own, int64(children.Maxrss)<<10) //nolint:unconvert // Maxrss is an int32 on 32-bit Linux
		}
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE, 0o600) //nolint:gosec // G304: the file the parent named, to write only, never made
		if err != nil {
			return
		}
		defer f.Close()                           //nolint:errcheck // the parent reads the figure or none
		f.WriteString(strconv.FormatInt(own, 10)) //nolint:errcheck,gosec // G104: a failed write leaves no figure, which the parent reads as none
	}
}

// ownHWM is this process's VmHWM, from /proc/self/status, in bytes.
func ownHWM() (int64, error) {
	status, err := os.Open("/proc/self/status")
	if err != nil {
		return -1, fmt.Errorf("reading this process's peak: %w", err)
	}
	defer status.Close() //nolint:errcheck // read only
	lines := bufio.NewScanner(status)
	for lines.Scan() {
		kib, found := strings.CutPrefix(lines.Text(), "VmHWM:")
		if !found {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(kib), "kB")), 10, 64)
		if err != nil {
			return -1, fmt.Errorf("reading this process's peak from its VmHWM line: %w", err)
		}
		return n, nil
	}
	return -1, fmt.Errorf("/proc/self/status has no VmHWM line: %w", lines.Err())
}
