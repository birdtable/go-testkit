package testkit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall" //nolint:depguard // arch.ports.24: the open that shares with nobody, and the error numbers, as the code under test names them
	"testing"
)

// holdAlone opens the file or folder name and shares it with nobody, so Windows refuses its removal as
// in use until let is called, or t ends.
func holdAlone(t *testing.T, name string) (let func(), err error) {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, fmt.Errorf("the name %q: %w", name, err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, fmt.Errorf("opening %s alone: %w", name, err)
	}
	let = sync.OnceFunc(func() {
		if err := syscall.CloseHandle(h); err != nil {
			t.Errorf("letting go of %s: %v", name, err)
		}
	})
	t.Cleanup(let)
	return let, nil
}

// heldRun is a run of Main whose test leaves held, a file in the run's own folder or "." for the folder
// itself, open and shared with nobody; at wait number until, it is let go, and at 0 never.
type heldRun struct {
	countedWaits
	own, name string // the run's own folder, and what was held
	let       func() // lets go of it
	code      int
	err       error
}

// runHeld is the heldRun of held and until.
func runHeld(t *testing.T, held string, until int) *heldRun {
	t.Helper()
	h := &heldRun{}
	var planted error
	removing := h.removal(func(n int) {
		if n == until {
			h.let()
		}
	})
	h.code, h.err = run(runner(func() int {
		h.own = own(t)
		h.name = filepath.Join(h.own, held)
		planted = os.WriteFile(filepath.Join(h.own, "held.exe"), nil, 0o600)
		if planted == nil {
			h.let, planted = holdAlone(t, h.name)
		}
		return 0
	}), os.Environ(), []Option{func(c *conf) { c.removal = removing }})
	if planted != nil {
		t.Fatalf("nothing could be held in the run's folder: %v", planted)
	}
	return h
}

// lines is each line the removal said.
func (h *heldRun) lines() []string {
	return strings.Split(strings.TrimSuffix(h.said.String(), "\n"), "\n")
}

// TestMainRemovesWhatIsLetGoAfterItsFirstTryAndSaysSo: on Windows a file in the run's folder, or the
// folder itself, that is held when the tests end and let go at the second wait is removed by the try
// after it. Main has the tests' code and no error, and says two lines: the refusal and the end, each
// naming what was held, the end with its tries and how long they took.
//
// What it costs when this fails: a package whose tests all passed fails on a program that had ended and
// that Windows held a moment longer, as a run did on a gragas.exe; or it passes late and nobody can see why.
func TestMainRemovesWhatIsLetGoAfterItsFirstTryAndSaysSo(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, which every test reads; its restore puts it back
	for _, tc := range []struct{ name, held string }{{"a file", "held.exe"}, {"the folder itself", "."}} { //nolint:paralleltest // serial: as above, each row runs run
		t.Run(tc.name, func(t *testing.T) {
			h := runHeld(t, tc.held, 2)
			if h.code != 0 || h.err != nil {
				t.Errorf("run: code %d, %v, want 0 and no error", h.code, h.err)
			}
			if len(h.waits) != 2 {
				t.Errorf("it waited %d times, want 2: it was let go at the second", len(h.waits))
			}
			if _, err := os.Stat(h.own); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the folder %s is still there after run: %v", h.own, err)
			}
			said := h.lines()
			if len(said) != 2 || !strings.Contains(said[0], "was refused, and is tried again for 10s: ") ||
				!strings.Contains(said[1], "was removed, by 2 more tries in ") {
				t.Fatalf("it said %q, want the refusal and the removal by 2 more tries", said)
			}
			for _, line := range said {
				if !strings.Contains(line, filepath.Base(h.name)+": ") {
					t.Errorf("it said %q, want it to name %s", line, h.name)
				}
			}
		})
	}
}

// TestMainFailsNamingAFileHeldPastItsLastTry: on Windows a file in the run's folder that is never let go
// is tried after each wait of the run's own removal and no more, and Main then has an error that names
// it, and says it was not removed.
//
// What it costs when this fails: a program a test left running passes unseen, or holds the run for good.
func TestMainFailsNamingAFileHeldPastItsLastTry(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, which every test reads; its restore puts it back
	h := runHeld(t, "held.exe", 0)
	if h.err == nil || !strings.Contains(h.err.Error(), "their environment was not put back: ") || !strings.Contains(h.err.Error(), "held.exe: ") {
		t.Errorf("run: %v, want an error that the environment was not put back, naming held.exe", h.err)
	}
	if want := newRemoval().waits; !slices.Equal(h.waits, want) {
		t.Errorf("it waited %v, want %v", h.waits, want)
	}
	if said := h.lines(); len(said) != 2 || !strings.Contains(said[1], "was not removed, by 8 more tries in ") || !strings.Contains(said[1], "held.exe: ") {
		t.Errorf("it said %q, want the refusal and that held.exe was not removed by 8 more tries", said)
	}
	if _, err := os.Stat(h.name); err != nil {
		t.Errorf("the file held to the end: %v, want it still there", err)
	}
	h.let()
	if err := os.RemoveAll(h.own); err != nil {
		t.Errorf("the folder, once the file was let go: %v", err)
	}
}

// TestOnlyARefusalAnotherProcessCanEndIsTriedAgain: on Windows passing is true for a file in use, access
// denied and a folder not empty, as os gives them, and false for another error and for none.
//
// What it costs when this fails: one of the three ways Windows refuses a file held a moment longer fails
// the run at once, or an error no wait ends holds it for 10 s.
func TestOnlyARefusalAnotherProcessCanEndIsTriedAgain(t *testing.T) {
	t.Parallel()
	for errno, want := range map[syscall.Errno]bool{
		5:   true,  // ERROR_ACCESS_DENIED
		32:  true,  // ERROR_SHARING_VIOLATION
		145: true,  // ERROR_DIR_NOT_EMPTY
		3:   false, // ERROR_PATH_NOT_FOUND
		19:  false, // ERROR_WRITE_PROTECT
		123: false, // ERROR_INVALID_NAME
	} {
		if got := passing(&fs.PathError{Op: "unlinkat", Path: "held.exe", Err: errno}); got != want {
			t.Errorf("passing of error %d (%v) is %v, want %v", int(errno), errno, got, want)
		}
	}
	if passing(nil) {
		t.Error("passing of no error is true")
	}
}
