//go:build !linux && !darwin

package testkit

import (
	"errors"
	"testing"
)

// Off Linux and macOS RerunKillAt starts no child, and its error matches errors.ErrUnsupported: its
// kill at the marker is SIGKILL to the child's group while the child is unreaped, which Windows does
// not give.
//
// What it costs when this fails: a crash test on Windows kills the child alone, and the grandchild it
// left goes on writing to the files the test reads as what survived.
func TestRerunKillAtIsRefusedOnWindows(t *testing.T) {
	t.Parallel()
	if out, err := RerunKillAt(bounded(t), testCap, killMarker, "hang"); !errors.Is(err, errors.ErrUnsupported) || errors.Is(err, ErrRefused) || out != nil {
		t.Errorf("RerunKillAt: %v, printed %q; want errors.ErrUnsupported and no child", err, out)
	}
}
