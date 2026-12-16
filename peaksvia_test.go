//go:build darwin || linux

package testkit

import (
	"os"
	"testing"
)

// execWrapper is a wrapper that becomes the command line it is given, by exec, with the environment it
// was handed.
const execWrapper = "/usr/bin/env"

// A child of RerunViaPeaks that touches 64 MiB, behind a wrapper that starts it and waits for it, reads
// a peak resident set size of 64 MiB or more, as the wrapper's wait counts it on macOS and the child's
// own report on Linux; on macOS the footprint
// there is the wrapper's own, at least nine tenths of 64 MiB below that. Behind env, which becomes the
// child by exec, both figures are 64 MiB or more, the footprint on macOS.
//
// What it costs when this fails: a test that runs its helper inside a sandbox and bounds its memory
// reads the sandbox's figure, or none, and passes a child that broke its bound.
func TestRerunViaPeaksCountsTheChildAWrapperWaitsForOrBecomes(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	code, out, peaks, err := RerunViaPeaks(bounded(t), testCap, []string{self, wrapWord}, "touch")
	if err != nil || code != 0 {
		t.Fatalf("RerunViaPeaks behind the waiting wrapper: code %d, %v; want 0 and no error:\n%s", code, err, out)
	}
	if peaks.RSS < touchedBytes || peaks.RSS > peakAtMost {
		t.Errorf("behind the waiting wrapper, a peak resident set size of %d bytes for a child that touched %d; want %d to %d", peaks.RSS, touchedBytes, touchedBytes, peakAtMost)
	}
	if footprintGiven && (peaks.Footprint <= 0 || peaks.Footprint > peaks.RSS-peakAtLeast) {
		t.Errorf("behind the waiting wrapper, a peak footprint of %d bytes, beside a resident set size of %d; want the wrapper's own, above 0 and %d or less", peaks.Footprint, peaks.RSS, peaks.RSS-peakAtLeast)
	}
	code, out, peaks, err = RerunViaPeaks(bounded(t), testCap, []string{execWrapper}, "touch")
	if err != nil || code != 0 {
		t.Fatalf("RerunViaPeaks behind %s: code %d, %v; want 0 and no error:\n%s", execWrapper, code, err, out)
	}
	if peaks.RSS < touchedBytes || peaks.RSS > peakAtMost {
		t.Errorf("behind %s, a peak resident set size of %d bytes for a child that touched %d; want %d to %d", execWrapper, peaks.RSS, touchedBytes, touchedBytes, peakAtMost)
	}
	if footprintGiven && (peaks.Footprint < touchedBytes || peaks.Footprint > peakAtMost) {
		t.Errorf("behind %s, a peak footprint of %d bytes for a child that touched %d; want %d to %d", execWrapper, peaks.Footprint, touchedBytes, touchedBytes, peakAtMost)
	}
}
