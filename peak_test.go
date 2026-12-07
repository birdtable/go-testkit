package testkit

import (
	"context"
	"errors"
	"testing"
)

// touchedBytes is what the helper's "touch" writes to, one byte a page: 64 MiB.
const touchedBytes = 64 << 20

// The band RerunPeak's figure for a child that touched touchedBytes is in, as fractions of touchedBytes:
// at least nine tenths of it, as all of it was in RAM at once, less any page the system took back; at
// most eight times it, with the test binary's own memory, the race detector's included: under -race on
// windows/amd64 a child's peak working set read 268537856 bytes, just over four times. A figure in the
// wrong unit is 1024 times too small or too large, outside it either way.
const (
	peakAtLeast = touchedBytes / 10 * 9
	peakAtMost  = touchedBytes * 8
)

// A child of RerunPeak that touches 64 MiB has a peak resident set size, in bytes, within the band
// of 64 MiB, on every system.
//
// What it costs when this fails: a test that bounds a child's memory with RerunPeak reads a figure in
// the system's own unit, 1024 times off on Linux, and passes or fails by the system it runs on, which
// is the branch on the system RerunPeak is there to save.
func TestRerunPeakReadsAChildThatTouches64MiBWithinABandOfIt(t *testing.T) {
	t.Parallel()
	code, out, peak, err := RerunPeak(bounded(t), testCap, "touch")
	if err != nil || code != 0 {
		t.Fatalf("RerunPeak: code %d, %v; want 0 and no error:\n%s", code, err, out)
	}
	if peak < peakAtLeast || peak > peakAtMost {
		t.Errorf("RerunPeak read a peak of %d bytes for a child that touched %d; want nine tenths to eight times that, %d to %d bytes", peak, touchedBytes, peakAtLeast, peakAtMost)
	}
}

// A RerunPeak that starts no child reads a peak of -1, with Rerun's refusal as its error.
//
// What it costs when this fails: a caller that checks the figure before the error reads 0 bytes, under
// any bound, for a child that never ran.
func TestRerunPeakThatStartsNoChildReadsMinusOne(t *testing.T) {
	t.Parallel()
	code, _, peak, err := RerunPeak(context.Background(), testCap, "touch")
	if !errors.Is(err, ErrRefused) || code != -1 || peak != -1 {
		t.Errorf("RerunPeak with no deadline: code %d, peak %d, %v; want -1, -1 and ErrRefused", code, peak, err)
	}
}
