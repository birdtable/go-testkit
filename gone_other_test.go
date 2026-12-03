//go:build !windows

package testkit

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

// waitGone is whether p has ended before ctx ends: off Windows no wait reaches a process that is not
// the caller's child, so p is signalled with 0 every 10 ms until it is gone, as init reaps an orphan.
func waitGone(ctx context.Context, p *os.Process) bool {
	for !errors.Is(p.Signal(syscall.Signal(0)), os.ErrProcessDone) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(10 * time.Millisecond):
		}
	}
	return true
}
