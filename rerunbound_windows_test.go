package testkit

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// leftChildEnds is the left child's end on Windows: the wrapper's Job Object ends it when the
// wrapper's Rerun returns, so it is gone by now, read by the pid the wrapper wrote.
func leftChildEnds(t *testing.T, out string) {
	t.Helper()
	b, err := os.ReadFile(out + ".pid")
	if err != nil {
		t.Fatalf("the wrapper wrote no pid of its child: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("the wrapper wrote %q, not its child's pid", b)
	}
	if left := survivors(t, pid); len(left) > 0 {
		t.Errorf("the child its parent left, pid %d, still ran once the parent's Rerun returned, its Job Object closed", pid)
	}
}
