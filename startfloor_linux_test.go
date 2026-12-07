package testkit

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// startFloor is this process's own peak resident set size, VmHWM in /proc/self/status, in bytes. On
// Linux a child's figure is at least its parent's peak at the child's start, so a child that holds
// less reads this much at most, as this is read after the child has ended.
func startFloor(t *testing.T) int64 {
	t.Helper()
	status, err := os.Open("/proc/self/status")
	if err != nil {
		t.Fatalf("reading this process's peak: %v", err)
	}
	defer status.Close()
	lines := bufio.NewScanner(status)
	for lines.Scan() {
		kib, found := strings.CutPrefix(lines.Text(), "VmHWM:")
		if !found {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(kib), "kB")), 10, 64)
		if err != nil {
			t.Fatalf("this process's peak, %q: %v", lines.Text(), err)
		}
		return n << 10
	}
	t.Fatalf("this process's status has no VmHWM line: %v", lines.Err())
	return 0
}
