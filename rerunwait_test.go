package testkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// spillBytes is what the helper's "spill" writes at once: well past any system's pipe buffer.
const spillBytes = 2 << 20

// leaveAndExit and leaveAndHang, with a folder after them, make the helper leave a grandchild that
// holds its stdout and stderr, and then exit 0, or hang until its parent ends it.
const leaveAndExit, leaveAndHang = "leave a grandchild and exit", "leave a grandchild and hang"

// holdWord, as the first argument and with two file paths after it, makes this test binary the
// grandchild leaveAGrandchild starts: it holds the stdout and stderr it was started with, writes its
// pid to the first file, waits for the second, or helperLimit, and exits 0, printing nothing.
const holdWord = "testkit-hold"

// holdPipes is that grandchild: 0, or 2 when it could not write its ready file. The pid is written
// whole before the ready file is there, so a reader never finds it empty.
func holdPipes(ready, release string) int {
	if os.WriteFile(ready+".tmp", []byte(strconv.Itoa(os.Getpid())), 0o600) != nil || os.Rename(ready+".tmp", ready) != nil {
		return 2
	}
	limit, stop := context.WithTimeout(context.Background(), helperLimit)
	defer stop()
	awaitFile(limit, release)
	return 0
}

// awaitFile is whether the file at path is there before ctx ends, looked for every 10 ms.
func awaitFile(ctx context.Context, path string) bool {
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// awaitGone is nil once the process whose pid the file at ready holds has ended, or why not before ctx
// ends, by waitGone, as no process of the test is its parent.
func awaitGone(ctx context.Context, ready string) error {
	b, err := os.ReadFile(ready)
	if err != nil {
		return err
	}
	pid, err := strconv.Atoi(string(b))
	if err != nil {
		return err
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil //nolint:nilerr // Windows opens no process that has ended
	}
	defer p.Release()
	if !waitGone(ctx, p) {
		return fmt.Errorf("the grandchild, pid %d, is still running after its release: %w", pid, ctx.Err())
	}
	return nil
}

// writerFunc is a func as an io.Writer.
type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// TestARerunChildsOutputIsAllReadThoughItsCopyRunsSecondsPastItsExit: a child that writes MiBs at once
// and exits 0, read through a copy that stalls 2.5 s once the child has written it all, has code 0, no
// error and every byte it wrote, by the 30 s a Rerun waits with no RerunWaitDelay in force.
//
// What it costs when this fails: a child that passed, on a loaded runner whose copy is slow, is read
// as cut short by exec.ErrWaitDelay, with the end of its output lost (go-testkit#88).
func TestARerunChildsOutputIsAllReadThoughItsCopyRunsSecondsPastItsExit(t *testing.T) {
	t.Parallel()
	read, stalled := 0, false // the copy's alone: Wait returns only after it is done
	slow := func(w io.Writer) io.Writer {
		return writerFunc(func(p []byte) (int, error) {
			if read += len(p); read >= spillBytes && !stalled {
				stalled = true
				<-time.After(2500 * time.Millisecond)
			}
			return w.Write(p)
		})
	}
	code, out, err := rerun(bounded(t), testCap, rerunHow{slowOut: slow}, childGrace, []string{"spill"})
	if code != 0 || err != nil {
		t.Fatalf("the spilling child: code %d, %v; want 0 and no error (%d bytes read)", code, err, len(out))
	}
	for _, w := range []string{strings.Repeat("x", spillBytes) + "\n", "given spill", "--- PASS: TestTheHelperRunsOnlyWhenRerun"} {
		if !strings.Contains(string(out), w) {
			t.Errorf("the spilling child's output lacks %.40q (%d bytes read)", w, len(out))
		}
	}
}

// TestARerunReturnsWithinItsWaitDelayOfAGrandchildHoldingThePipes: under a run given RerunWaitDelay, a
// child that exits 0 and leaves a grandchild holding its pipes has code 0 and exec.ErrWaitDelay, and
// one its ctx ends with such a grandchild has code -1 and ErrEnded; each Rerun returns within the
// delay and a margin of the child's end. The grandchild is let go at the end, or past the bound, and
// the row waits for it to end before its folder is removed: one left running holds the test binary
// open, which Windows then cannot delete.
//
// What it costs when this fails: a helper whose own child outlives it holds the test, and with no
// delay at all holds it for good (go-testkit#88).
func TestARerunReturnsWithinItsWaitDelayOfAGrandchildHoldingThePipes(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, which every test reads; its restore puts it back.
	const delay = 300 * time.Millisecond
	bound := delay + Scale(t, 2*time.Second, rerunStretch, 0)
	for _, mode := range []string{leaveAndExit, leaveAndHang} {
		dir := t.TempDir()
		ready, release := filepath.Join(dir, "ready"), filepath.Join(dir, "release")
		let := func() { _ = os.WriteFile(release, nil, 0o600) }
		freed := false
		free := func() error { // lets the grandchild go and waits for its end; registered after dir, so it runs before dir's removal
			freed = true
			if err := os.WriteFile(release, nil, 0o600); err != nil {
				return err
			}
			if _, err := os.Stat(ready); err != nil {
				return nil //nolint:nilerr // no ready file: no grandchild ran
			}
			limit, stop := context.WithTimeout(context.Background(), bound)
			defer stop()
			return awaitGone(limit, ready)
		}
		t.Cleanup(func() {
			if !freed {
				if err := free(); err != nil {
					t.Errorf("%s: %v", mode, err)
				}
			}
		})
		var code int
		var out []byte
		var err error
		var took time.Duration
		ran, runErr := run(runner(func() int {
			ctx, cancel := context.WithCancel(bounded(t))
			defer cancel()
			var ended time.Time
			done, seen := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(seen)
				if !awaitFile(ctx, ready) {
					return
				}
				if ended = time.Now(); mode == leaveAndHang {
					cancel()
				}
				select { // past the bound the grandchild is let go, so a Rerun that waits for it ends
				case <-time.After(bound + time.Second):
					let()
				case <-done:
				}
			}()
			code, out, err = Rerun(ctx, testCap, mode, dir)
			returned := time.Now()
			close(done)
			cancel()
			<-seen
			took = returned.Sub(ended)
			return 0
		}), os.Environ(), []Option{RerunWaitDelay(delay)})
		if err := free(); err != nil {
			t.Errorf("%s: %v", mode, err)
		}
		if ran != 0 || runErr != nil {
			t.Fatalf("run with RerunWaitDelay: code %d, %v", ran, runErr)
		}
		wantCode, wantErr := 0, exec.ErrWaitDelay
		if mode == leaveAndHang {
			wantCode, wantErr = -1, ErrEnded
		}
		if code != wantCode || !errors.Is(err, wantErr) || took > bound {
			t.Errorf("%s: code %d, %v, returned %s after the child's end; want %d, %v, within %s\n%s", mode, code, err, took, wantCode, wantErr, bound, out)
		}
	}
}

// TestRerunWaitDelayRefusesNoDelayAndIsMainsOrIsolatesAlone: run and Isolate given a RerunWaitDelay
// of 0 or less refuse it, naming it, and no test runs nor is anything isolated; Build and BuildAt
// refuse a RerunWaitDelay, naming it, and Isolate takes one. With none the delay is 30 s, and of two
// the last is in force.
//
// What it costs when this fails: a setting takes the bound away, and a grandchild holds Rerun for
// good; or Build drops the option and says nothing.
func TestRerunWaitDelayRefusesNoDelayAndIsMainsOrIsolatesAlone(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, which every test reads; its restore puts it back.
	before := byName(os.Environ())
	for _, d := range []time.Duration{0, -time.Second} {
		ran := false
		code, err := run(runner(func() int { ran = true; return 0 }), os.Environ(), []Option{RerunWaitDelay(d)})
		if code == 0 || ran || err == nil || !strings.Contains(err.Error(), "RerunWaitDelay was given "+d.String()) {
			t.Errorf("run with RerunWaitDelay(%s): code %d, tests ran %v, %v; want a refusal naming it, and no test run", d, code, ran, err)
		}
		if restore, err := Isolate(RerunWaitDelay(time.Second), RerunWaitDelay(d)); restore != nil || err == nil || !strings.Contains(err.Error(), "RerunWaitDelay") {
			t.Errorf("Isolate with RerunWaitDelay(%s): %v; want a refusal naming it, and no restore", d, err)
		}
		if after := byName(os.Environ()); !maps.Equal(after, before) {
			t.Errorf("after a refused RerunWaitDelay(%s) the environment is\n%v\nwant\n%v", d, after, before)
		}
	}
	if got := Build(".", RerunWaitDelay(time.Second)).Run().Stderr; !strings.Contains(got, "Build was given RerunWaitDelay, an option of Main") {
		t.Errorf("Build given RerunWaitDelay: %q, want its refusal naming it", got)
	}
	if r := record(t, func(tb testing.TB) {
		tb.Helper()
		BuildAt(tb, "v0.0.0-planted", "./planted", RerunWaitDelay(time.Second))
	}); !strings.Contains(r.failed, "BuildAt was given RerunWaitDelay, an option of Main") {
		t.Errorf("BuildAt given RerunWaitDelay: %q, want its refusal naming it", r.failed)
	}
	if err := mainOnly("Isolate", []Option{RerunWaitDelay(time.Second)}); err != nil {
		t.Errorf("Isolate refused RerunWaitDelay: %v", err)
	}
	if d, ok := confOf(nil).waitDelay(); d != 30*time.Second || !ok {
		t.Errorf("with no RerunWaitDelay the delay is %s (%v), want 30s", d, ok)
	}
	if d, ok := confOf([]Option{RerunWaitDelay(time.Second), RerunWaitDelay(time.Minute)}).waitDelay(); d != time.Minute || !ok {
		t.Errorf("of RerunWaitDelay 1s and 1m the delay is %s (%v), want the last, 1m", d, ok)
	}
}
