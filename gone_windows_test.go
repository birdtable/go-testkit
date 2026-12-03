package testkit

import (
	"context"
	"os"
)

// waitGone is whether p has ended before ctx ends: on Windows a wait on its handle, which needs no
// parent.
func waitGone(ctx context.Context, p *os.Process) bool {
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		_, _ = p.Wait()
	}()
	select {
	case <-waited:
		return true
	case <-ctx.Done():
		return false
	}
}
