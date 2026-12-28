//go:build !windows

package testkit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestARefusedRemovalIsNotTriedAgainOffWindows: on Linux and macOS a removal the system refuses, of a
// folder in one this account may not write, is returned with no wait and nothing said.
//
// What it costs when this fails: a refusal no wait ends, as every one is there, holds a run for 10 s.
func TestARefusedRemovalIsNotTriedAgainOffWindows(t *testing.T) {
	t.Parallel()
	parent := filepath.Join(t.TempDir(), "parent")
	dir := filepath.Join(parent, "own")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(parent, 0o700); err != nil {
			t.Error(err)
		}
	})
	var w countedWaits
	if err := removeOwn(dir, w.removal(nil)); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("the removal gave %v, want it refused for want of permission, or the row holds nothing", err)
	}
	if len(w.waits) != 0 || w.said.Len() != 0 {
		t.Errorf("it waited %v and said %q, want no wait and no word", w.waits, w.said.String())
	}
}
