package contain

import (
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
	"syscall" //nolint:depguard // arch.ports.24: wait4, waitid and the kill of init's child, which contain, importing none of birdtable's libraries, names itself, as contain_linux.go does
)

// errSignalPid is signalPid's refusal.
var errSignalPid = errors.New("contain: a signal to a pid below 2 by its size, or wider than a pid_t, is refused, since 0 names the caller's own process group, 1 init and -1 every process it may signal; nothing was sent")

// signalPid sends sig by send, syscall.Kill but in a test, to the process pid, or for a pid below 0 to
// the process group -pid. A pid that names no single process or group is errSignalPid, nothing sent.
// It is the root's own, copied: this module requires a version of the root that exports none.
func signalPid(send func(pid int, sig syscall.Signal) error, pid int, sig syscall.Signal) error {
	if pid > -2 && pid < 2 || pid > math.MaxInt32 || pid < -math.MaxInt32 {
		return fmt.Errorf("%w: pid %d", errSignalPid, pid)
	}
	return send(pid, sig)
}

// testsProcess is the tests' process as init holds it. mu is held over each signal to it and over each
// reap, so no signal goes to its number once the reap has let the kernel give that number away.
type testsProcess struct {
	pid    int
	mu     sync.Mutex
	reaped bool // under mu
}

// signal sends sig to the tests by send, or is os.ErrProcessDone once they are reaped.
func (p *testsProcess) signal(send func(pid int, sig syscall.Signal) error, sig syscall.Signal) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reaped {
		return os.ErrProcessDone
	}
	return signalPid(send, p.pid, sig)
}

// wait reaps every child of init's until it has reaped the tests, and is how they ended. It waits for
// an exit with mu free, leaving the child unreaped, so a signal still reaches tests that run.
func (p *testsProcess) wait() (syscall.WaitStatus, error) {
	for {
		if err := anyExitedUnreaped(); err != nil {
			return 0, err
		}
		ws, done, err := p.reap(syscall.Wait4)
		if done || err != nil && !errors.Is(err, syscall.EINTR) {
			return ws, err
		}
	}
}

// reap takes one exited child by wait4, syscall.Wait4 but in a test, and is its status and whether it
// was the tests. It never blocks: mu is held.
func (p *testsProcess) reap(wait4 func(pid int, ws *syscall.WaitStatus, options int, usage *syscall.Rusage) (int, error)) (ws syscall.WaitStatus, tests bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	got, err := wait4(-1, &ws, syscall.WNOHANG, nil)
	tests = err == nil && got == p.pid
	p.reaped = p.reaped || tests
	return ws, tests, err
}

// anyExitedUnreaped waits until a child of this process has exited and leaves it unreaped: waitid of
// P_ALL, 0, with WEXITED and WNOWAIT. Linux takes no siginfo to fill.
func anyExitedUnreaped() error {
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, 0, 0, 0, syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		switch errno {
		case 0:
			return nil
		case syscall.EINTR:
		default:
			return fmt.Errorf("waiting for a child to exit: %w", errno)
		}
	}
}
