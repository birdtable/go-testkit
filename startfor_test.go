package testkit

import (
	"bufio"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// installedTree is progTree built and installed in a folder of the test's own: a program on disk,
// as a release puts one there, for Program to start by its path.
func installedTree(t *testing.T) string {
	t.Helper()
	return Build(plantProgram(t, progTree)).Install(t, t.TempDir(), "tree")
}

// treePids reads the pid progTree prints for itself and for its child, killing it when it said
// something else.
func treePids(t testing.TB, r *Running) (leader, child int) {
	t.Helper()
	line, err := bufio.NewReader(r.Stdout()).ReadString('\n')
	pids := strings.Fields(line)
	if err == nil && len(pids) == 2 {
		leader, err = strconv.Atoi(pids[0])
		if err == nil {
			child, err = strconv.Atoi(pids[1])
		}
		if err == nil {
			return leader, child
		}
	}
	_ = r.Kill()
	t.Fatalf("the program said %q, %v, not its pid and its child's: %+v", line, err, r.Wait())
	return 0, 0
}

// TestAProgramStartedForATestEndsWithItsTreeAsTheTestEnds: a program on disk, started by its path
// with StartFor, is ended with the child it started once the test that started it has ended, read by
// both pids; the timeout is an hour, so the test's end alone is what ends them.
//
// What it costs when this fails: a test that starts an installed program leaves it and its children
// running past the test and the test binary, as a detached start does.
func TestAProgramStartedForATestEndsWithItsTreeAsTheTestEnds(t *testing.T) { //nolint:tparallel // its subtest is serial: the test reads the tree once the subtest has ended
	t.Parallel()
	path := installedTree(t)
	var leader, child int
	var r *Running
	t.Run("the test", func(st *testing.T) {
		r = Program(path).StartFor(st, time.Hour)
		leader, child = treePids(st, r)
	})
	if leader == 0 {
		return
	}
	select {
	case <-r.done:
	default:
		t.Errorf("the test that started the program ended, and the program, pid %d, was not yet waited for", leader)
	}
	if left := survivors(t, leader, child); len(left) > 0 { // which kills each, so the Wait below returns
		t.Errorf("the test that started the program ended, and pids %v of its tree, of %d and %d, still ran", left, leader, child)
	}
	if res := r.Wait(); res.Code != -1 {
		t.Errorf("the program the test's end ended has code %d, want -1: %+v", res.Code, res)
	}
}

// TestAProgramStartedForATestThatEndsByItselfLeavesNothingOfItsTree: a program on disk started by
// its path with StartFor that exits by itself, leaving its child running, keeps its code 0, and once
// the test that started it has ended the child is gone too, read by its pid.
//
// What it costs when this fails: a test of a command that starts a worker and exits leaves the worker
// running past the test and the test binary.
func TestAProgramStartedForATestThatEndsByItselfLeavesNothingOfItsTree(t *testing.T) { //nolint:tparallel // its subtest is serial: the test reads the tree once the subtest has ended
	t.Parallel()
	path := installedTree(t)
	var child int
	t.Run("the test", func(st *testing.T) {
		r := Program(path).StartFor(st, time.Hour, "exit")
		_, child = treePids(st, r)
		if res := r.Wait(); res.Code != 0 {
			st.Errorf("the program that ended by itself has %+v, want code 0", res)
		}
	})
	if child == 0 {
		return
	}
	if left := survivors(t, child); len(left) > 0 {
		t.Errorf("the test that started the program ended, and the child it left when it ended by itself, pid %d, still ran", child)
	}
}

// TestAProgramStartedForATestEndsWithItsTreeAtItsTimeout: a program on disk started by its path
// with StartFor is ended with the child it started when its timeout passes, while the test runs on:
// its Wait has code -1, saying its context ended it, and both pids are gone.
//
// What it costs when this fails: an installed program that hangs runs its tree on to the test's own
// -timeout, and past it.
func TestAProgramStartedForATestEndsWithItsTreeAtItsTimeout(t *testing.T) {
	t.Parallel()
	r := Program(installedTree(t)).StartFor(t, Scale(t, 5*time.Second, rerunStretch, 0))
	leader, child := treePids(t, r)
	res := r.Wait()
	if res.Code != -1 || !strings.Contains(res.Stderr, "was killed as its context ended") {
		t.Errorf("the program its timeout ended has %+v, want code -1 and its context's end on Stderr", res)
	}
	if left := survivors(t, leader, child); len(left) > 0 {
		t.Errorf("the program's timeout ended it, and pids %v of its tree, of %d and %d, still ran", left, leader, child)
	}
}

// TestStartForsDeadlineIsItsTimeoutOrTheTestsDeadlineLessTwoGraces: StartFor ends its program at the
// earlier of its timeout and the test's deadline less two graces, a grace the larger of 100 ms and a
// twentieth of the test's time left, and refuses a timeout below zero, and a zero timeout where the
// test has no deadline.
//
// What it costs when this fails: a program runs to go test's -timeout panic, which runs no Cleanup,
// or a test gets a program ended at once; or one is left with no bound at all.
func TestStartForsDeadlineIsItsTimeoutOrTheTestsDeadlineLessTwoGraces(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name    string
		td      time.Duration // from now; 0 is no deadline
		timeout time.Duration
		want    time.Duration // from now
	}{
		{"the timeout alone", 0, time.Minute, time.Minute},
		{"ten minutes left, a grace of 30 s", 10 * time.Minute, 0, 9 * time.Minute},
		{"a second left, a grace of 100 ms", time.Second, 0, 800 * time.Millisecond},
		{"a timeout before the test's end", 10 * time.Minute, time.Minute, time.Minute},
		{"a timeout after the test's end", 10 * time.Minute, time.Hour, 9 * time.Minute},
	} {
		at, err := startDeadline(now, now.Add(c.td), c.td != 0, c.timeout)
		if err != nil || !at.Equal(now.Add(c.want)) {
			t.Errorf("%s: StartFor's end is %v after now (%v), want %v", c.name, at.Sub(now), err, c.want)
		}
	}
	for _, c := range []struct {
		name    string
		td      time.Duration
		timeout time.Duration
	}{
		{"no deadline and no timeout", 0, 0},
		{"a timeout below zero", 10 * time.Minute, -time.Second},
	} {
		if _, err := startDeadline(now, now.Add(c.td), c.td != 0, c.timeout); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: StartFor's end gave %v, want ErrRefused", c.name, err)
		}
	}
}

// TestStartForRefusesAnUnboundedRunAndARefusedProgramFailingTheTest: StartFor fails its test, and
// starts nothing, under a test with no deadline and no timeout, and for a Program refused.
//
// What it costs when this fails: a program starts with nothing but the test's end to stop it, or a
// test goes on with no program.
func TestStartForRefusesAnUnboundedRunAndARefusedProgramFailingTheTest(t *testing.T) {
	t.Parallel()
	path := installedTree(t)
	for _, c := range []struct {
		name    string
		b       *Binary
		timeout time.Duration
		want    string
	}{
		{"no deadline and no timeout", Program(path), 0, "no deadline and the timeout is zero"},
		{"a relative path", Program("tree"), time.Hour, "no absolute path"},
	} {
		ft := &fatalTB{TB: t} // a TB with no Deadline, as a *testing.B is
		var started *Running
		var wg sync.WaitGroup
		wg.Go(func() { started = c.b.StartFor(ft, c.timeout) })
		wg.Wait()
		if started != nil {
			_ = started.Kill()
			started.Wait()
		}
		if started != nil || !strings.Contains(ft.msg, c.want) {
			t.Errorf("%s: StartFor started %v and failed t with %q, want no start and %q", c.name, started != nil, ft.msg, c.want)
		}
	}
}

// TestProgramRunsTheFileAtItsAbsolutePathAndRefusesTheRest: Program's Path is the path it was given,
// and a relative path, a path with a NUL, and an X or a Trimpath of a Program each give a Binary that
// runs nothing: Path is empty, Run has code -1 and the refusal, and Start's error is ErrRefused.
//
// What it costs when this fails: a program is looked up on PATH, or read from a run's folder, in
// place of the file the test named; or a test believes a build flag reached an installed program.
func TestProgramRunsTheFileAtItsAbsolutePathAndRefusesTheRest(t *testing.T) {
	t.Parallel()
	abs := filepath.Join(t.TempDir(), "tool")
	if got := Program(abs).Path(); got != abs {
		t.Errorf("Program(%q).Path() is %q, want the path given", abs, got)
	}
	for _, c := range []struct {
		name string
		b    *Binary
	}{
		{"a relative path", Program("tool")},
		{"a path from the run's folder", Program("." + string(filepath.Separator) + "tool")},
		{"a path with a NUL", Program(abs + "\x00")},
		{"an X of a Program", Program(abs).X("main.version", "1")},
		{"a Trimpath of a Program", Program(abs).Trimpath()},
		{"an Env of a refused Program", Program("tool").Env("A=1")},
	} {
		if got := c.b.Path(); got != "" {
			t.Errorf("%s: Path is %q, want empty", c.name, got)
		}
		if res := c.b.Run(); res.Code != -1 || !strings.Contains(res.Stderr, ErrRefused.Error()) {
			t.Errorf("%s: Run gave %+v, want code -1 and the refusal", c.name, res)
		}
		r, err := c.b.Start(bounded(t))
		if r != nil {
			_ = r.Kill()
			r.Wait()
		}
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%s: Start gave %v, want ErrRefused", c.name, err)
		}
	}
}
