package contain

import (
	"errors"
	"math"
	"os"
	"slices"
	"syscall" //nolint:depguard // arch.ports.24: the signals and calls a planted sender is given, as the code under test names them
	"testing"
)

// sent is one signal a planted sender was given. No row here gives a pid to syscall.Kill.
type sent struct {
	pid int
	sig syscall.Signal
}

// plantedSend is a sender that sends nothing: it keeps what it was given in calls.
func plantedSend(calls *[]sent) func(int, syscall.Signal) error {
	return func(pid int, sig syscall.Signal) error {
		*calls = append(*calls, sent{pid, sig})
		return nil
	}
}

// contain's signalPid gives its sender no pid of 0, 1 or -1, and none wider than a pid_t either way,
// whose low 32 bits a kill would take. It gives it 2, -2 and the widest of each.
//
// What it costs when this fails: a pid read wrong ends every process init may signal, its own group,
// or init.
func TestSignalPidSendsToNoPidThatNamesMoreThanOneProcess(t *testing.T) {
	t.Parallel()
	for _, pid := range []int{-1, 0, 1, 1<<32 + 1, 1<<32 - 1, 1 << 32, -(1<<32 + 1), -(1<<32 - 1), math.MaxInt32 + 1, math.MinInt32} {
		var calls []sent
		if err := signalPid(plantedSend(&calls), pid, syscall.SIGKILL); !errors.Is(err, errSignalPid) || len(calls) != 0 {
			t.Errorf("pid %d: %v, sent %v; want errSignalPid and nothing sent", pid, err, calls)
		}
		p := &testsProcess{pid: pid}
		if err := p.signal(plantedSend(&calls), syscall.SIGHUP); !errors.Is(err, errSignalPid) || len(calls) != 0 {
			t.Errorf("tests of pid %d: %v, sent %v; want errSignalPid and nothing sent", pid, err, calls)
		}
	}
	for _, pid := range []int{2, -2, math.MaxInt32, -math.MaxInt32} {
		var calls []sent
		if err := signalPid(plantedSend(&calls), pid, syscall.SIGHUP); err != nil || !slices.Equal(calls, []sent{{pid, syscall.SIGHUP}}) {
			t.Errorf("pid %d: %v, sent %v; want it sent SIGTERM once", pid, err, calls)
		}
	}
}

// Init sends a signal on to the tests until it reaps them and never after: the reap of an orphan, a
// reap that found nothing and one that failed change nothing, and once a reap returned the tests' own
// pid, a signal is os.ErrProcessDone and nothing is sent. The reaps and the sends are planted.
//
// What it costs when this fails: a Ctrl-C as a contained run ends goes to whichever process was given
// the tests' number next.
func TestInitSendsNothingToTheTestsOnceTheyAreReaped(t *testing.T) {
	t.Parallel()
	const pid, orphan = 4242, 4243
	p := &testsProcess{pid: pid}
	for _, tc := range []struct {
		name  string
		got   int
		err   error
		tests bool // the reap was of the tests
		after bool // a signal after it is sent
	}{
		{"an orphan", orphan, nil, false, true},
		{"nothing to reap", 0, nil, false, true},
		{"a reap that failed", -1, syscall.EINTR, false, true},
		{"the tests", pid, nil, true, false},
		{"an orphan after the tests", orphan, nil, false, false},
	} {
		_, tests, err := p.reap(func(_ int, _ *syscall.WaitStatus, _ int, _ *syscall.Rusage) (int, error) { return tc.got, tc.err })
		if tests != tc.tests || !errors.Is(err, tc.err) {
			t.Errorf("%s: the tests reaped %v, %v; want %v, %v", tc.name, tests, err, tc.tests, tc.err)
		}
		var calls []sent
		err = p.signal(plantedSend(&calls), syscall.SIGHUP)
		if tc.after && (err != nil || !slices.Equal(calls, []sent{{pid, syscall.SIGHUP}})) {
			t.Errorf("%s: then a signal: %v, sent %v; want it sent to the tests once", tc.name, err, calls)
		}
		if !tc.after && (!errors.Is(err, os.ErrProcessDone) || len(calls) != 0) {
			t.Errorf("%s: then a signal: %v, sent %v; want os.ErrProcessDone and nothing sent", tc.name, err, calls)
		}
	}
}

// The send and the reap each hold the one lock while they run, so neither starts inside the other, and
// the reap takes any child and never blocks with the lock held.
//
// What it costs when this fails: a signal checked before the reap is sent after it, to a number that is
// no longer the tests', or a signal waits for the tests to end and so never reaches them.
func TestTheSendAndTheReapHoldOneLock(t *testing.T) {
	t.Parallel()
	p := &testsProcess{pid: 4242}
	held := func(during string) {
		if p.mu.TryLock() {
			p.mu.Unlock()
			t.Errorf("the lock was free during %s", during)
		}
	}
	if err := p.signal(func(int, syscall.Signal) error { held("the send"); return nil }, syscall.SIGHUP); err != nil {
		t.Error(err)
	}
	_, _, err := p.reap(func(pid int, _ *syscall.WaitStatus, options int, _ *syscall.Rusage) (int, error) {
		held("the reap")
		if pid != -1 || options != syscall.WNOHANG {
			t.Errorf("the reap asked for pid %d with options %#x; want any child, -1, with WNOHANG alone", pid, options)
		}
		return 4242, nil
	})
	if err != nil {
		t.Error(err)
	}
	if !p.mu.TryLock() {
		t.Fatal("the lock is held after the send and the reap")
	}
	p.mu.Unlock()
}
