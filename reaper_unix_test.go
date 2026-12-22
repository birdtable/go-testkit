//go:build linux || darwin

package testkit

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// killPrints is put before the reaper's script: a function named kill, which prints its arguments and
// signals nothing. A shell that would run its own kill in the function's place ends with code 3 before
// the script is reached; it is asked by kill -l, which signals nothing either way.
const killPrints = `kill() { printf '%s\n' "$*"; }
[ "$(kill -l)" = "-l" ] || exit 3
`

// The reaper's own script, run by /bin/sh with a kill that only prints, kills the group 2 when the pipe
// ends with no word, and nothing when it read -1, 0, 1, an empty line, a word, two numbers, a number
// with a 0 in front or one wider than a pid_t; nor when the word came or the id's line was cut short.
// Each ends with code 0. The guard of signals in internal/signalguard reads Go alone, so this row is
// what holds the script.
//
// What it costs when this fails: a test process that dies takes with it every process the caller may
// signal, by kill -- -1.
func TestTheReaperKillsNoGroupItCannotHaveBeenGiven(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ given, want string }{
		{"2\n", "-s KILL -- -2\n"},
		{"-1\n", ""},
		{"0\n", ""},
		{"1\n", ""},
		{"\n", ""},
		{"ready\n", ""},
		{"2 3\n", ""},
		{"01\n", ""},
		{"4294967297\n", ""},
		{"2147483648\n", ""},
		{"99999999999999999999\n", ""},
		{"2\n\n", ""},
		{"2", ""},
		{"", ""},
	} {
		cmd := exec.CommandContext(bounded(t), "/bin/sh", "-c", killPrints+reaperScript)
		cmd.Stdin, cmd.Dir, cmd.Env = strings.NewReader(tc.given), "/", []string{}
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 3 {
			t.Fatal("this /bin/sh runs its own kill in place of a function of that name, so the script was not run")
		}
		if err != nil || string(out) != tc.want {
			t.Errorf("given %q: %v, printed %q; want code 0 and %q", tc.given, err, out, tc.want)
		}
	}
}

// started gives the reaper no pid killGroup would refuse: that is errSignalPid, and the pipe holds
// nothing. It gives it 2 as a line of its own. The pipe is the row's, with no reaper at its end.
//
// What it costs when this fails: the reaper is handed a number that names more than one process, and
// its own check is all that is left.
func TestStartedGivesTheReaperNoPidItWouldNotKill(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		pid  int
		want string
	}{{-1, ""}, {0, ""}, {1, ""}, {-4242, ""}, {1<<32 + 1, ""}, {2, "2\n"}} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		err = (&tree{word: w}).started(&os.Process{Pid: tc.pid})
		if refused := errors.Is(err, errSignalPid); refused != (tc.want == "") || !refused && err != nil {
			t.Errorf("pid %d: %v; want errSignalPid: %v", tc.pid, err, tc.want == "")
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
		b, err := io.ReadAll(r)
		if err != nil || string(b) != tc.want {
			t.Errorf("pid %d: the pipe held %q, %v; want %q", tc.pid, b, err, tc.want)
		}
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}
}
