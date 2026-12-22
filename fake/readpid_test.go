package fake

import (
	"fmt"
	"math"
	"strconv"
	"testing"
)

// readPid is the pid text holds, for a row that finds a process by a number a child wrote. One below 2,
// or wider than a pid_t, is an error with the text: os sends nothing to 0 or -1, but would to 1, and to
// the low 32 bits of a wider one. It is the root's own, copied, as no test file is imported.
func readPid(text string) (int, error) {
	pid, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("reading a pid: %w", err)
	}
	if pid < 2 || pid > math.MaxInt32 {
		return 0, fmt.Errorf("read %q, which is the pid of no process a test started", text)
	}
	return pid, nil
}

// A pid a row reads is refused below 2, past a pid_t and where it is no number, so none of these
// reaches os.FindProcess. No process is looked for here.
//
// What it costs when this fails: a row that reads a 1 kills init, or on a runner that is root, the host.
func TestAPidReadFromTextNamesAProcessATestCanHaveStarted(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"-1", "0", "1", "-2", "", "ready", "2 3", "4294967297", "2147483648"} {
		if pid, err := readPid(text); err == nil || pid != 0 {
			t.Errorf("%q: %d, %v; want 0 and an error", text, pid, err)
		}
	}
	if pid, err := readPid("2"); err != nil || pid != 2 {
		t.Errorf("\"2\": %d, %v; want 2", pid, err)
	}
}
