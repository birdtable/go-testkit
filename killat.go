package testkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec" //nolint:depguard // the child Rerun starts, given the process group RerunKillAt kills
	"strings"
	"sync"
)

// ErrNotKilled is the error of a RerunKillAt whose child was not killed at its marker: it ended, or its
// deadline, context or output cap ended it, before it printed the marker, or it ended by itself after
// the marker and before the kill reached it.
var ErrNotKilled = errors.New("the rerun child was not killed at its marker")

// RerunKillAt runs the child as Rerun does, under the same caller-given deadline and output cap, in the
// environment Clean gives, with the same -test.timeout that ends a child whose parent is gone, and kills
// it and its tree at the first line of its stdout that starts with marker, as soon as the marker's bytes
// are read, by SIGKILL, which no process can catch. It returns what the child printed, stdout then
// stderr, at most outputCap bytes of each, and no error once the kill ended it. It is for a test of
// what a crash leaves: the child writes, prints the marker where it is to be killed, and waits, and the
// test reads what survived.
//
// A kill is a crash of the process, not a loss of power: what the child wrote is in the system's file
// cache, which outlives the kill, so a test of it does not find a write that lacks an fsync.
//
// The marker is matched at a line's start, on stdout alone, as fmt.Println(marker) writes it; t.Log
// indents its lines in go test's output, so a line it writes never matches. The tree is the child's
// process group: the child is started as the leader of a group of its own, so each process it starts
// is in that group unless it leaves it, by setsid or setpgid, and one that left is not killed. A
// terminal's interrupt, sent to the test's group, does not reach it: its deadline does. The group
// is killed only while the child is unreaped, so its id is still the child's, and a later process that
// took the id is never sent the kill.
//
// A child not killed at the marker has an error that is ErrNotKilled, with what it printed, and says
// why: one its deadline or ctx ended is ErrEnded too, one that wrote past outputCap ErrOutputCap too, and
// one that ended by itself gives its code. An empty marker, or one that holds a newline or a carriage
// return, which no line starts with, starts nothing, and its error is ErrRefused, as Rerun's bounds are.
// It runs on Linux and macOS alone. Elsewhere it starts nothing and its error matches
// errors.ErrUnsupported: its kill at the marker is SIGKILL to the child's group while the child is
// unreaped, and Windows has neither.
func RerunKillAt(ctx context.Context, outputCap int, marker string, args ...string) (out []byte, err error) {
	if marker == "" || strings.ContainsAny(marker, "\r\n") {
		return nil, fmt.Errorf("%w: the marker %q, and a marker is a line's start: not empty, with no newline or carriage return", ErrRefused, marker)
	}
	if errKillAt != nil {
		return nil, errKillAt
	}
	k := &killAt{line: atLine{marker: marker, seen: make(chan struct{})}, reaping: make(chan struct{})}
	code, out, err := rerun(ctx, outputCap, rerunHow{kill: k}, childGrace, args)
	return out, k.verdict(code, err)
}

// killAt is a RerunKillAt's kill. line watches the child's stdout for the marker; untilExit then sends
// the child's group SIGKILL, under mu, unless gone says the child has exited and may be reaped; state is
// the child's once it is reaped.
type killAt struct {
	line    atLine
	mu      sync.Mutex
	gone    bool
	sent    bool
	reaping chan struct{}    // closed once gone is set
	err     error            // why the wait for the child's exit failed, if it did
	state   *os.ProcessState // the child's, once reaped
}

// The three steps rerun takes for a RerunKillAt, and none for a k of nil: every other Rerun.

// tree watches the child's stdout for the marker; every rerun starts the child as the leader of a
// process group of its own, the tree the kill ends. The watch reads each byte before the cap does, so
// the cap's cut never hides the marker.
func (k *killAt) tree(cmd *exec.Cmd, stdout io.Writer) {
	if k == nil {
		return
	}
	cmd.Stdout = io.MultiWriter(&k.line, stdout)
}

// untilExit kills the group of the started child pid once its marker is seen, in a goroutine wg holds,
// and waits until the child has exited, leaving it unreaped. Then it marks the child gone, under mu, so
// no kill is sent once Wait may reap it and the id may be another's. A wait that fails marks it gone
// too.
func (k *killAt) untilExit(wg *sync.WaitGroup, pid int) {
	if k == nil {
		return
	}
	wg.Go(func() {
		select {
		case <-k.line.seen:
		case <-k.reaping:
			return
		}
		k.mu.Lock()
		defer k.mu.Unlock()
		if !k.gone {
			k.sent = killGroup(pid) == nil
		}
	})
	k.err = exitedUnreaped(pid)
	k.mu.Lock()
	k.gone = true
	k.mu.Unlock()
	close(k.reaping)
}

// reaped keeps the reaped child's state, which says whether the kill ended it.
func (k *killAt) reaped(state *os.ProcessState) {
	if k != nil {
		k.state = state
	}
}

// verdict is RerunKillAt's error from the code and error rerun gave: none, or the cap's, where the kill
// ended the child; else ErrNotKilled and why.
func (k *killAt) verdict(code int, err error) error {
	switch {
	case k.sent && killedBy(k.state) && errors.Is(err, ErrOutputCap):
		return err
	case k.sent && killedBy(k.state):
		return k.err
	case err != nil:
		return errors.Join(fmt.Errorf("%w: %w", ErrNotKilled, err), k.err)
	case k.line.hit():
		return fmt.Errorf("%w: it exited with code %d after its marker, before the kill reached it", ErrNotKilled, code)
	}
	return fmt.Errorf("%w: it exited with code %d before it printed its marker", ErrNotKilled, code)
}

// atLine watches a child's stdout for a line that starts with marker, and closes seen once the marker's
// last byte is read at a line's start. It keeps no bytes, only how much of the line so far is the
// marker's start.
type atLine struct {
	marker string
	seen   chan struct{}
	at     int // the bytes of this line that match the marker, or -1 once it cannot
	once   sync.Once
}

func (a *atLine) Write(p []byte) (int, error) {
	for _, b := range p {
		switch {
		case b == '\n':
			a.at = 0
		case a.at < 0 || a.at == len(a.marker):
		case b != a.marker[a.at]:
			a.at = -1
		default:
			if a.at++; a.at == len(a.marker) {
				a.once.Do(func() { close(a.seen) })
			}
		}
	}
	return len(p), nil
}

// hit is whether the marker was seen.
func (a *atLine) hit() bool {
	select {
	case <-a.seen:
		return true
	default:
		return false
	}
}
