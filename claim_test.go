package testkit

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// named is a recorder of t that gives the test name name, so one test stands for several live ones
// whose failures it keeps; its Cleanup is t's, so its holds end when t does.
type named struct {
	*recorder
	name string
}

func (n named) Name() string { return n.name }

// as is t under the test name name.
func as(t *testing.T, name string) named {
	t.Helper()
	return named{&recorder{TB: t}, name}
}

// TestClaimFailsASecondLiveTestNamingTheFolderAndTheFirst: TestA claims a folder, written with a
// separator at its end, and TestB, live beside it, claims the same folder written without one: TestB
// fails with one error naming the folder and TestA, and TestA passes. A test whose name only starts
// with TestA's is not its subtest, and fails too.
//
// What it costs when this fails: two parallel cases write one folder, and the run passes or fails by
// which case ran first.
func TestClaimFailsASecondLiveTestNamingTheFolderAndTheFirst(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b, ab := as(t, "TestA"), as(t, "TestB"), as(t, "TestAB")
	Claim(a, dir+string(filepath.Separator))
	Claim(b, dir)
	Claim(ab, dir)
	if a.failed != "" {
		t.Errorf("TestA, which claimed %s first, failed: %s", dir, a.failed)
	}
	for _, other := range []named{b, ab} {
		if n := strings.Count(other.failed, "Claim: "); n != 1 || !strings.Contains(other.failed, dir+" is held by TestA") {
			t.Errorf("%s claimed %s while TestA held it: %d errors, %q; want one naming the folder and TestA", other.name, dir, n, other.failed)
		}
	}
}

// TestClaimFromParallelTestsLetsOneHoldAFolder: eight tests claim one folder at once, from goroutines
// of their own: one holds it and seven fail.
//
// What it costs when this fails: Claim from parallel tests races on its table, and two of them hold
// one folder, or the binary stops on a concurrent map write.
func TestClaimFromParallelTestsLetsOneHoldAFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tests := make([]named, 8)
	var wg sync.WaitGroup
	for i := range tests {
		tests[i] = as(t, fmt.Sprintf("TestP%d", i))
		wg.Go(func() { Claim(tests[i], dir) })
	}
	wg.Wait()
	held := 0
	for _, p := range tests {
		if p.failed == "" {
			held++
		}
	}
	if held != 1 {
		t.Errorf("%d of %d parallel tests hold %s, want 1", held, len(tests), dir)
	}
}

// TestClaimLetsATestItsAncestorsAndItsSubtestsHoldOneFolder: a test and its subtest each claim one
// folder, in either order, and a test claims a folder twice: none fails. Once the subtest has ended,
// another test claims the folder it held and passes.
//
// What it costs when this fails: a test that hands its own folder to its subtests fails, or a folder
// stays held after its test ended, and a later test fails on a holder that is gone.
func TestClaimLetsATestItsAncestorsAndItsSubtestsHoldOneFolder(t *testing.T) { //nolint:paralleltest // serial: its subtest ends before the test claims the folder the subtest held, and a parallel subtest would end after.
	first, then, after := t.TempDir(), t.TempDir(), t.TempDir()
	parent := &recorder{TB: t}
	Claim(parent, first, first)
	t.Run("sub", func(t *testing.T) {
		sub := &recorder{TB: t}
		Claim(sub, first, then, after)
		Claim(parent, then)
		if sub.failed != "" || parent.failed != "" {
			t.Errorf("a test and its subtest claimed one folder: the subtest failed %q, the parent %q", sub.failed, parent.failed)
		}
	})
	c := as(t, "TestC")
	if Claim(c, after); c.failed != "" {
		t.Errorf("TestC claimed %s after the subtest that held it ended: %s", after, c.failed)
	}
}
