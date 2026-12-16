//go:build linux || darwin

package testkit

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestWhatATestStartedDiesWithTheTestProcess: a test process killed by SIGKILL, which runs no
// deferred code, while the program it started and that program's child run, leaves neither running:
// the reaper kills the program's group once the test process is gone, read by each pid. The test
// process is a Rerun child that starts the program, writes the pids and waits; the row kills it alone,
// by its pid, as go test's -timeout or a CI runner's cancel kills a test binary.
//
// What it costs when this fails: a test binary killed mid-run leaves the programs its tests started
// running on the machine, holding ports, files and the runner's job, until someone kills them by hand.
func TestWhatATestStartedDiesWithTheTestProcess(t *testing.T) {
	t.Parallel()
	pkg := plantProgram(t, progTree)
	if Build(pkg).Path() == "" { // built here, so the child takes the build and starts the program at once
		t.Fatalf("building the program: %+v", Build(pkg).Run())
	}
	pidsFile := filepath.Join(t.TempDir(), "pids")
	ctx, cancel := context.WithCancel(bounded(t))
	defer cancel()
	type ended struct {
		code int
		out  []byte
		err  error
	}
	done := make(chan ended, 1)
	go func() {
		code, out, err := Rerun(ctx, testCap, startTreeWord, pkg, pidsFile)
		done <- ended{code, out, err}
	}()
	if !awaitFile(ctx, pidsFile) {
		cancel()
		e := <-done
		t.Fatalf("the test process wrote no pids: code %d, %v\n%s", e.code, e.err, e.out)
	}
	b, err := os.ReadFile(pidsFile)
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for f := range strings.FieldsSeq(string(b)) {
		pid, err := strconv.Atoi(f)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	if len(pids) != 3 {
		t.Fatalf("the test process wrote %q, not its pid, the program's and the program's child's", b)
	}
	tp, err := os.FindProcess(pids[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := tp.Kill(); err != nil { // SIGKILL, to the test process alone
		t.Fatalf("killing the test process, pid %d: %v", pids[0], err)
	}
	e := <-done
	if left := survivors(t, pids[1], pids[2]); len(left) > 0 {
		t.Errorf("the test process, pid %d, was killed (code %d, %v), and of the program, pid %d, and its child, pid %d, these still ran: %v",
			pids[0], e.code, e.err, pids[1], pids[2], left)
	}
}
