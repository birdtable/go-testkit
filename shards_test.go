package testkit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag" //nolint:depguard // cli.config.7: go test's own -failfast, which the testing package registers and a test here sets
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// shardsPackage is the package whose tests these split.
const shardsPackage = "./testdata/shards"

// shardedNames is each test, example and fuzz target of it, in its order.
var shardedNames = []string{ //nolint:gochecknoglobals // the fixture's own names
	"TestSame", "TestA", "TestB", "TestC", "TestTheHelperRunsOnlyWhenRerun", "TestD", "TestE", "FuzzSeeds", "ExampleCovered",
}

// shardsBinary and shardsCoverBinary build it once, in a folder Main's restore removes.
var (
	shardsBinary      = sync.OnceValues(func() (string, error) { return buildShards() })         //nolint:gochecknoglobals // one build for every test of the file
	shardsCoverBinary = sync.OnceValues(func() (string, error) { return buildShards("-cover") }) //nolint:gochecknoglobals // as above
)

func buildShards(flags ...string) (string, error) {
	dir, err := os.MkdirTemp("", "shards")
	if err != nil {
		return "", fmt.Errorf("a folder for the build: %w", err)
	}
	bin := filepath.Join(dir, "shards.test.exe")
	args := slices.Concat([]string{"test", "-c", "-o", bin}, flags, []string{shardsPackage})
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil { //nolint:gosec,noctx // G204: the go on PATH, with literal arguments and a folder made here
		return "", fmt.Errorf("building %s: %w\n%s", shardsPackage, err, out)
	}
	return bin, nil
}

// shardsProcess is a line a process of the fixture logged.
type shardsProcess struct {
	PID, Parent int
	Child       bool
	Args        []string
}

// flag is the value p holds the flag name to, its last, and whether it was given one.
func (p shardsProcess) flag(name string) (v string, ok bool) {
	for _, a := range p.Args {
		if rest, found := strings.CutPrefix(a, "-test."+name+"="); found {
			v, ok = rest, true
		}
	}
	return v, ok
}

// shardsRun is one run of the fixture: its code, its output, and the processes it was, the first first.
type shardsRun struct {
	code      int
	out       string
	processes []shardsProcess
}

// children is each child of Shards that ran tests.
func (r shardsRun) children() []shardsProcess {
	var out []shardsProcess
	for _, p := range r.processes {
		if _, list := p.flag("list"); p.Child && !list {
			out = append(out, p)
		}
	}
	return out
}

// runShards runs argv, the fixture's binary or a go test of it, with env over the tests' own.
func runShards(t *testing.T, env, argv []string) shardsRun {
	t.Helper()
	log := filepath.Join(t.TempDir(), "log")
	cmd := exec.CommandContext(bounded(t), argv[0], argv[1:]...) //nolint:gosec // G204: the fixture's binary, or the go on PATH
	cmd.Env = slices.Concat(os.Environ(), []string{"SHARDS_LOG=" + log}, env)
	out, err := cmd.CombinedOutput()
	if _, ok := errors.AsType[*exec.ExitError](err); err != nil && !ok {
		t.Fatalf("running %q: %v\n%s", argv, err, out)
	}
	r := shardsRun{code: cmd.ProcessState.ExitCode(), out: string(out)}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for line := range bytes.Lines(b) {
		var p shardsProcess
		if err := json.Unmarshal(line, &p); err != nil {
			t.Fatalf("the log's line %q: %v", line, err)
		}
		r.processes = append(r.processes, p)
	}
	return r
}

// shardsOf runs the fixture's binary with args, told to do what do says.
func shardsOf(t *testing.T, do string, args ...string) shardsRun {
	t.Helper()
	bin, err := shardsBinary()
	if err != nil {
		t.Fatal(err)
	}
	return runShards(t, []string{"SHARDS_DO=" + do}, append([]string{bin}, args...))
}

// ranIn is each process that ran the test name, by the line the test logs, one entry a run.
func (r shardsRun) ranIn(name string) []string {
	var pids []string
	for _, m := range regexp.MustCompile(`ran (\S+) in (\d+),`).FindAllStringSubmatch(r.out, -1) {
		if m[1] == name {
			pids = append(pids, m[2])
		}
	}
	return pids
}

// TestShardsRunsEachTestOnceInChildrenAndReadsAsOneRun: every test of the package runs once, a name its
// own and its external tests share once in each, an example and a fuzz target's seed too, in more than
// one process and none in the parent, and the output holds one PASS and nothing of what a child tells
// its parent. go test -json gives each an end event and the package one pass.
//
// What it costs when this fails: a test is lost from the split and its package still passes, or runs
// twice, or a tool that reads the run reads another.
func TestShardsRunsEachTestOnceInChildrenAndReadsAsOneRun(t *testing.T) {
	t.Parallel()
	r := shardsOf(t, "", "-test.v")
	if r.code != 0 {
		t.Fatalf("code %d, want 0\n%s", r.code, r.out)
	}
	pids := map[string]bool{}
	for _, name := range shardedNames {
		want := 1
		if name == "TestSame" {
			want = 2
		}
		if n := strings.Count(r.out, "--- PASS: "+name+" ("); n != want {
			t.Errorf("%s passed %d times, want %d", name, n, want)
		}
		for _, pid := range r.ranIn(name) {
			pids[pid] = true
		}
	}
	if len(pids) < 2 || pids[fmt.Sprint(r.processes[0].PID)] {
		t.Errorf("the tests ran in the processes %v, want more than one and not the parent, %d", pids, r.processes[0].PID)
	}
	if n := len(regexp.MustCompile(`(?m)^PASS$`).FindAllString(r.out, -1)); n != 1 || strings.Contains(r.out, shardDoneLine) || strings.Contains(r.out, shardNamesLine) {
		t.Errorf("%d PASS lines, want 1, and none of a child's words to its parent", n)
	}
	if t.Failed() {
		t.Log(r.out)
	}

	j := runShards(t, nil, []string{"go", "test", "-count=1", "-json", shardsPackage})
	ended := map[string]int{}
	lines := bufio.NewScanner(strings.NewReader(j.out))
	for lines.Scan() {
		var e struct{ Action, Test string }
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			t.Fatalf("the line %q: %v", lines.Text(), err)
		}
		if e.Action == "pass" {
			ended[e.Test]++
		}
	}
	for _, name := range append([]string{""}, shardedNames...) {
		if ended[name] == 0 {
			t.Errorf("under -json %q has no pass, of %v", name, ended)
		}
	}
	if ended[""] != 1 || j.code != 0 {
		t.Errorf("under -json the package passed %d times with code %d, want once and 0\n%s", ended[""], j.code, j.out)
	}
}

// TestShardsFailsTheRunAndNamesTheTestsOfARedChild: a test that fails in a child fails the run and is
// named after the child's output, also where the child's TestMain drops the code its tests returned.
//
// What it costs when this fails: a failing test passes, or nobody can tell which it was.
func TestShardsFailsTheRunAndNamesTheTestsOfARedChild(t *testing.T) {
	t.Parallel()
	red := shardsOf(t, "fail")
	if red.code != 1 || !strings.Contains(red.out, "--- FAIL: TestC") || !strings.Contains(red.out, "a child of Shards failed: exit status 1; its tests: TestC\n") || !strings.HasSuffix(red.out, "\nFAIL\n") {
		t.Errorf("code %d, want 1, TestC's failure, its name after it and FAIL last\n%s", red.code, red.out)
	}
	if swallowed := shardsOf(t, "swallow"); !strings.Contains(swallowed.out, "its tests returned 1, and it ended with code 0; its tests: TestC\n") || !strings.HasSuffix(swallowed.out, "\nFAIL\n") {
		t.Errorf("a child whose TestMain drops the code is not red\n%s", swallowed.out)
	}
}

// TestShardsFailsAChildThatEndsBeforeItsTestsReturned: a test that ends its child with code 0 fails the
// run, which names it.
//
// What it costs when this fails: a code path that calls os.Exit(0) ends the tests after it unrun, and
// the run passes.
func TestShardsFailsAChildThatEndsBeforeItsTestsReturned(t *testing.T) {
	t.Parallel()
	r := shardsOf(t, "exit")
	if r.code != 1 || !strings.Contains(r.out, "it ended with code 0 before its tests returned; its tests: TestC\n") {
		t.Errorf("code %d, want 1 and TestC named\n%s", r.code, r.out)
	}
}

// TestShardsStaysInOneProcess: with TESTKIT_SHARDS at 1, fewer than two tests to run, a -run or a -skip
// with a slash, -list, -bench, -fuzz, a trace, each profile, a binary built with -cover, with no
// profile asked for, and contain's marker of a ContainMounts run, no child of Shards runs a test. One is started at all only to list the tests, where
// how many there are decides it.
//
// What it costs when this fails: a profile or a coverage figure is of one child, or of none, and reads
// as the run's; and under ContainMounts each test that mounts skips in its child, and the run is green.
func TestShardsStaysInOneProcess(t *testing.T) {
	t.Parallel()
	covered, err := shardsCoverBinary()
	if err != nil {
		t.Fatal(err)
	}
	plain, err := shardsBinary()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, tc := range map[string]struct {
		bin, env string
		args     []string
		lists    int
	}{
		"at 1":              {env: shardsVar + "=1"},
		"one test":          {args: []string{"-test.run=^TestA$"}, lists: 1},
		"no test":           {args: []string{"-test.run=^TestNone$"}, lists: 1},
		"all but one":       {args: []string{"-test.run=^Test[AB]$", "-test.skip=B"}, lists: 1},
		"a subtest":         {args: []string{"-test.run=Test/sub"}},
		"a skipped subtest": {args: []string{"-test.skip=TestD/sub"}},
		"list":              {args: []string{"-test.list=."}},
		"bench":             {args: []string{"-test.bench=.", "-test.benchtime=1x"}},
		"fuzz":              {args: []string{"-test.fuzz=FuzzSeeds", "-test.fuzztime=1x", "-test.fuzzcachedir=" + dir}},
		"trace":             {args: []string{"-test.trace=" + filepath.Join(dir, "trace")}},
		"cpuprofile":        {args: []string{"-test.cpuprofile=" + filepath.Join(dir, "cpu")}},
		"memprofile":        {args: []string{"-test.memprofile=" + filepath.Join(dir, "mem")}},
		"blockprofile":      {args: []string{"-test.blockprofile=" + filepath.Join(dir, "block")}},
		"mutexprofile":      {args: []string{"-test.mutexprofile=" + filepath.Join(dir, "mutex")}},
		"mounts":            {env: "TESTKIT_CONTAINED=mounts:pid:[1]"},
		"cover":             {bin: covered},
		"coverprofile":      {bin: covered, args: []string{"-test.coverprofile=" + filepath.Join(dir, "cover")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bin := plain
			if tc.bin != "" {
				bin = tc.bin
			}
			r := runShards(t, []string{tc.env}, append([]string{bin}, tc.args...))
			started := 0
			for _, p := range r.processes {
				if p.Child {
					started++
				}
			}
			if n := len(r.children()); r.code != 0 || n != 0 || started != tc.lists {
				t.Errorf("code %d, %d children and %d of them ran tests, want 0, %d and none\n%s", r.code, started, n, tc.lists, r.out)
			}
		})
	}
}

// TestTheWordShardsReadsForContainMountsIsContains: the marker and the word that keep a ContainMounts
// run in one process are those contain/contain.go declares.
//
// What it costs when this fails: Shards splits such a run, and each test that mounts skips in its child,
// green.
func TestTheWordShardsReadsForContainMountsIsContains(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("contain/contain.go")
	if err != nil {
		t.Fatal(err)
	}
	word, _ := strings.CutSuffix(containedMounts, ":")
	for _, want := range []string{"const containVar = " + strconv.Quote(containedVar), "\tpartMounts = " + strconv.Quote(word) + " "} {
		if !strings.Contains(string(b), want) {
			t.Errorf("contain/contain.go does not hold %q, which Shards reads", want)
		}
	}
}

// TestShardsNeverSplitsInARerunsChild: a child of Rerun that a test of a split run starts runs its one
// test itself, and starts no child of Shards, not one that lists the tests either.
//
// What it costs when this fails: a helper started in a sandbox, or to be killed, starts the package's
// test binary again inside it.
func TestShardsNeverSplitsInARerunsChild(t *testing.T) {
	t.Parallel()
	r := shardsOf(t, "rerun")
	if r.code != 0 {
		t.Fatalf("code %d, want 0\n%s", r.code, r.out)
	}
	reruns := 0
	for _, p := range r.processes {
		if run, _ := p.flag("run"); run != helperRun {
			continue
		}
		reruns++
		if p.Child {
			t.Error("the Rerun's child has the mark of a child of Shards")
		}
		for _, c := range r.processes {
			if c.Parent == p.PID {
				t.Errorf("the Rerun's child started %q", c.Args)
			}
		}
	}
	if reruns != 1 {
		t.Errorf("%d children of Rerun, want 1", reruns)
	}
}

// TestOutsideJobsSecondProcessIsToldFromARunByItsArguments: a process with OutsideJobs' second process's
// arguments is one testkit started, which Shards never splits, and one with a run's is not.
//
// What it costs when this fails: the second process, which must be in no Job Object, starts children
// that are in one.
func TestOutsideJobsSecondProcessIsToldFromARunByItsArguments(t *testing.T) {
	t.Parallel()
	if !startedByTestkit([]string{"x.test", "-test.run=^TestA$", outsideSecondWord, "S-1-5-18"}) {
		t.Error("OutsideJobs' second process is read as a run of its own")
	}
	for _, args := range [][]string{{"x.test"}, {"x.test", "-test.run=^TestA$", "-test.v"}, {"x.test", outsideSecondWord}} {
		if startedByTestkit(args) {
			t.Errorf("%q is read as a process testkit started", args)
		}
	}
}

// TestShardsFailsTheRunForACountItCannotRead: a TESTKIT_SHARDS that is no whole number of 1 or more, an
// empty one too, fails the run, which says so and runs no test; a caller's n below 1 is refused as well,
// and TESTKIT_SHARDS is used over it.
//
// What it costs when this fails: a mistyped setting is read as the default, and nobody learns that it
// did nothing.
func TestShardsFailsTheRunForACountItCannotRead(t *testing.T) {
	t.Parallel()
	bin, err := shardsBinary()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", "0", "-1", "1.5", "four", "99999999999999999999"} {
		r := runShards(t, []string{shardsVar + "=" + v}, []string{bin, "-test.v"})
		if r.code != 1 || len(r.processes) != 1 || !strings.Contains(r.out, fmt.Sprintf("TESTKIT_SHARDS is %q", v)) || strings.Contains(r.out, "=== RUN") {
			t.Errorf("%q: code %d in %d processes, want 1, one process, no test and the value named\n%s", v, r.code, len(r.processes), r.out)
		}
	}
	if n, err := shardCount(nil, 0); err == nil {
		t.Errorf("a caller's 0 gave %d, want an error", n)
	}
	if n, err := shardCount([]string{shardsVar + "=3"}, 0); n != 3 || err != nil {
		t.Errorf("TESTKIT_SHARDS=3 gave %d, %v, want 3", n, err)
	}
}

// TestShardsOutsideMainFailsTheRun: a Shards run by a TestMain itself fails the run and runs no test.
//
// What it costs when this fails: each child's mark reaches the programs its tests start, so a test
// binary among them takes itself for a child.
func TestShardsOutsideMainFailsTheRun(t *testing.T) {
	t.Parallel()
	r := shardsOf(t, "no main", "-test.v")
	if r.code != 1 || len(r.processes) != 1 || !strings.Contains(r.out, "it runs under Main alone") || strings.Contains(r.out, "=== RUN") {
		t.Errorf("code %d in %d processes, want 1, one process, no test and the reason\n%s", r.code, len(r.processes), r.out)
	}
}

// TestShardsHoldsTheWholeRunToOneTimeout: each child is given less than the run's -timeout, no limit
// under -timeout 0, and a test that hangs ends the run red by go test's own report, with its name, and
// the tests no child had started by then named too.
//
// What it costs when this fails: a run asked to end in ten minutes takes ten for each child, and a test
// that hangs ends with the run killed and nothing to say which it was.
func TestShardsHoldsTheWholeRunToOneTimeout(t *testing.T) {
	t.Parallel()
	const limit = 10 * time.Minute
	r := shardsOf(t, "", "-test.timeout="+limit.String())
	for _, p := range r.children() {
		v, _ := p.flag("timeout")
		if d, err := time.ParseDuration(v); err != nil || d <= 0 || d >= limit {
			t.Errorf("a child was given -test.timeout=%s, want what was left of %s", v, limit)
		}
	}
	free := shardsOf(t, "", "-test.timeout=0")
	for _, p := range free.children() {
		if v, _ := p.flag("timeout"); v != "0s" {
			t.Errorf("under -timeout 0 a child was given -test.timeout=%s, want 0s", v)
		}
	}
	if len(r.children()) == 0 || len(free.children()) == 0 {
		t.Fatalf("%d and %d children, want some", len(r.children()), len(free.children()))
	}

	bin, err := shardsBinary()
	if err != nil {
		t.Fatal(err)
	}
	hung := runShards(t, []string{"SHARDS_DO=hang"}, []string{bin, "-test.timeout=15s", "-test.run=^TestC$|^TestD$"})
	if hung.code != 1 || !strings.Contains(hung.out, "panic: test timed out after") || !strings.Contains(hung.out, "a child of Shards failed: exit status 2; its tests: TestC\n") {
		t.Errorf("code %d, want 1, go test's timeout and TestC named\n%s", hung.code, hung.out)
	}
	late := &shardRun{ctx: t.Context(), limit: time.Second, end: time.Now().Add(-time.Second)}
	if out, err := late.child("-test.run=^$"); err == nil || out != nil || !strings.Contains(err.Error(), "was over before it started") {
		t.Errorf("a child after the deadline: %q, %v, want none started and an error", out, err)
	}
}

// TestShardsEndsAChildThatHangsAfterItsTests: a child whose tests passed and whose TestMain then hangs,
// where go test's own timeout has stopped, is ended 10 s past the run's -timeout, and the run is red
// with that child's tests named.
//
// What it costs when this fails: a cleanup that hangs holds the run until something outside kills it,
// and nothing says which tests it was.
func TestShardsEndsAChildThatHangsAfterItsTests(t *testing.T) {
	t.Parallel()
	r := shardsOf(t, "linger", "-test.v", "-test.timeout=15s", "-test.run=^TestC$|^TestD$")
	if r.code != 1 || strings.Contains(r.out, "panic: test timed out") {
		t.Errorf("code %d, want 1 with no timeout of go test's own\n%s", r.code, r.out)
	}
	for _, name := range []string{"TestC", "TestD"} {
		why := "a child of Shards failed: it was ended: still running 10s past the run's -timeout of 15s; its tests: " + name + "\n"
		if !strings.Contains(r.out, "--- PASS: "+name+" ") || !strings.Contains(r.out, why) {
			t.Errorf("%s did not pass in a child that was then ended and named\n%s", name, r.out)
		}
	}
}

// TestShardsHandsTheRunsFlagsToItsChildren: -skip, -count and -short hold in the children, -shuffle on
// gives them all one seed, no child writes go test's log file, and a flag of the caller's and the
// arguments after -- reach each child behind which its own -test.run still holds.
//
// What it costs when this fails: a run asked to skip a test, or to repeat one, does not, and passes.
func TestShardsHandsTheRunsFlagsToItsChildren(t *testing.T) {
	t.Parallel()
	testlog := filepath.Join(t.TempDir(), "testlog")
	r := shardsOf(t, "", "-test.v", "-test.skip=^TestB$", "-test.count=2", "-test.short", "-test.shuffle=on", "-test.testlogfile="+testlog, "--", "an", "operand")
	if r.code != 0 || len(r.ranIn("TestA")) != 2 || len(r.ranIn("TestB")) != 0 || strings.Contains(r.out, "short false") {
		t.Errorf("code %d, TestA %d times, TestB %d, want 0, 2 and none, each under -short\n%s", r.code, len(r.ranIn("TestA")), len(r.ranIn("TestB")), r.out)
	}
	seeds := map[string]bool{}
	for _, p := range r.children() {
		seed, _ := p.flag("shuffle")
		seeds[seed] = true
		if log, _ := p.flag("testlogfile"); log != "" {
			t.Errorf("a child was given the log file %q, want none", log)
		}
		if n := len(p.Args); n < 3 || !slices.Equal(p.Args[n-3:], []string{"--", "an", "operand"}) {
			t.Errorf("a child was given %q, want the run's operands last", p.Args)
		}
	}
	if len(seeds) != 1 || seeds["on"] || seeds[""] {
		t.Errorf("the children's seeds are %v, want one number", seeds)
	}
}

// TestShardsStartsNoChildAfterARedOneUnderFailfast: with a red child behind it a run gives out the names
// that are left without -failfast, and none under it.
//
// What it costs when this fails: a run asked to stop at the first failure runs every test.
func TestShardsStartsNoChildAfterARedOneUnderFailfast(t *testing.T) { //nolint:paralleltest // serial: -failfast is a flag of this process, which it puts back
	r := &shardRun{red: true, left: [][]string{{"TestA"}, {"TestB"}}}
	before := testFlag("failfast")
	set := func(v string) {
		if err := flag.Set("test.failfast", v); err != nil {
			t.Fatal(err)
		}
	}
	defer set(before)
	set("false")
	if names := r.next(); !slices.Equal(names, []string{"TestA"}) {
		t.Errorf("without -failfast the next names are %v, want TestA", names)
	}
	set("true")
	if names := r.next(); names != nil {
		t.Errorf("under -failfast the next names are %v, want none", names)
	}
}

// TestShardChunksHoldEachNameOnceAndFitACommandLine: the parts hold every name once, in order, about
// four for each child, and none is past what a command line on Windows takes, however long the names.
//
// What it costs when this fails: a test is in no part and never runs, or a large package's child cannot
// be started on Windows.
func TestShardChunksHoldEachNameOnceAndFitACommandLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ names, long, n, most int }{{2, 0, 4, 2}, {9, 0, 4, 9}, {100, 0, 4, 16}, {4000, 100, 2, 4000}} {
		names := make([]string, tc.names)
		for i := range names {
			names[i] = fmt.Sprintf("Test%d%s", i, strings.Repeat("x", tc.long))
		}
		parts := shardChunks(names, tc.n)
		if !slices.Equal(slices.Concat(parts...), names) || len(parts) > tc.most {
			t.Errorf("%d names for %d children: %d parts, want every name once and at most %d parts", tc.names, tc.n, len(parts), tc.most)
		}
		for _, part := range parts {
			if n := len(strings.Join(part, "|")); n == 0 || n > shardPattern {
				t.Errorf("%d names for %d children: a part of %d bytes, want 1 to %d", tc.names, tc.n, n, shardPattern)
			}
		}
	}
}
