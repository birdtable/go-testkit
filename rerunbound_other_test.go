//go:build !windows

package testkit

import (
	"os"
	"strings"
	"testing"
	"time"
)

// leftChildEnds is the left child's end on a system with no Job Object: its own -test.timeout. A
// Rerun child that exits by itself is not killed with its group, so what it left runs on. Its output
// at out is read until go test's timeout line is in it: no process of this test waits for it, since
// its parent is gone.
func leftChildEnds(t *testing.T, out string) {
	t.Helper()
	limit := time.Now().Add(Scale(t, 30*time.Second, rerunStretch, 0))
	for {
		got, err := os.ReadFile(out)
		if err == nil && strings.Contains(string(got), "panic: test timed out after") {
			return
		}
		if time.Now().After(limit) {
			t.Fatalf("the child its parent left is still running past the deadline it was given and its grace (read %v):\n%s", err, got)
		}
		<-time.After(50 * time.Millisecond)
	}
}
