package signalguard

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// root is the repository's top, two folders up from this package's.
const root = "../.."

// killsAReadPid is the text of a test that reads a pid and sends to it by a bare syscall.Kill, called
// and as a value, which would reach every process the caller may signal were that pid -1. It is a
// string, never code: the guard parses it, and nothing builds or runs it.
const killsAReadPid = `//go:build unix

package planted

import "syscall"

func ends(pid int) error {
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		return err
	}
	send := syscall.Kill
	return send(pid, 0)
}
`

// Check, asked from this package's folder, reads the module and every module nested in it and finds
// each kill by number in a checked send. TestMain has asked the same before this row starts.
//
// What it costs when this fails: a pid of 0, 1 or -1 reaches a kill by a path nothing checks, and a
// kill of -1 ends every process the caller may signal.
func TestEveryKillByNumberGoesByACheckedSend(t *testing.T) {
	t.Parallel()
	if err := Check(); err != nil {
		t.Error(err)
	}
}

// The guard finds a bare kill wherever it is planted: in a test file, a file that builds for any
// system or behind any tag, a nested module and a folder with no package of its own; under another
// name for the package, in parentheses, by a system call's number, and by a pidfd. It finds one in a
// file that holds a checked send too, and one given to a function that only has a checked send's name.
// It leaves alone a checked send, an os.Process's kill, a Kill of another package, and a dot folder.
//
// What it costs when this fails: a test that signals a number nothing checked is started.
func TestTheGuardFindsABareKillAndNothingElse(t *testing.T) {
	t.Parallel()
	imports := func(imp, body string) string {
		return "package planted\n\nimport " + imp + "\n\nfunc f(pid int) {\n\t" + body + "\n}\n"
	}
	cases := []struct {
		name, file, text string
		want             int
	}{
		{"called and as a value", "planted_test.go", killsAReadPid, 2},
		{"behind a tag", "planted_test.go", strings.Replace(killsAReadPid, "build unix", "build linux && live", 1), 2},
		{"in a nested module", "gate/planted_test.go", killsAReadPid, 2},
		{"in testdata", "fake/testdata/x/main.go", killsAReadPid, 2},
		{"under another name", "planted.go", imports(`sys "syscall"`, "_ = sys.Kill(pid, 9)"), 1},
		{"of x/sys/unix", "planted.go", imports(`"golang.org/x/sys/unix"`, "_ = unix.Tgkill(pid, pid, 9)"), 1},
		{"in parentheses", "planted.go", imports(`"syscall"`, "_ = (syscall).Kill(pid, 9)"), 1},
		{"by its number", "planted.go", imports(`"syscall"`, "syscall.RawSyscall(syscall.SYS_KILL, uintptr(pid), 9, 0)"), 1},
		{"by a pidfd", "planted.go", imports(`"golang.org/x/sys/unix"`, "_ = unix.PidfdSendSignal(pid, 9, nil, 0)"), 1},
		{"imported with a dot", "planted.go", imports(`. "syscall"`, "_ = Kill(pid, 9)"), 1},
		{"a file that does not parse", "planted.go", "package planted\n\nfunc {", 1},
		{"beside a checked send", "killat_unix.go", imports(`"syscall"`, "_ = killGroupBy(syscall.Kill, pid)\n\t_ = syscall.Kill(-pid, 9)"), 1},
		{"a checked send's name in another file", "planted.go", imports(`"syscall"`, "_ = killGroupBy(syscall.Kill, pid)"), 1},
		{"not a checked send's first argument", "killat_unix.go", imports(`"syscall"`, "_ = killGroupBy(nil, syscall.Kill(pid, 9))"), 1},
		{"the root's checked send", "killat_unix.go", imports(`"syscall"`, "_ = killGroupBy(syscall.Kill, pid)"), 0},
		{"contain's checked send", "contain/contain_linux.go", imports(`"syscall"`, "_ = tests.signal(syscall.Kill, 9)"), 0},
		{"an os.Process's", "planted.go", imports(`"os"`, "_ = (&os.Process{Pid: pid}).Kill()"), 0},
		{"a Kill of another package", "planted.go", imports(`"example.invalid/syscall2"`, "syscall2.Kill(pid)"), 0},
		{"in a dot folder", ".kept/planted.go", killsAReadPid, 0},
	}
	for _, tc := range cases {
		files := fstest.MapFS{"doc.go": {Data: []byte("package planted\n")}, tc.file: {Data: []byte(tc.text)}}
		bad, err := stray(files, module)
		if err != nil || len(bad) != tc.want {
			t.Errorf("%s: %q, %v; want %d found", tc.name, bad, err, tc.want)
		}
		for _, b := range bad {
			if !strings.HasPrefix(b, path.Join(module, tc.file)) {
				t.Errorf("%s: %q does not name the file %s", tc.name, b, tc.file)
			}
		}
	}
}

// Source the guard cannot find refuses the tests: a module folder with no Go file, a folder in no
// module of testkit's, and one whose go.mod names another module. contain's module is read as its own,
// by the path that names its checked send.
//
// What it costs when this fails: a test binary run away from its source starts tests whose signals
// nothing has read.
func TestSourceTheGuardCannotReadIsRefused(t *testing.T) {
	t.Parallel()
	if bad, err := stray(fstest.MapFS{"go.mod": {}}, module); err == nil {
		t.Errorf("a module with no Go file: %q and no error, want one", bad)
	}
	dir := t.TempDir()
	below := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(below, 0o700); err != nil {
		t.Fatal(err)
	}
	if top, name, err := moduleOf(below); err == nil {
		t.Errorf("a folder in no module: %s in %s and no error, want one", name, top)
	}
	mod := filepath.Join(dir, "go.mod")
	for _, tc := range []struct{ line, want string }{
		{"module example.invalid/m", ""},
		{"module " + module + "2", ""},
		{"module " + module, module},
		{"module " + module + "/contain", module + "/contain"},
	} {
		if err := os.WriteFile(mod, []byte(tc.line+"\n\ngo 1.27\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		top, name, err := moduleOf(below)
		if name != tc.want || (err == nil) != (tc.want != "") || err == nil && top != dir {
			t.Errorf("%s: the module %q in %q, %v; want %q in %q", tc.line, name, top, err, tc.want, dir)
		}
	}
}

// Every package of the root module and of contain that has tests calls Check from a test file, so no
// test binary of theirs starts a test first. gate and taskfile, whose own binaries do not ask, are
// read by the root's.
//
// What it costs when this fails: a new package's tests start while a kill nothing checked is in the
// module, and one of them may send it.
func TestEveryPackageWithTestsAsksTheGuard(t *testing.T) {
	t.Parallel()
	asks := map[string]bool{}
	err := fs.WalkDir(os.DirFS(root), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (p != "." && strings.HasPrefix(d.Name(), ".") || p == "gate" || p == "taskfile"):
			return fs.SkipDir
		case d.IsDir() || !strings.HasSuffix(p, "_test.go"):
			return nil
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			return fmt.Errorf("reading a test file: %w", err)
		}
		pkg := path.Dir(p)
		asks[pkg] = asks[pkg] || bytes.Contains(b, []byte("err := signalguard."+"Check(); err != nil"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for pkg, does := range asks {
		if !does {
			t.Errorf("no test file of %s calls signalguard's Check", pkg)
		}
	}
	for _, pkg := range []string{".", "contain", "contain/internal/signalguard", "fake", "internal/signalguard"} {
		if _, read := asks[pkg]; !read {
			t.Errorf("read no test of %s in %d packages, so this proves little", pkg, len(asks))
		}
	}
}

// contain's copy of this package is this one, byte for byte, so the rows here are of both.
//
// What it costs when this fails: contain's tests start behind a guard no row has read.
func TestContainsCopyOfTheGuardIsThisOne(t *testing.T) {
	t.Parallel()
	var read [][]byte
	for _, dir := range []string{".", filepath.Join(root, "contain", "internal", "signalguard")} {
		b, err := os.ReadFile(filepath.Join(dir, "signalguard.go"))
		if err != nil {
			t.Fatal(err)
		}
		read = append(read, b)
	}
	if !slices.Equal(read[0], read[1]) {
		t.Error("contain/internal/signalguard/signalguard.go is not internal/signalguard/signalguard.go; copy it over")
	}
}

// Check's error is errStray's, whatever it is of, so a TestMain's panic says no test was started.
//
// What it costs when this fails: a refused run reads as a crash of the test binary, with no reason.
func TestARefusalSaysNoTestWasStarted(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := Check(); !errors.Is(err, errStray) {
		t.Errorf("Check in a folder of no module: %v, want errStray", err)
	}
}
