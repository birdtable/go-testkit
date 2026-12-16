package testkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec" //nolint:depguard // testkit imports none of birdtable's libraries, so not the proc runner: a built program is started here, with its own deadline
	"sync"
	"testing"
	"time"
)

// StartFor is Start bounded by the test t: the program and its tree end with t. It starts under
// t.Context(), with a deadline at the earliest of timeout, when it is above zero, and t's deadline
// less two graces, a grace being the larger of 100 ms and a twentieth of the time t has left, as Go's
// own internal/testenv bounds a command; so the tree is ended, and the test can say so, before go
// test's -timeout panics. When t has no deadline (a *testing.B, or -timeout 0) and timeout is zero,
// StartFor refuses, as Start refuses a context with no deadline, and so it refuses a timeout below
// zero: each fails t, starting nothing. Each end is Start's, of the whole tree: the context's,
// at the deadline or as t ends, the program's own exit, and the death of the test process. t's
// Cleanup sends the tree its kill and waits for the program, so by t's end each process of the tree
// is sent its kill, whether the program was still running then or had ended by itself and left a
// child; the system ends each soon after, within 2 s in testkit's own tests, so one may still be
// ending, holding a file open, as Cleanup returns. A process that left the tree, by setsid or
// setpgid, is not in it. A tree that could not be ended fails t, with the reason. A program still
// running at t's end has code -1 from Wait, as a program its context ended. A start that fails fails t.
func (b *Binary) StartFor(t testing.TB, timeout time.Duration, args ...string) *Running {
	t.Helper()
	td, ok := testDeadline(t)
	at, err := startDeadline(time.Now(), td, ok, timeout)
	if err != nil {
		t.Fatalf("testkit: StartFor of %s: %v", b.key.pkg, err)
	}
	ctx, cancel := context.WithDeadline(t.Context(), at)
	r, err := b.Start(ctx, args...)
	if err != nil {
		cancel()
		t.Fatalf("%v", err)
	}
	t.Cleanup(func() {
		defer cancel()
		if err := r.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			// On Windows a Kill that meets a program just ending by itself fails: Wait still returns.
			t.Logf("testkit: StartFor of %s: its kill at the test's end: %v", b.key.pkg, err)
		}
		r.Wait()
		if err := r.treeErr; err != nil {
			t.Errorf("testkit: StartFor of %s: its tree was not ended: %v", b.key.pkg, err)
		}
	})
	return r
}

// testDeadline is t's deadline, which a *testing.T has from -timeout and a *testing.B and a
// *testing.F do not.
func testDeadline(t testing.TB) (time.Time, bool) {
	t.Helper()
	if d, ok := t.(interface{ Deadline() (time.Time, bool) }); ok {
		return d.Deadline()
	}
	return time.Time{}, false
}

// startDeadline is when a StartFor's program is ended, from now, the test's deadline td where it has
// one, and timeout, or why there is no such time.
func startDeadline(now, td time.Time, hasTD bool, timeout time.Duration) (time.Time, error) {
	const minGrace = 100 * time.Millisecond
	if timeout < 0 {
		return time.Time{}, fmt.Errorf("%w: the timeout %v is below zero", ErrRefused, timeout)
	}
	var at time.Time
	if timeout > 0 {
		at = now.Add(timeout)
	}
	if hasTD {
		grace := max(minGrace, td.Sub(now)/20)
		if end := td.Add(-2 * grace); at.IsZero() || end.Before(at) {
			at = end
		}
	}
	if at.IsZero() {
		return time.Time{}, fmt.Errorf("%w: the test has no deadline and the timeout is zero, and a program is never left to run unbounded", ErrRefused)
	}
	return at, nil
}

// Running is a program a Binary started and has not yet been waited for to its end.
// Its methods may be called from any goroutine, and Wait, Stdout and Stderr more than once.
type Running struct {
	pkg       string
	cmd       *exec.Cmd
	t         *tree           // the program's group or Job, and what ends it
	ctx       context.Context //nolint:containedctx // the Start's own, read once its program ended, to say whether it ended the program
	out, errb *stream
	done      chan struct{}

	mu      sync.Mutex
	h       held
	ended   bool
	killed  bool
	res     Result
	treeErr error // why the tree was not ended, set with res
}

// Start starts the binary with args, in the folder and the environment Run gives it, and gives a
// handle on the running program, for a test that interrupts or kills it. ctx must have a deadline,
// so no program is left to run unbounded: a ctx without one is refused with ErrRefused, and nothing
// is started. When ctx ends first the program is killed, and its Wait has code -1 with the reason
// last on Stderr. A build that failed, or Build's, Program's, X's or Env's refusal, is Start's error, as is a
// start that failed.
//
// The program is the leader of a tree of its own: a process group on Linux and macOS, and a Job Object
// on Windows. Each end it is given ends the tree, what it started with it: its context's end, Kill,
// and the death of the test process, by SIGKILL or a -timeout panic, which runs no deferred code. On
// Linux and macOS a reaper, /bin/sh in a group of its own, kills the group when the test process dies,
// and on Linux the program has Pdeathsig too; on Windows the Job ends when its last handle, the test
// process's, closes. On macOS a test process that dies in the microseconds between the program's start
// and the reaper's reading of its group leaves the group running; on Linux Pdeathsig ends the program
// then. A process that leaves the group, by setsid or setpgid, is not in it. A program
// that ends by itself ends its tree too, before its Wait, and keeps its own code, so a process it left
// holding its streams holds no Wait: on Linux and macOS its group is killed as it exits, before it is
// reaped, so its id is still the group's; on Windows its Job is ended as it exits, while the test
// still holds a handle on it. On
// every other system the program alone is killed. The program runs in a process group of its own on
// Windows too, so Interrupt reaches it and its group alone. Its stdin is empty.
func (b *Binary) Start(ctx context.Context, args ...string) (*Running, error) {
	if _, ok := ctx.Deadline(); !ok {
		return nil, fmt.Errorf("%w: Start of %s: its context has no deadline, and a program is never left to run unbounded", ErrRefused, b.key.pkg)
	}
	path, err := b.runnable()
	if err != nil {
		return nil, fmt.Errorf("testkit: Start of %s: %w", b.key.pkg, err)
	}
	r := &Running{pkg: b.key.pkg, ctx: ctx, out: newStream(), errb: newStream(), done: make(chan struct{})}
	r.cmd = exec.CommandContext(ctx, path, args...) //nolint:gosec // the binary this Binary built
	b.place(r.cmd)
	r.cmd.Stdout, r.cmd.Stderr = r.out, r.errb
	r.cmd.WaitDelay = time.Second
	ownGroup(r.cmd)
	started := make(chan error, 1)
	go r.run(started)
	if err := <-started; err != nil {
		return nil, fmt.Errorf("testkit: Start of %s: %w", b.key.pkg, err)
	}
	return r, nil
}

// run starts the program in its tree and says on started whether it did, then waits for it, on one
// thread throughout: on Linux the program's Pdeathsig follows the thread that started it.
func (r *Running) run(started chan<- error) {
	defer lockThread()()
	t, err := newTree(r.cmd)
	if err != nil {
		started <- fmt.Errorf("its tree: %w", err)
		return
	}
	if err := r.cmd.Start(); err != nil {
		started <- errors.Join(err, t.close())
		return
	}
	err = t.started(r.cmd.Process)
	if err == nil {
		// Held here, before Wait can reap the program and drop os.Process's own hold on its id, so an
		// interrupt reaches this program and never a later process that took its id.
		if r.h, err = hold(r.cmd.Process); err != nil {
			err = fmt.Errorf("holding it for its interrupt: %w", err)
		}
	}
	if err != nil {
		started <- errors.Join(err, t.kill(r.cmd.Process), t.exited(true), ignoreExit(r.cmd.Wait()), t.close())
		return
	}
	r.t = t
	started <- nil
	r.wait()
}

// ignoreExit is the error of a Wait that is not the program's own exit, which a Start that failed
// after its program started has asked for by killing it.
func ignoreExit(err error) error {
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil
	}
	return err
}

// wait waits for the program, which copies all of its streams in, and ends them, so their readers
// reach io.EOF; then, under mu, it marks the program ended, so no signal is sent after, lets its hold
// go and writes its Result.
func (r *Running) wait() {
	exitErr := r.t.exited(true)
	err := r.cmd.Wait()
	closeErr := r.t.close()
	r.out.close()
	r.errb.close()
	r.mu.Lock()
	defer r.mu.Unlock()
	defer close(r.done)
	r.ended = true
	res := Result{Code: r.cmd.ProcessState.ExitCode(), Stdout: r.out.String(), Stderr: r.errb.String()}
	_, exit := errors.AsType[*exec.ExitError](err)
	switch {
	case err != nil && r.ctx.Err() != nil:
		res.Code = -1
		res.Stderr += fmt.Sprintf("\ntestkit: %s was killed as its context ended: %v", r.pkg, context.Cause(r.ctx))
	case r.killed && killLeavesACode:
		res.Code = -1
	case err != nil && !exit:
		res.Code = -1
		res.Stderr += fmt.Sprintf("\ntestkit: waiting for %s: %v", r.pkg, err)
	}
	if err := r.h.release(); err != nil {
		res.Stderr += fmt.Sprintf("\ntestkit: letting go of %s's hold: %v", r.pkg, err)
	}
	if err := errors.Join(exitErr, closeErr); err != nil {
		r.treeErr = err
		res.Stderr += fmt.Sprintf("\ntestkit: ending %s's tree: %v", r.pkg, err)
	}
	r.res = res
}

// Interrupt sends the program the system's interrupt: SIGINT on Unix, and CTRL_BREAK_EVENT to its
// own process group on Windows, which Go's os/signal hands a Go program as os.Interrupt. The program
// ends as it handles it: a Go program that does not ends with code -1 on Unix, a death by signal,
// and 0xC000013A on Windows. Once the program ended, Interrupt sends nothing and is
// os.ErrProcessDone.
func (r *Running) Interrupt() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended {
		return os.ErrProcessDone
	}
	return r.h.interrupt()
}

// Kill ends the program at once, and its Wait then has code -1 on every system: on Unix as a death by
// signal, and on Windows, where a killed program's code is 1, as Kill says it ended it. It kills the
// program's tree, what it started with it: its process group on Linux and macOS, by SIGKILL, and its
// Job Object on Windows; on every other system the program alone. Once the program ended, Kill does
// nothing and is os.ErrProcessDone; on Windows a Kill that meets a program just ending by itself
// fails, and the program keeps its own code.
func (r *Running) Kill() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended {
		return os.ErrProcessDone
	}
	err := r.t.kill(r.cmd.Process)
	r.killed = err == nil
	return err
}

// Terminate sends the program SIGTERM on Unix, which a Go program's os/signal hands it as
// syscall.SIGTERM; a program that does not handle it ends with code -1, a death by signal. Windows
// has no SIGTERM: there Terminate sends nothing, and its error wraps errors.ErrUnsupported, while
// Interrupt and Kill reach the program on every system. Once the program ended, Terminate sends
// nothing and is os.ErrProcessDone.
func (r *Running) Terminate() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended {
		return os.ErrProcessDone
	}
	return r.h.terminate()
}

// Stdout gives the program's standard output as it comes, from its start, and may be read while the
// program runs: a Read that has read all there is waits for more, or for the program's end, after
// which it is io.EOF. The output is kept, not piped through the test, so the program never waits on
// a test that does not read, and Wait's Result has all of it. Each call gives a new reader, from the
// start.
func (r *Running) Stdout() io.Reader { return r.out.reader() }

// Stderr is Stdout for the program's standard error. It gives the program's own stream: what Wait
// adds to its Result's Stderr about the end is not in it.
func (r *Running) Stderr() io.Reader { return r.errb.reader() }

// Wait waits for the program to end and gives its code and what it wrote, the same Result each call.
func (r *Running) Wait() Result {
	<-r.done
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.res
}
