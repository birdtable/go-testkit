package testkit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// countedWaits is what a removal did in a test: each wait it asked for, none of which passes, and what
// it said.
type countedWaits struct {
	waits []time.Duration
	said  bytes.Buffer
}

// removal is newRemoval, waiting for nothing: at each wait it calls after, where that is not nil, with
// the number of waits so far.
func (w *countedWaits) removal(after func(n int)) removal {
	r := newRemoval()
	r.sleep = func(d time.Duration) {
		w.waits = append(w.waits, d)
		if after != nil {
			after(len(w.waits))
		}
	}
	r.said = &w.said
	return r
}

// TestARunsRemovalWaitsTenSecondsInAll: the removal every run is given waits longer before each try than
// before the last, 10 s in all, and says what it does on the process's stderr.
//
// What it costs when this fails: a test binary on Windows fails on a program that would have been let go,
// or hangs at its end on one that never is, or waits with no word of why.
func TestARunsRemovalWaitsTenSecondsInAll(t *testing.T) {
	t.Parallel()
	r := confOf(nil).removal
	var sum, last time.Duration
	for i, w := range r.waits {
		if w <= last {
			t.Errorf("wait %d is %s, after one of %s, want each longer than the last", i+1, w, last)
		}
		sum, last = sum+w, w
	}
	if sum != 10*time.Second {
		t.Errorf("the waits are %s in all, want 10s", sum)
	}
	if r.said != os.Stderr { //nolint:forbidigo // cli.errors.3: the row holds that the run's own stderr is where it is said
		t.Error("the removal says what it does elsewhere than on stderr")
	}
}

// TestAnErrorNoWaitEndsIsNotTriedAgain: a removal that fails with another error than a refusal another
// process can end, as os.RemoveAll fails for a path that ends in a dot on every system, is returned with
// no wait and nothing said.
//
// What it costs when this fails: a run whose folder can never be removed ends 10 s later than it must.
func TestAnErrorNoWaitEndsIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var w countedWaits
	if err := removeOwn(dir+string(filepath.Separator)+".", w.removal(nil)); err == nil {
		t.Fatal("a removal of a path that ends in a dot passed, so the row holds nothing")
	}
	if len(w.waits) != 0 || w.said.Len() != 0 {
		t.Errorf("it waited %v and said %q, want no wait and no word", w.waits, w.said.String())
	}
}
