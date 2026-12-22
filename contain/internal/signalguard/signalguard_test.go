package signalguard

import (
	"strings"
	"testing"
	"testing/fstest"
)

// contain's copy of the guard finds a bare kill planted in contain's module, called and as a value, in
// a test file and in the file that holds init's checked send, and names the file. It leaves init's
// checked send alone, and finds nothing in the module as it is. The planted files are text it parses:
// nothing builds or runs them, and no signal is sent. The root's rows hold every other case, and this
// copy equal to the root's.
//
// What it costs when this fails: contain's tests start while one of them, or the PID 1 of a contained
// run, may send a signal to a number nothing checked.
func TestContainsGuardFindsABareKillInItsModule(t *testing.T) {
	t.Parallel()
	const contain = module + "/contain"
	planted := func(body string) string {
		return "package contain\n\nimport \"syscall\"\n\nfunc planted(pid int) {\n\t" + body + "\n}\n"
	}
	for _, tc := range []struct {
		name, file, text string
		want             int
	}{
		{"in a test file", "planted_linux_test.go", planted("_ = syscall.Kill(pid, 9)\n\tsend := syscall.Kill\n\t_ = send(pid, 9)"), 2},
		{"beside init's checked send", "contain_linux.go", planted("_ = tests.signal(syscall.Kill, 9)\n\t_ = syscall.Kill(pid, 9)"), 1},
		{"init's checked send", "contain_linux.go", planted("_ = tests.signal(syscall.Kill, 9)"), 0},
	} {
		bad, err := stray(fstest.MapFS{tc.file: {Data: []byte(tc.text)}}, contain)
		if err != nil || len(bad) != tc.want {
			t.Errorf("%s: %q, %v; want %d found", tc.name, bad, err, tc.want)
		}
		for _, b := range bad {
			if !strings.HasPrefix(b, contain+"/"+tc.file) {
				t.Errorf("%s: %q does not name the file %s", tc.name, b, tc.file)
			}
		}
	}
	if err := Check(); err != nil {
		t.Error(err)
	}
}
