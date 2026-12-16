package testkit

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// raiseWord is the helper's case that raises its own peak, then reruns a grandchild that touches 64
// MiB and prints the grandchild's peak resident set size after grandchildPeak. The words after it, if
// any, are a wrapper the grandchild is rerun behind, by RerunViaPeaks.
const raiseWord = "raise then touch"

// exitWord is the helper's case that panics inside its test, so it exits before its Main returns.
const exitWord = "panic before its Main returns"

// grandchildPeak comes before the figure raiseThenTouch prints.
const grandchildPeak = "the grandchild's peak resident set size: "

// raisedBytes is what raiseThenTouch holds while its grandchild runs: 64 MiB more than the band's top,
// so a figure that carried it would be above the band.
const raisedBytes = peakAtMost + touchedBytes

// raiseThenTouch holds raisedBytes, every page of it in RAM, while a RerunPeaks of a grandchild that
// touches 64 MiB runs, or a RerunViaPeaks behind wrapper where it is given, and prints the
// grandchild's figure.
func raiseThenTouch(t *testing.T, limit context.Context, wrapper []string) {
	t.Helper()
	held := make([]byte, raisedBytes)
	for i := 0; i < len(held); i += 4 << 10 {
		held[i] = 1
	}
	var code int
	var out []byte
	var peaks Peaks
	var err error
	if wrapper == nil {
		code, out, peaks, err = RerunPeaks(limit, testCap, "touch")
	} else {
		code, out, peaks, err = RerunViaPeaks(limit, testCap, wrapper, "touch")
	}
	runtime.KeepAlive(held)
	if err != nil || code != 0 {
		t.Fatalf("the grandchild's rerun behind %q: code %d, %v; want 0 and no error:\n%s", wrapper, code, err, out)
	}
	t.Log(grandchildPeak + strconv.FormatInt(peaks.RSS, 10))
}

// A child of RerunPeaks that touches 64 MiB, started by a process that held far more than that, reads
// its own peak, within the band of 64 MiB, on every system: not its parent's. On Linux the kernel
// carries the peak of the memory a program is started from into the new program's rusage, and Go
// starts a child from memory it shares with its parent, so the child's wait reads at least the
// parent's peak; RerunPeaks reads the child's own report there. The parent is itself a child here, so
// the peak it raises is not this test process's, which the other peak tests read beside.
//
// What it costs when this fails: a test that bounds a child's memory reads its own process's peak,
// which every test before it raised, and fails a child that kept to its bound, or passes every child
// where the bound is above the test process's peak.
func TestRerunPeaksReadsTheChildsOwnPeakNotItsParents(t *testing.T) {
	t.Parallel()
	if peak := raisedGrandchild(t); peak < peakAtLeast || peak > peakAtMost {
		t.Errorf("a peak resident set size of %d bytes for a child that touched %d, started by a parent that held %d; want its own, %d to %d bytes", peak, touchedBytes, raisedBytes, peakAtLeast, peakAtMost)
	}
}

// raisedGrandchild reruns raiseThenTouch, with wrapper's words after raiseWord, and is the
// grandchild's figure it printed.
func raisedGrandchild(t *testing.T, wrapper ...string) int64 {
	t.Helper()
	code, out, err := Rerun(bounded(t), testCap, append([]string{raiseWord}, wrapper...)...)
	if err != nil || code != 0 {
		t.Fatalf("Rerun of the parent that raises its peak: code %d, %v; want 0 and no error:\n%s", code, err, out)
	}
	_, after, found := strings.Cut(string(out), grandchildPeak)
	if !found {
		t.Fatalf("the parent printed no grandchild's figure:\n%s", out)
	}
	figure, _, _ := strings.Cut(after, "\n")
	peak, err := strconv.ParseInt(strings.TrimSpace(figure), 10, 64)
	if err != nil {
		t.Fatalf("the grandchild's figure %q: %v", figure, err)
	}
	return peak
}
