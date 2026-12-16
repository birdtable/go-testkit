package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec" //nolint:depguard // testkit imports none of birdtable's libraries, so not the proc runner, and Rerun gives its child a deadline and an output cap itself
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// HelperTest is the test Rerun runs in the child. A package that reruns its own test binary has one test
// of this name: when Helper says this process is a child, it does what it was given; in a run that go
// test started, it checks it was given nothing.
const HelperTest = "TestTheHelperRunsOnlyWhenRerun"

// helperVar carries what Rerun gives the child. It is on the kept list, so the child's Main keeps it
// by name; Helper reads it only in a run of HelperTest alone.
const helperVar = "TESTKIT_HELPER"

// helperRun is the -test.run of a child of Rerun: Helper answers true only under it.
const helperRun = "^" + HelperTest + "$"

// ErrEnded is the error of a Rerun whose child was ended by its deadline or its context.
var ErrEnded = errors.New("the rerun child was ended by its deadline or its context")

// ErrRefused is the error of a Rerun that started no child because its bounds were not the caller's
// to leave out: a ctx with no deadline, or an output cap below one byte.
var ErrRefused = errors.New("the rerun child was not started")

// ErrOutputCap is the error of a Rerun whose child wrote more than the caller's output cap to one of its
// streams, and was ended for it.
var ErrOutputCap = errors.New("the rerun child was ended for writing past its output cap")

// ErrNotInterrupted is the error of a RerunInterrupted whose child was not interrupted: it ended before it
// said it was ready, or the interrupt could not be sent, and then it was ended.
var ErrNotInterrupted = errors.New("the rerun child was not interrupted")

// childGrace is how long past its caller's deadline a child of Rerun runs by its own clock: the child is
// started with a -test.timeout of what is left of the deadline and childGrace, so a parent that runs ends
// its child first, at the deadline, and a child whose parent is gone before it could end it, killed by a
// timeout or a cancelled push, ends by itself, by go test's own timeout.
const childGrace = 10 * time.Second

// readyLine is the line a child of RerunInterrupted writes, by Ready, when it can take its interrupt.
const readyLine = "testkit: the rerun child is ready for its interrupt"

// Rerun runs this test binary again, as a child that runs only HelperTest, in the environment Clean
// gives, with args for it to read with Helper, and waits for it, at most until ctx ends. Both bounds are
// the caller's: ctx must have a deadline, and outputCap, the bytes kept of each of the child's stdout and
// stderr, must be 1 or more; otherwise Rerun starts nothing and its error is ErrRefused. It returns the
// child's exit code and what it printed, stdout then stderr, at most outputCap bytes of each. A child
// that failed is no error here. A child that a signal killed has code -1 and, as its err, its own
// *exec.ExitError, from which Signal reads the signal. A child ended by its deadline or ctx has code -1
// and an error that is ErrEnded; one that wrote past outputCap is ended, with code -1, what it wrote up
// to the cap, and an error that is ErrOutputCap. Once the child ends Rerun reads what is left of its
// output for at most RerunWaitDelay's delay, 30 s by default, then closes the pipes: a child that exited
// 0 with a grandchild still holding them has code 0 and an error that is exec.ErrWaitDelay. Any other
// error is a child that could not be started.
//
// The child is the leader of a tree of its own, as a program Start starts is: its deadline, its ctx,
// its cap and the death of the test process end what it started with it, on Linux, macOS and Windows.
// Start says how. Every Rerun variant does the same.
//
// The child is this binary, as the system names it to os.Executable, and runs one test of it, never
// what a caller names: every other argument is a literal, and args go by the environment. Its
// -test.timeout is what is left of ctx's deadline and 10 s more, so a child whose parent is gone before it
// could end it ends by itself, by go test's timeout, with code 2 and a goroutine dump.
func Rerun(ctx context.Context, outputCap int, args ...string) (code int, out []byte, err error) {
	return rerun(ctx, outputCap, rerunHow{}, childGrace, args)
}

// RerunPeak runs the child as Rerun does, under the same caller-given deadline and output cap, with the
// same results, and also returns the child's peak resident set size in bytes: the most of its memory the
// system held in RAM at once, in the same unit on every system, read when the child ends. It is the
// kernel's figure, with no wrapper program; its resolution is the kernel's, pages. On Linux, macOS and
// the BSDs it is the largest of the child and the descendants the child waited for: a grandchild the
// child leaves unwaited is not counted. On macOS and the BSDs it is the rusage of the child's own wait. On Linux it
// is the child's own report, which its Main writes once its tests have run: the larger of its VmHWM
// and the rusage of the children it waited for. The wait's rusage is not the child's own there, as the
// kernel carries the peak of the memory a program is started from into the new program's figure, and
// the child is started from memory it shares with its parent. So on Linux a child that gives no report,
// one ended by its deadline, its cap or a kill before its Main returned, or one whose TestMain does not
// call Main, has no figure. On Windows it is the child's peak working set (PeakWorkingSetSize), read
// before the handle go-testkit holds on it closes, and the child's alone. peakRSS is -1 where it was
// not read: a child that was not started, a child on Linux that gave no report, or a system that gives
// no figure for it, whose error, when the run's is none, is errors.ErrUnsupported, with the reason.
func RerunPeak(ctx context.Context, outputCap int, args ...string) (code int, out []byte, peakRSS int64, err error) {
	code, out, peaks, err := RerunPeaks(ctx, outputCap, args...)
	return code, out, peaks.RSS, err
}

// Peaks are a child's peak memory figures, in bytes on every system, each read once the child has
// ended. A figure that was not read is -1, never 0. RSS is its peak resident set size, as RerunPeak
// reads it, with RerunPeak's error where it was not read. Footprint is its peak physical footprint,
// macOS's ri_lifetime_max_phys_footprint: the most memory the system charged to the process at once,
// its compressed pages included, which a resident set size leaves out. It is the started process's
// alone, never a descendant's. It is read by proc_pid_rusage once the process has exited and before
// it is reaped, as macOS keeps a process's figures until its reap. Linux and Windows give no such
// figure, so there Footprint is -1 with no error; on macOS it is -1 where it could not be read.
type Peaks struct {
	RSS       int64
	Footprint int64
}

// RerunPeaks runs the child as Rerun does, under the same caller-given deadline and output cap, with the
// same results, and also returns its Peaks: its peak resident set size, as RerunPeak reads it, and on
// macOS its peak physical footprint. A process the child does not wait for is counted in neither: the
// resident set size on Linux and macOS counts the descendants the child waited for, and the footprint
// is the child's alone. A child ended by its deadline or cap is read too, except its resident set
// size on Linux, which is the child's own report (RerunPeak says why). Both figures are -1 for a
// child that was not started.
func RerunPeaks(ctx context.Context, outputCap int, args ...string) (code int, out []byte, peaks Peaks, err error) {
	peaks = Peaks{RSS: -1, Footprint: -1}
	code, out, err = rerun(ctx, outputCap, rerunHow{peak: &peaks}, childGrace, args)
	return code, out, peaks, err
}

// RerunViaPeaks runs the child as RerunVia does, behind wrapper, with the same results and refusals,
// and also returns the Peaks of the process it starts, the wrapper. On macOS the resident set size
// counts the descendants the wrapper waited for, so a wrapper that waits for the child counts it; on
// Windows it is the wrapper's alone. On Linux it is the child's own report, as RerunPeak reads it,
// never the wrapper's memory or its other children, nor its wait's rusage, which the kernel floors at
// this process's peak at its start. So on Linux no report is no figure: besides RerunPeak's cases, a
// child the wrapper does not hand the environment, or does not wait for, or that cannot open the
// report's file in the temporary folder, as in a sandbox that hides it. The footprint is the wrapper's
// alone, so it is the child's where the wrapper becomes the child by exec, as env and sandbox-exec do,
// and the wrapper's own where it starts the child as a process of its own.
func RerunViaPeaks(ctx context.Context, outputCap int, wrapper []string, args ...string) (code int, out []byte, peaks Peaks, err error) {
	peaks = Peaks{RSS: -1, Footprint: -1}
	if err := refusedWrapper(wrapper); err != nil {
		return -1, nil, peaks, err
	}
	code, out, err = rerun(ctx, outputCap, rerunHow{via: wrapper, peak: &peaks}, childGrace, args)
	return code, out, peaks, err
}

// RerunVia runs the child as Rerun does, under the same caller-given deadline and output cap, behind
// wrapper: wrapper[0] is started with wrapper[1:] and then the child's own command line, this binary
// and its literal arguments, so a wrapper that confines a program, a sandbox say, runs the child
// inside it. wrapper[0] is a path, never looked up: an empty wrapper, or one whose program is no
// absolute path, starts nothing, and its error is ErrRefused. The wrapper is handed the environment
// Rerun gives the child, runs the command line it is given and passes its exit on; what it does
// besides is its own. Its results are Rerun's, read from the wrapper: its code, what it and the child
// printed, and a deadline or cap that ends the wrapper. The deadline ends the wrapper alone: one that
// does not pass the kill on leaves the child running past it, until the child's own timeout ends it 10 s
// later, and RerunVia still returns RerunWaitDelay's delay after the deadline, when the pipes are
// closed. The wrapper owns its child's end.
func RerunVia(ctx context.Context, outputCap int, wrapper []string, args ...string) (code int, out []byte, err error) {
	if err := refusedWrapper(wrapper); err != nil {
		return -1, nil, err
	}
	return rerun(ctx, outputCap, rerunHow{via: wrapper}, childGrace, args)
}

// refusedWrapper is ErrRefused for a wrapper that names no program by an absolute path, and nil else.
func refusedWrapper(wrapper []string) error {
	if len(wrapper) == 0 || !filepath.IsAbs(wrapper[0]) {
		return fmt.Errorf("%w: the wrapper %q names no program by an absolute path, and a wrapper is never looked up", ErrRefused, wrapper)
	}
	return nil
}

// RerunInterrupted runs the child as Rerun does, under the same caller-given deadline and output cap, and
// sends it the system's interrupt once it says it is ready, by a line Ready writes. On Unix the interrupt is
// SIGINT; on Windows the child is started in a process group of its own and sent CTRL_BREAK_EVENT. Go's
// os/signal hands either to the child as os.Interrupt, so a child that waits on
// signal.NotifyContext(ctx, os.Interrupt) and calls Ready after it ends by the interrupt, its own way.
// Interrupted does both, in that order, and is the usual way.
//
// Its results are Rerun's. One more error is possible: a child that ended before it said it was ready, or
// that could not be sent its interrupt, has an error that is ErrNotInterrupted, with its code and what it
// printed; one the interrupt could not reach is ended first, with code -1. A child that does not catch the
// interrupt is ended by it, as the system ends a program for one: on Unix it is a signal death, which
// Signal reads; on Windows a code of the system's own.
func RerunInterrupted(ctx context.Context, outputCap int, args ...string) (code int, out []byte, err error) {
	return rerun(ctx, outputCap, rerunHow{holdBy: func(p *os.Process) (holder, error) { return hold(p) }}, childGrace, args)
}

// Ready writes the line by which a child of RerunInterrupted says it can take its interrupt, so it is
// called once the child catches os.Interrupt; Interrupted calls it for a child that catches the interrupt
// alone. In a process that is no child of Rerun it writes nothing. Its
// error is the write's: a child whose line was not written is never interrupted.
func Ready() error {
	return readyTo(os.Stdout) //nolint:forbidigo // the ready line is the child's word to its parent, on the stream the parent reads
}

// Interrupted is the usual way a child of RerunInterrupted takes its interrupt: it returns a context
// that ends with ctx or at os.Interrupt, and its stop, and says the child is ready. It installs the
// handler, as signal.NotifyContext(ctx, os.Interrupt) does, and only then writes Ready's line. That order
// is its promise: the parent interrupts the child as soon as it reads the line, and an interrupt that
// came before the handler would end the child by the system's default action, never by its context.
// The caller defers stop, which releases the handler, so an interrupt after it ends the process the
// system's way.
//
// In a process that is no child of Rerun it returns ctx and a stop that does nothing, installs no
// handler and writes nothing, so a test that calls it in a run go test started keeps the default
// interrupt. Its error is Ready's, the write's: then it has released the handler itself and returns ctx
// and a stop that does nothing, which the caller may still defer. A child that catches more than the
// interrupt installs its own handler and calls Ready after it.
func Interrupted(ctx context.Context) (context.Context, func(), error) {
	return interruptedTo(ctx, os.Stdout) //nolint:forbidigo // the ready line is the child's word to its parent, on the stream the parent reads
}

// interruptedTo is Interrupted, writing the ready line to w.
func interruptedTo(ctx context.Context, w io.Writer) (context.Context, func(), error) {
	if _, ok := Helper(); !ok {
		return ctx, func() {}, nil
	}
	caught, stop := signal.NotifyContext(ctx, os.Interrupt)
	if err := readyTo(w); err != nil {
		stop()
		return ctx, func() {}, err
	}
	return caught, stop, nil
}

// readyTo writes the ready line to w, in a child of Rerun alone.
func readyTo(w io.Writer) error {
	if _, ok := Helper(); !ok {
		return nil
	}
	_, err := fmt.Fprintf(w, "\n%s\n", readyLine)
	return err
}

// rerunHow is what makes a rerun more than Rerun's, each when set: via, the wrapper's command line,
// which the child's follows (RerunVia); holdBy, which holds the child for its interrupt
// (RerunInterrupted); peak, where the child's Peaks go (RerunPeaks and RerunViaPeaks); and slowOut,
// set by this package's tests alone, which wraps the writer the child's stdout is copied to.
type rerunHow struct {
	via     []string
	holdBy  func(*os.Process) (holder, error)
	peak    *Peaks
	slowOut func(io.Writer) io.Writer
	kill    *killAt
}

// RerunWaitDelay sets how long every Rerun variant reads what is left of a child's output once the child
// has ended, or its deadline or ctx has ended it, before it closes the pipes: so a grandchild the child
// left holding them holds the Rerun at most d. It holds while the isolation of the Main or Isolate
// given it is in force, as RerunEnv does; with none, the delay is 30 s, and of two the last wins. A d of
// 0 or less is refused by Main and Isolate, naming it, as no setting takes the bound away; Build and
// BuildAt refuse it, as a run of the binary is no Rerun.
func RerunWaitDelay(d time.Duration) Option {
	return func(c *conf) { c.waitDelays = append(c.waitDelays, d) }
}

// waitDelay is the delay of c's last RerunWaitDelay, 30 s where it has none; or, with ok false, the
// first that is 0 or less, which isolate refuses.
func (c conf) waitDelay() (d time.Duration, ok bool) {
	d = 30 * time.Second
	for _, d = range c.waitDelays {
		if d <= 0 {
			return d, false
		}
	}
	return d, true
}

// rerun is Rerun, and RerunVia, RerunInterrupted or RerunPeaks as how says. The child's -test.timeout
// is what is left of ctx's deadline and grace, childGrace but in this package's own row of it.
func rerun(ctx context.Context, outputCap int, how rerunHow, grace time.Duration, args []string) (code int, out []byte, err error) {
	via, holdBy, peak := how.via, how.holdBy, how.peak
	deadline, ok := ctx.Deadline()
	if !ok {
		return -1, nil, fmt.Errorf("%w: its context has no deadline, and a child is never left to run unbounded", ErrRefused)
	}
	if outputCap < 1 {
		return -1, nil, fmt.Errorf("%w: an output cap of %d bytes, and a cap is 1 or more", ErrRefused, outputCap)
	}
	self, err := os.Executable()
	if err != nil {
		return -1, nil, fmt.Errorf("this system names no running test binary, so it cannot be rerun: %w", err)
	}
	given, err := json.Marshal(args)
	if err != nil {
		return -1, nil, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// A -test.timeout of 0 or less is none, so the child's is grace at the least: a deadline already
	// past ends the child before it starts, through ctx.
	timeout := max(time.Until(deadline), 0) + grace
	argv := append(slices.Clone(via), self, "-test.run="+helperRun, "-test.count=1", "-test.v", "-test.timeout="+timeout.String())
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // this test binary itself, with literal arguments, or behind the caller's wrapper named by an absolute path
	in := inForce()
	cmd.Env, err = childEnv(in, os.Environ(), string(given))
	if err != nil {
		return -1, nil, err
	}
	var report func() (int64, error)
	var askErr error
	if peak != nil {
		// On Linux the child reports its own peak (peak_linux.go says why), into a file named last in
		// its environment, so no entry before it replaces it.
		var entry string
		var done func()
		entry, report, done, askErr = askPeak()
		defer done()
		if entry != "" {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	// Kept on every path, a clean exit's too: os/exec starts the timer when the child exits, and with
	// none a grandchild holding the pipe would hold Wait for good.
	cmd.WaitDelay, _ = in.conf.waitDelay() // a refused delay never reaches active: isolate refused it
	stdout, stderr := &capped{limit: outputCap, end: cancel}, &capped{limit: outputCap, end: cancel}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	said := &ready{seen: make(chan struct{})}
	if holdBy != nil {
		cmd.Stdout = io.MultiWriter(stdout, said)
		ownGroup(cmd)
	}
	how.kill.tree(cmd, stdout)
	if how.slowOut != nil {
		cmd.Stdout = how.slowOut(cmd.Stdout)
	}
	// On one thread from the start to the wait: on Linux the child's Pdeathsig follows the thread that
	// started it.
	defer lockThread()()
	t, err := newTree(cmd)
	if err != nil {
		return -1, nil, fmt.Errorf("the rerun child's tree: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return -1, nil, errors.Join(err, t.close())
	}
	if err := t.started(cmd.Process); err != nil {
		return -1, nil, errors.Join(fmt.Errorf("the rerun child's tree: %w", err), t.kill(cmd.Process), t.exited(false), ignoreExit(cmd.Wait()), t.close())
	}
	var readPeak func(*os.ProcessState) (int64, error)
	var peakErr error
	if peak != nil {
		// Held here, before Wait, so the child's figure can still be read once it has ended.
		readPeak, peakErr = holdPeak(cmd.Process)
	}
	waited := make(chan struct{})
	var sent bool
	var wg sync.WaitGroup
	if holdBy != nil {
		// Held here, before Wait can reap the child and drop os.Process's own hold on its id, so the hold
		// is of this child and of no later process that took its id.
		h, herr := holdBy(cmd.Process)
		if herr != nil {
			cancel(fmt.Errorf("%w: it could not be held for its interrupt: %w", ErrNotInterrupted, herr))
		} else {
			defer func() { err = errors.Join(err, h.release()) }()
			wg.Go(func() { sent = interruptWhenReady(ctx, cancel, h, said.seen, waited) })
		}
	}
	if peak != nil {
		// Read before Wait, which reaps the child: macOS drops its figures at the reap.
		peak.Footprint = footprintBeforeReap(cmd.Process)
	}
	// Before Wait, which reaps the child: the kill is sent while its group's id is still its own.
	how.kill.untilExit(&wg, cmd.Process.Pid)
	// Before Wait too: the reaper is let go while the group's id is still the child's.
	treeErr := t.exited(false) // what a child left runs on: a grandchild holding its streams is RerunWaitDelay's
	err = cmd.Wait()
	treeErr = errors.Join(treeErr, t.close())
	if treeErr != nil {
		defer func() { err = errors.Join(err, fmt.Errorf("the rerun child's tree: %w", treeErr)) }()
	}
	close(waited)
	wg.Wait()
	how.kill.reaped(cmd.ProcessState)
	switch {
	case askErr != nil:
		peakErr = askErr
	case report != nil:
		peak.RSS, peakErr = report()
	case readPeak != nil:
		peak.RSS, peakErr = readPeak(cmd.ProcessState)
	}
	out = append(stdout.b, stderr.b...)
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, ErrOutputCap):
		return -1, out, fmt.Errorf("%w of %d bytes", ErrOutputCap, outputCap)
	case errors.Is(cause, ErrNotInterrupted):
		return -1, out, cause
	case ctx.Err() != nil:
		return -1, out, fmt.Errorf("%w: %w", ErrEnded, cause)
	}
	code, err = exited(cmd, err)
	if holdBy != nil && !sent && err == nil {
		return code, out, fmt.Errorf("%w: it ended before it said it was ready", ErrNotInterrupted)
	}
	if err == nil && peakErr != nil {
		return code, out, peakErr
	}
	return code, out, err
}

// childEnv is the environment of a child of Rerun under the isolation in, from environ, the test
// process's own: Clean's entries, then each NAME=value of each RerunEnv of in, called now, less an
// entry with no name before an =, then helperVar with given, last. os/exec keeps the last of two
// entries of one name, so no entry of a RerunEnv's replaces what Helper reads. An entry naming what
// the isolation set (a home, git's global configuration, a pinned setting, a go folder, or GoOffline's
// four), in any case, as Windows reads names, is refused with ErrRefused, since it would come after
// Clean's value and win.
func childEnv(in isolated, environ []string, given string) ([]string, error) {
	env := in.clean(environ)
	for _, f := range in.conf.rerunEnv {
		for _, kv := range f() {
			k, _, ok := strings.Cut(kv, "=")
			if !ok || k == "" {
				continue
			}
			if _, pinned := in.set[strings.ToUpper(k)]; pinned {
				return nil, fmt.Errorf("%w: a RerunEnv gives %s, which the isolation sets, and a child keeps the isolation's value", ErrRefused, k)
			}
			env = append(env, kv)
		}
	}
	return append(env, helperVar+"="+given), nil
}

// exited is the code and error of a child that ended by itself: a failure is no error, and a signal
// death is code -1 and its own *exec.ExitError.
func exited(cmd *exec.Cmd, err error) (int, error) {
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	return cmd.ProcessState.ExitCode(), err
}

// interruptWhenReady sends the child h holds the system's interrupt once seen closes, and reports whether
// it sent it. It sends nothing once the child was waited for, or ctx ended. When the send fails, it ends
// the child with ErrNotInterrupted.
func interruptWhenReady(ctx context.Context, end context.CancelCauseFunc, h holder, seen, waited <-chan struct{}) bool {
	select {
	case <-seen:
	case <-waited:
		return false
	case <-ctx.Done():
		return false
	}
	select {
	case <-waited:
		return false
	default:
	}
	if err := h.interrupt(); err != nil {
		end(fmt.Errorf("%w: its interrupt could not be sent: %w", ErrNotInterrupted, err))
		return false
	}
	return true
}

// holder holds a child of RerunInterrupted from its start until its interrupt is sent, so the interrupt
// reaches that child and never a later process that took its id; hold gives the system's.
type holder interface {
	interrupt() error
	release() error
}

// ready watches a child's stdout for the line Ready writes, and closes seen at the first one: a line
// that is readyLine alone, with or without a carriage return before its newline. It keeps no more of a
// line than readyLine and that return.
type ready struct {
	seen chan struct{}
	line []byte
	long bool
	once sync.Once
}

func (r *ready) Write(p []byte) (int, error) {
	for _, b := range p {
		if b != '\n' {
			if len(r.line) > len(readyLine) {
				r.long = true
				continue
			}
			r.line = append(r.line, b)
			continue
		}
		if !r.long && string(bytes.TrimSuffix(r.line, []byte("\r"))) == readyLine {
			r.once.Do(func() { close(r.seen) })
		}
		r.line, r.long = r.line[:0], false
	}
	return len(p), nil
}

// capped keeps the first limit bytes written to it. A write that would take it past limit is kept up to
// limit, and ends the child with ErrOutputCap as the cause; it and every write after are taken without
// error, so the copy to it does not stall while the child is ended.
type capped struct {
	b     []byte
	limit int
	end   context.CancelCauseFunc
}

func (c *capped) Write(p []byte) (int, error) {
	room := max(0, c.limit-len(c.b))
	if len(p) > room {
		c.end(ErrOutputCap)
	}
	c.b = append(c.b, p[:min(len(p), room)]...)
	return len(p), nil
}

// Signal is the signal that killed the child of a Rerun whose err is err, as an os.Signal, so a caller
// compares it with os.Kill or os.Interrupt and imports no syscall. It is nil and false
// when err is no such death, as on Windows, where a kill is no signal.
func Signal(err error) (os.Signal, bool) {
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return nil, false
	}
	ws, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() {
		return nil, false
	}
	return ws.Signal(), true
}

// Helper is what Rerun gave this process, and whether this process is a child of Rerun at all: false
// in a run that go test or a person started. A child has the variable set and was asked to run
// HelperTest and nothing else (its last -test.run is the one Rerun passes), so a variable exported
// before go test, which Main keeps by name, makes no run a child unless that run asks for HelperTest
// alone, by Rerun's exact pattern.
func Helper() ([]string, bool) {
	given, ok := os.LookupEnv(helperVar)
	if !ok {
		return nil, false
	}
	if run, ok := testRun(os.Args[1:]); !ok || run != helperRun {
		return nil, false
	}
	var args []string
	if err := json.Unmarshal([]byte(given), &args); err != nil {
		return nil, false
	}
	return args, true
}

// testRun is the value of the last -test.run of args, as the flag package reads one (-test.run=v,
// --test.run=v, -test.run v, --test.run v), and false when args holds none before a "--".
func testRun(args []string) (string, bool) {
	run, found := "", false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		name := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		if name == a || !strings.HasPrefix(name, "test.run") {
			continue
		}
		switch rest := strings.TrimPrefix(name, "test.run"); {
		case rest == "" && i+1 < len(args):
			i++
			run, found = args[i], true
		case strings.HasPrefix(rest, "="):
			run, found = rest[1:], true
		}
	}
	return run, found
}
