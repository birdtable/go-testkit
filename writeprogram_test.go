package testkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

// TestWriteProgramRefusesAPathInUseAndAModeBesideThePermissionBits: WriteProgram leaves a file
// already at the path as it was, and refuses a mode with a bit beside the permission bits, as
// setuid or a folder's, writing nothing.
//
// What it costs when this fails: a test writes over a program another test still runs, or makes a
// setuid program or something that is not a file.
func TestWriteProgramRefusesAPathInUseAndAModeBesideThePermissionBits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	taken := filepath.Join(dir, "taken")
	if err := os.WriteFile(taken, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteProgram(taken, []byte("new"), 0o755); err == nil {
		t.Errorf("WriteProgram over %s gave no error", taken)
	}
	if got, err := os.ReadFile(taken); err != nil || string(got) != "kept" {
		t.Errorf("the file at the path is %q (%v), want %q as it was", got, err, "kept")
	}
	for _, mode := range []fs.FileMode{fs.ModeSetuid | 0o755, fs.ModeDir | 0o755, fs.ModeSymlink | 0o777} {
		path := filepath.Join(dir, "tool")
		if err := WriteProgram(path, []byte("body"), mode); err == nil {
			t.Errorf("WriteProgram with mode %v gave no error", mode)
		}
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("WriteProgram with mode %v left something at the path: %v", mode, err)
		}
	}
}

// TestAWrittenProgramStartsWhileOtherGoroutinesFork is the stress row: installRounds times,
// WriteProgram writes a built program's bytes to a fresh path and the program is started at once, by
// installers goroutines together, while four goroutines start the built program in a loop until the
// last one has run. Every start of a written program runs it: none fails, ETXTBSY (`text file busy`)
// on Linux among the failures it would show.
//
// What it costs when this fails: a test that writes a program and starts it fails now and then on
// Linux, when any other test in its binary forks while the program is being written.
func TestAWrittenProgramStartsWhileOtherGoroutinesFork(t *testing.T) {
	t.Parallel()
	built, err := Build(plantProgram(t, progStreams)).resolve()
	if err != nil {
		t.Fatalf("the build of the program failed: %v", err)
	}
	body, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	// started is whether one start ran the program, which exits 3; any other error is its start's.
	started := func(path string) error {
		err := exec.CommandContext(t.Context(), path).Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 3 {
			return nil
		}
		return fmt.Errorf("%s: %w, want exit 3", path, err)
	}
	var done atomic.Bool
	var forks sync.WaitGroup
	forkErrs := make([]error, 4)
	for i := range forkErrs {
		forks.Go(func() {
			for !done.Load() && forkErrs[i] == nil {
				forkErrs[i] = started(built)
			}
		})
	}
	var (
		next    atomic.Int64
		mu      sync.Mutex
		failed  []error
		writers sync.WaitGroup
	)
	rounds := installRounds()
	for range installers {
		writers.Go(func() {
			for next.Add(1) <= int64(rounds) {
				path := filepath.Join(t.TempDir(), "tool"+exeSuffix)
				err := WriteProgram(path, body, 0o755)
				if err == nil {
					err = started(path)
				}
				if err != nil {
					mu.Lock()
					failed = append(failed, err)
					mu.Unlock()
				}
			}
		})
	}
	writers.Wait()
	done.Store(true)
	forks.Wait()
	if err := errors.Join(forkErrs...); err != nil {
		t.Errorf("a start of the built program beside the writes failed: %v", err)
	}
	if len(failed) > 0 {
		t.Errorf("%d of %d written programs did not run, the first: %v", len(failed), rounds, failed[0])
	}
}
