//go:build linux || darwin

package testkit

import (
	"errors"
	"math"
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

// signalPid gives its sender no pid of 0, 1 or -1, and none wider than a pid_t either way, whose low 32
// bits a kill would take: 1<<32 + 1 is 1 there and 1<<32 - 1 is -1. It gives it 2, the least pid that
// names one process, -2, that process's group, and the widest of each.
//
// What it costs when this fails: a pid read wrong ends every process the caller may signal, its own
// group, or init.
func TestSignalPidSendsToNoPidThatNamesMoreThanOneProcess(t *testing.T) {
	t.Parallel()
	for _, pid := range []int{-1, 0, 1, 1<<32 + 1, 1<<32 - 1, 1 << 32, -(1<<32 + 1), -(1<<32 - 1), math.MaxInt32 + 1, math.MinInt32} {
		var calls []sent
		if err := signalPid(plantedSend(&calls), pid, syscall.SIGKILL); !errors.Is(err, errSignalPid) || len(calls) != 0 {
			t.Errorf("pid %d: %v, sent %v; want errSignalPid and nothing sent", pid, err, calls)
		}
	}
	for _, pid := range []int{2, -2, math.MaxInt32, -math.MaxInt32} {
		var calls []sent
		if err := signalPid(plantedSend(&calls), pid, syscall.SIGHUP); err != nil || !slices.Equal(calls, []sent{{pid, syscall.SIGHUP}}) {
			t.Errorf("pid %d: %v, sent %v; want it sent SIGTERM once", pid, err, calls)
		}
	}
}

// killGroupBy checks the pid before it negates it: of a pid below 2 it sends nothing, one below -1 too,
// which negated would name a process and no group. Of 2 it sends SIGKILL to -2, once.
//
// What it costs when this fails: the kill of a child's tree reaches every process the caller may
// signal, for a pid of 1, or a process that is no child of the test's, for a negative one.
func TestKillGroupChecksThePidBeforeItNegatesIt(t *testing.T) {
	t.Parallel()
	for _, pid := range []int{-1, 0, 1, -2, -4242, -math.MaxInt32, 1<<32 + 1, 1<<32 - 1, math.MinInt} {
		var calls []sent
		if err := killGroupBy(plantedSend(&calls), pid); !errors.Is(err, errSignalPid) || len(calls) != 0 {
			t.Errorf("the group of pid %d: %v, sent %v; want errSignalPid and nothing sent", pid, err, calls)
		}
	}
	var calls []sent
	if err := killGroupBy(plantedSend(&calls), 2); err != nil || !slices.Equal(calls, []sent{{-2, syscall.SIGKILL}}) {
		t.Errorf("the group of pid 2: %v, sent %v; want SIGKILL to -2 once", err, calls)
	}
}
