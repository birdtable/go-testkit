//go:build linux || darwin

package testkit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A child that prints its marker and then hangs is killed there, with no error and what it printed,
// and the grandchild it started, in its group, is gone too.
//
// What it costs when this fails: a crash test's child, or the grandchild it started, goes on writing
// after the point it was to crash at, and the test reads a state no crash leaves; or the test waits out
// its deadline and reads a hang as a crash.
func TestRerunKillAtKillsAChildAndItsGrandchildAtItsMarker(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A grandchild the kill missed is released at the end, so it does not outlive the test.
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "release"), nil, 0o600) })
	out, err := RerunKillAt(bounded(t), testCap, killMarker, markWord, dir)
	if err != nil || !bytes.Contains(out, []byte(killMarker)) {
		t.Fatalf("the child that printed its marker: %v; want no error and the marker printed\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(t.Context(), Scale(t, 10*time.Second, rerunStretch, 0))
	defer cancel()
	if err := awaitGone(ctx, filepath.Join(dir, "ready")); err != nil {
		t.Errorf("the grandchild in the killed child's group: %v", err)
	}
}

// A child that never prints its marker is ErrNotKilled: at its deadline, ErrEnded too; when it exits
// by itself, its code, and not ErrEnded.
//
// What it costs when this fails: a crash test whose child never reached its crash point passes, and
// reads what the child left as what a crash leaves.
func TestRerunKillAtFailsAChildThatNeverPrintsItsMarker(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("release tier: waits out a 2 s deadline")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if out, err := RerunKillAt(ctx, testCap, killMarker, "hang"); !errors.Is(err, ErrNotKilled) || !errors.Is(err, ErrEnded) {
		t.Errorf("the hung child: %v; want ErrNotKilled and ErrEnded\n%s", err, out)
	}
	out, err := RerunKillAt(bounded(t), testCap, killMarker, "fail")
	if !errors.Is(err, ErrNotKilled) || errors.Is(err, ErrEnded) || !strings.Contains(err.Error(), "code 1 before it printed its marker") {
		t.Errorf("the failed child: %v; want ErrNotKilled, its code 1 before its marker, and not ErrEnded\n%s", err, out)
	}
}

// A child that writes past the cap before its marker is cut there, as Rerun cuts it: ErrOutputCap and
// ErrNotKilled, and at most the cap of each stream.
//
// What it costs when this fails: a crash test's child that floods fills the test's memory before its
// marker, or is read as killed at it.
func TestRerunKillAtCutsAChildsOutputPastItsCap(t *testing.T) {
	t.Parallel()
	const small = 1 << 10
	out, err := RerunKillAt(bounded(t), small, killMarker, "flood")
	if !errors.Is(err, ErrOutputCap) || !errors.Is(err, ErrNotKilled) || errors.Is(err, ErrEnded) || len(out) == 0 || len(out) > 2*small {
		t.Errorf("the flood held to %d bytes: %v, printed %d bytes; want ErrOutputCap and ErrNotKilled, not ErrEnded, and at most %d of each stream", small, err, len(out), small)
	}
}
