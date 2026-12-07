package testkit

import (
	"context"
	"errors"
	"testing"
)

// A child of RerunPeaks that touches 64 MiB reads a peak resident set size of 64 MiB or more on every
// system, and on macOS a peak physical footprint of 64 MiB or more, each at most four times it (eight in a -race build, see peakTimes).
//
// What it costs when this fails: a test that bounds a child's memory by its footprint on macOS reads a
// figure taken after the child's memory was gone, or in the wrong unit, and passes a child that broke
// its bound.
func TestRerunPeaksReadsAChildThatTouches64MiBAtOrAboveIt(t *testing.T) {
	t.Parallel()
	code, out, peaks, err := RerunPeaks(bounded(t), testCap, "touch")
	if err != nil || code != 0 {
		t.Fatalf("RerunPeaks: code %d, %v; want 0 and no error:\n%s", code, err, out)
	}
	if peaks.RSS < touchedBytes || peaks.RSS > peakAtMost {
		t.Errorf("RerunPeaks read a peak resident set size of %d bytes for a child that touched %d; want %d to %d", peaks.RSS, touchedBytes, touchedBytes, peakAtMost)
	}
	if footprintGiven && (peaks.Footprint < touchedBytes || peaks.Footprint > peakAtMost) {
		t.Errorf("RerunPeaks read a peak footprint of %d bytes for a child that touched %d; want %d to %d", peaks.Footprint, touchedBytes, touchedBytes, peakAtMost)
	}
}

// A child of RerunPeaks that allocates nothing reads a peak resident set size, and on macOS a peak
// physical footprint, at least nine tenths of 64 MiB below that of a child that touched 64 MiB, and
// above 0. On Linux its resident set size may instead be up to this process's own peak, the floor the
// kernel gives a child's figure (RerunPeak says how): under -race on arm64 that is about 110 MB, more
// than the 64 MiB child's figure less nine tenths of 64 MiB.
//
// What it costs when this fails: a figure that is a floor or the parent's present usage, not the
// child's own memory, reads every child as large, and a test that bounds a child's memory fails
// children that kept to it, or passes them all where its bound is above the floor.
func TestRerunPeaksOfAChildThatAllocatesNothingStaysWellBelowOneThatTouches64MiB(t *testing.T) {
	t.Parallel()
	_, out, touched, err := RerunPeaks(bounded(t), testCap, "touch")
	if err != nil {
		t.Fatalf("RerunPeaks of the child that touches: %v\n%s", err, out)
	}
	code, out, idle, err := RerunPeaks(bounded(t), testCap, "idle")
	if err != nil || code != 0 {
		t.Fatalf("RerunPeaks of the child that allocates nothing: code %d, %v; want 0 and no error:\n%s", code, err, out)
	}
	floor := startFloor(t)
	if idle.RSS <= 0 || idle.RSS > max(touched.RSS-peakAtLeast, floor) {
		t.Errorf("a peak resident set size of %d bytes for the child that allocates nothing, beside %d for the one that touched %d and this process's own peak of %d; want above 0 and %d or less", idle.RSS, touched.RSS, touchedBytes, floor, max(touched.RSS-peakAtLeast, floor))
	}
	if footprintGiven && (idle.Footprint <= 0 || idle.Footprint > touched.Footprint-peakAtLeast) {
		t.Errorf("a peak footprint of %d bytes for the child that allocates nothing, beside %d for the one that touched %d; want above 0 and %d or less", idle.Footprint, touched.Footprint, touchedBytes, touched.Footprint-peakAtLeast)
	}
}

// Where the system gives no peak physical footprint, on Linux and Windows, RerunPeaks reads it as -1,
// never 0, with no error for a child that ran. A RerunPeaks or RerunViaPeaks that starts no child reads
// both figures as -1, with ErrRefused, on every system.
//
// What it costs when this fails: a test that bounds a child's footprint reads 0 bytes where there is no
// figure, under any bound, and passes on Linux and Windows what it would fail on macOS.
func TestRerunPeaksReadsAFootprintTheSystemGivesNoneOfAsMinusOne(t *testing.T) {
	t.Parallel()
	code, out, peaks, err := RerunPeaks(bounded(t), testCap, "idle")
	if err != nil || code != 0 {
		t.Fatalf("RerunPeaks: code %d, %v; want 0 and no error:\n%s", code, err, out)
	}
	if !footprintGiven && peaks.Footprint != -1 {
		t.Errorf("RerunPeaks read a peak footprint of %d bytes on a system that gives none; want -1", peaks.Footprint)
	}
	code, _, peaks, err = RerunPeaks(context.Background(), testCap, "touch")
	if !errors.Is(err, ErrRefused) || code != -1 || peaks != (Peaks{RSS: -1, Footprint: -1}) {
		t.Errorf("RerunPeaks with no deadline: code %d, %+v, %v; want -1, both figures -1 and ErrRefused", code, peaks, err)
	}
	code, _, peaks, err = RerunViaPeaks(bounded(t), testCap, []string{"bin/wrapper"}, "touch")
	if !errors.Is(err, ErrRefused) || code != -1 || peaks != (Peaks{RSS: -1, Footprint: -1}) {
		t.Errorf("RerunViaPeaks behind a wrapper with no absolute path: code %d, %+v, %v; want -1, both figures -1 and ErrRefused", code, peaks, err)
	}
}
