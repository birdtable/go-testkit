package testkit

import (
	"os/exec"
	"testing"
)

// TestAJobsEndAfterItsCloseIsNothing: once a tree's Job handle is closed, its end does nothing and
// fails not, the order of a Kill whose kill of the child came first, then the child's Wait and the
// handle's close, then the Kill's end of the Job. The handle is never read after its close.
//
// What it costs when this fails: a Kill that killed the program fails, with killed false, and its end
// may name a handle Windows has since given another test's Job, and end that test's tree.
func TestAJobsEndAfterItsCloseIsNothing(t *testing.T) {
	t.Parallel()
	tr, err := newTree(new(exec.Cmd))
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := tr.end(); err != nil {
		t.Errorf("the Job's end after its close: %v, and want nothing done", err)
	}
	if tr.job != 0 {
		t.Errorf("the closed Job's handle is still %#x", tr.job)
	}
}
