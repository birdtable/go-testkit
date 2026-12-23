package testkit

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// resolved is the path p names with its links resolved, or what failed.
func resolved(p string, err error) string {
	if err == nil {
		p, err = filepath.EvalSymlinks(p)
	}
	if err != nil {
		return err.Error()
	}
	return p
}

// lookIn is exec.LookPath's answer for name on the PATH path, resolved.
func lookIn(t *testing.T, path, name string) string {
	t.Helper()
	old := os.Getenv("PATH")
	if err := os.Setenv("PATH", path); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Setenv("PATH", old); err != nil {
			t.Fatal(err)
		}
	}()
	return resolved(exec.LookPath(name))
}

// TestSelfOnPathPutsTheTestBinaryFirstOnPathForTheTestsAndTheirChildren: under run with
// SelfOnPath("tool"), from a run whose PATH already finds a program named tool, the tests' PATH starts
// with bin beneath the folder Isolate made, and tool on it, and on the PATH a child given
// Clean(os.Environ()) reads, resolves to the running test binary. After run that folder is gone and
// the environment, PATH with it, is the run's again.
//
// What it costs when this fails: a test that looks its program up on PATH runs the copy the person
// installed, and passes or fails on what the machine holds.
func TestSelfOnPathPutsTheTestBinaryFirstOnPathForTheTestsAndTheirChildren(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, which every test reads; its restore puts it back.
	Links(t)
	decoy := t.TempDir()
	if err := os.WriteFile(filepath.Join(decoy, "tool"+exeSuffix), []byte("not the test binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	before, self := byName(os.Environ()), resolved(os.Executable())
	start := append(os.Environ(), "PATH="+decoy+string(os.PathListSeparator)+before["PATH"])
	if got := lookIn(t, lookup(start, "PATH"), "tool"); got == self || !strings.HasPrefix(got, resolved(decoy, nil)) {
		t.Fatalf("the run's PATH finds tool at %s, want the decoy in %s", got, decoy)
	}
	var bin, first, inTests, inChild string
	code, err := run(runner(func() int {
		bin = filepath.Join(own(t), "bin")
		first, _, _ = strings.Cut(os.Getenv("PATH"), string(os.PathListSeparator))
		inTests = lookIn(t, os.Getenv("PATH"), "tool")
		inChild = lookIn(t, child(t, Clean(os.Environ()))["PATH"], "tool")
		return 0
	}), start, []Option{SelfOnPath("tool")})
	if code != 0 || err != nil {
		t.Fatalf("run with SelfOnPath: code %d, %v", code, err)
	}
	if first != bin {
		t.Errorf("the tests' PATH starts with %q, want %s", first, bin)
	}
	if inTests != self || inChild != self {
		t.Errorf("tool on PATH is %s in the tests and %s in a child, want the test binary %s", inTests, inChild, self)
	}
	if _, err := os.Lstat(bin); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s is still there after run: %v", bin, err)
	}
	if after := byName(os.Environ()); !maps.Equal(after, before) {
		t.Errorf("after run the environment is\n%v\nwant\n%v", after, before)
	}
}

// oneTest is a test of this package that passes at once and starts nothing, so a start that is not
// refused ends by itself.
const oneTest = "TestReadyWritesNothingOutsideAChild"

// startedAs is the exit code and the output of the test binary started as name with the environment
// env, to run oneTest and name each test it runs. The code is -1 where it did not start.
func startedAs(t *testing.T, name string, env []string) (code int, out string) {
	t.Helper()
	cmd := exec.CommandContext(bounded(t), name, "-test.v", "-test.run=^"+oneTest+"$")
	cmd.Env = env
	b, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Errorf("%s did not start: %v", name, err)
		return -1, string(b)
	}
	return cmd.ProcessState.ExitCode(), string(b)
}

// TestMainRunsNoTestInAStartByALinkOfSelfOnPath: under run with SelfOnPath("tool"), a child started as
// tool with Clean's PATH, by the bare name, by its file's name or by the link's path, whose TestMain
// calls Main, runs no test and ends with a failure that names SelfOnPath and TestMain. A child started as tool
// whose TestMain ends before Main does what it did. A child started by the binary's own path runs its
// test, though SelfOnPath linked the binary under that very name too, and so does one started by a
// link named tool in a folder bin that is the person's own, beneath no folder Isolate made.
//
// What it costs when this fails: a package that forgets the branch in TestMain starts itself again and
// again until the machine has no process left; or a rerun of the tests' own, or a binary the person
// named tool, is refused and its tests never run.
func TestMainRunsNoTestInAStartByALinkOfSelfOnPath(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, which every test reads; its restore puts it back.
	Links(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	byHand, out := filepath.Join(dir, selfBin, "tool"+exeSuffix), filepath.Join(dir, "environ")
	if err := os.Mkdir(filepath.Dir(byHand), 0o700); err != nil {
		t.Fatal(err)
	}
	Link(t, self, byHand)
	runs := func(what string, code int, said string) {
		t.Helper()
		if code != 0 || !strings.Contains(said, "--- PASS: "+oneTest) {
			t.Errorf("%s: code %d, want its test run and passed\n%s", what, code, said)
		}
	}
	code, err := run(runner(func() int {
		env := Clean(os.Environ())
		for _, name := range []string{"tool", "tool" + exeSuffix, filepath.Join(own(t), selfBin, "tool"+exeSuffix)} {
			code, said := startedAs(t, name, env)
			if code == 0 || strings.Contains(said, "=== RUN") {
				t.Errorf("started as %s: code %d, want a failure and no test run\n%s", name, code, said)
			}
			for _, w := range []string{"SelfOnPath linked this test binary as ", "branch in TestMain, before Main"} {
				if !strings.Contains(said, w) {
					t.Errorf("started as %s: it said %q, want it to hold %q", name, said, w)
				}
			}
		}
		if code, said := startedAs(t, "tool", append(env, childName+"="+out)); code != 0 {
			t.Errorf("started as tool, with a TestMain that ends before Main: code %d, want 0\n%s", code, said)
		}
		code, said := startedAs(t, self, env)
		runs("started by the binary's own path", code, said)
		return 0
	}), os.Environ(), []Option{SelfOnPath("tool"), SelfOnPath(strings.TrimSuffix(filepath.Base(self), exeSuffix))})
	if code != 0 || err != nil {
		t.Fatalf("run with SelfOnPath: code %d, %v", code, err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("a start as tool whose TestMain ends before Main did not do its work: %v", err)
	}
	code, said := startedAs(t, byHand, Clean(os.Environ()))
	runs("started by a link no SelfOnPath made", code, said)
}

// TestSelfOnPathRefusesANameThatIsNotOneFileAndALinkTheSystemRefuses: run given SelfOnPath with a
// name that is not one file name fails, naming it, before any test runs, and puts the environment
// back, each such name refused as given, before any suffix, on every system; a link the system refuses is an error naming the link and the system in NoLinks' words, and
// PATH is as it was. Build and BuildAt refuse SelfOnPath, naming it, and Isolate takes it.
//
// What it costs when this fails: a name such as ../x plants a link to the test binary outside the
// folder restore removes; a run where no link could be made runs its tests with the person's program
// on PATH; or Build drops the option and says nothing.
func TestSelfOnPathRefusesANameThatIsNotOneFileAndALinkTheSystemRefuses(t *testing.T) { //nolint:paralleltest // serial: run clears the process's environment, which every test reads; its restore puts it back.
	before := byName(os.Environ())
	for _, n := range []string{"", ".", "..", filepath.Join("..", "x"), filepath.Join("a", "b"), filepath.Join(t.TempDir(), "x")} {
		ran := false
		code, err := run(runner(func() int { ran = true; return 0 }), os.Environ(), []Option{SelfOnPath(n)})
		if code == 0 || ran || err == nil || !strings.Contains(err.Error(), "SelfOnPath was given "+strconv.Quote(n)) {
			t.Errorf("run with SelfOnPath(%q): code %d, tests ran %v, %v; want a refusal naming it, and no test run", n, code, ran, err)
		}
		if after := byName(os.Environ()); !maps.Equal(after, before) {
			t.Errorf("after a refused SelfOnPath(%q) the environment is\n%v\nwant\n%v", n, after, before)
		}
		if oneFileName(n) {
			t.Errorf("oneFileName(%q) is true; want it refused as given, as no suffix added after can make it one file", n)
		}
	}
	if !oneFileName("tool") || !oneFileName("...exe") {
		t.Errorf("oneFileName refused tool or ...exe, each one file name")
	}
	bin := filepath.Join(t.TempDir(), "bin")
	err := selfOnPath(bin, []string{"tool"}, func(string, string) error { return errors.New("planted refusal") })
	for _, w := range []string{filepath.Join(bin, "tool"+exeSuffix), refusesLinks, "planted refusal"} {
		if err == nil || !strings.Contains(err.Error(), w) {
			t.Errorf("a refused link: %v; want it to hold %q", err, w)
		}
	}
	if path := os.Getenv("PATH"); path != before["PATH"] {
		t.Errorf("a refused link left PATH %q, want %q", path, before["PATH"])
	}
	if got := Build(".", SelfOnPath("x")).Run().Stderr; !strings.Contains(got, "Build was given SelfOnPath, an option of Main") {
		t.Errorf("Build given SelfOnPath: %q, want its refusal naming it", got)
	}
	if r := record(t, func(tb testing.TB) { tb.Helper(); BuildAt(tb, "v0.0.0-planted", "./planted", SelfOnPath("x")) }); !strings.Contains(r.failed, "BuildAt was given SelfOnPath, an option of Main") {
		t.Errorf("BuildAt given SelfOnPath: %q, want its refusal naming it", r.failed)
	}
	if err := mainOnly("Isolate", []Option{SelfOnPath("x")}); err != nil {
		t.Errorf("Isolate refused SelfOnPath: %v", err)
	}
}
