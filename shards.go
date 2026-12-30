package testkit

import (
	"bytes"
	"context"
	"errors"
	"flag" //nolint:depguard // cli.config.7: go test's own flags, which the testing package registers here and Shards reads and hands on; it defines none
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The variables of Shards. Both are read in the environment the process started in and neither is on
// the kept list, so no test, and no program a test starts, sees one.
const (
	shardsVar     = "TESTKIT_SHARDS"      // how many children run at once, over the caller's n
	shardChildVar = "TESTKIT_SHARD_CHILD" // makes a process a child of Shards, which never splits
)

// What a child of Shards says on its stdout, each on a line of its own: that the names of its tests
// follow, and that its tests returned, with their code after it. The parent prints neither.
const (
	shardNamesLine = "testkit: the names of the tests"
	shardDoneLine  = "testkit: the tests returned "
)

const (
	shardOutput  = 256 << 20 // the most a child may print
	shardPattern = 16 << 10  // the most bytes of names one child is given: a command line on Windows ends at 32 KiB
)

// startNow is the environment the Main in progress started in, and nil when there is none.
var startNow atomic.Pointer[[]string] //nolint:gochecknoglobals // what Main read before it isolated, for Shards, which has no other way to it

// Shards runs m's tests in child processes of this test binary, n at a time, for a package whose tests
// change what a process has one of (its environment, its folder, a global) and so cannot be parallel.
// It is what Main is given in m's place:
//
//	code, err := testkit.Main(testkit.Shards(4, m))
//
// TESTKIT_SHARDS, in the environment the run started in, is used over n; it needs no Keep. An n or a
// TESTKIT_SHARDS that is no whole number of 1 or more fails the run, and so does a Shards not run by Main.
//
// Each child starts in the environment the run started in, so its TestMain runs whole and its Main
// isolates it by itself. It gets the run's own flags and arguments, and a -test.run of the names of its
// tests, about a quarter of an even share, so a slow test holds up few others. A test, an example and a
// fuzz target's seeds run as in one process, but in no order across the children. What a child prints,
// stderr with stdout, is printed whole on stdout once it has ended, so -v and -json read as one run. A
// child that fails fails the run, and its tests are named. So does one that ends with code 0 before its
// tests returned, as by an os.Exit(0) in a test. What a child leaves running is ended with it, as Start says.
//
// The run's -timeout is one deadline for all of it: a child gets what is left, so go test's own report
// names the test that hung, one still running 10 s later is ended, and the tests that no child had
// started by then are named and fail the run. -timeout 0 is no limit. -skip, -count, -short, -parallel
// and the rest hold in each child by itself. With -failfast a child stops at its first failure and no
// child starts after one that failed, but the others already running go on. -shuffle orders the tests
// within each child, all by one seed. go test caches no result of a run that was split.
//
// The tests run in this process, by m.Run alone, where one child would do or the run is of another
// kind: at 1; with fewer than two tests to run; for a -run or a -skip that names subtests, with a
// slash; for -list, -bench, -fuzz, -trace and each profile; for a binary built with -cover, whose
// counts one process writes; and under contain.ContainMounts, as no process its tests start may mount.
// So they do in each process testkit started: a child of Shards, a Rerun's child and OutsideJobs'
// second process. Under contain.Contain the children share one containment, so a test that signals
// every process it may ends them all, and the run is red.
func Shards(n int, m interface{ Run() int }) interface{ Run() int } { return sharded{n: n, m: m} }

// containedVar is the contain module's marker of a run inside its containment (contain's containVar),
// which the environment a run started in holds where contain.Contain came first in Main's options, and
// containedMounts what its value begins with in the tests of a contain.ContainMounts run.
const containedVar, containedMounts = "TESTKIT_CONTAINED", "mounts:"

// sharded is what Shards gives Main.
type sharded struct {
	n int
	m interface{ Run() int }
}

// Run is the code of the tests, run in this process or in children, as Shards says.
func (s sharded) Run() int {
	now := startNow.Load()
	if now == nil {
		return shardsFailed(errors.New("it runs under Main alone, as in testkit.Main(testkit.Shards(4, m))"))
	}
	if !flag.Parsed() {
		flag.Parse() //nolint:revive // deep-exit: m.Run parses them so itself, and Shards reads them before it
	}
	if holdsVar(*now, shardChildVar) {
		return runAsShard(s.m)
	}
	if startedByTestkit(os.Args) {
		return s.m.Run()
	}
	n, err := shardCount(*now, s.n)
	if err != nil {
		return shardsFailed(err)
	}
	picks, ok := shardPicks()
	if n == 1 || !ok || strings.HasPrefix(lookup(*now, containedVar), containedMounts) {
		return s.m.Run()
	}
	r, end, err := newShardRun(*now)
	if err != nil {
		return shardsFailed(err)
	}
	defer end()
	names, err := r.names(picks)
	if err != nil {
		return shardsFailed(fmt.Errorf("listing the tests: %w", err))
	}
	if len(names) < 2 {
		return s.m.Run()
	}
	r.left = shardChunks(names, n)
	return r.run(n)
}

// shardsFailed says why Shards ran no test, and is the run's code.
func shardsFailed(err error) int {
	fmt.Fprintf(os.Stdout, "testkit: Shards ran no test: %v\n%sFAIL\n", err, framing()) //nolint:forbidigo,errcheck // go test reads the run's result from this stream; the code says it too
	return 1
}

// holdsVar is whether environ holds the variable k, with a value or empty.
func holdsVar(environ []string, k string) bool {
	return slices.ContainsFunc(environ, func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return sameName(name, k)
	})
}

// startedByTestkit is whether args are of a process testkit started to run one test: a Rerun's child,
// or OutsideJobs' second process, which a child of its own would put in a job.
func startedByTestkit(args []string) bool {
	if _, rerun := Helper(); rerun {
		return true
	}
	_, second := outsideAsker(args)
	return second
}

// shardCount is how many children run at once: TESTKIT_SHARDS of start where it is there, else n.
func shardCount(start []string, n int) (int, error) {
	if !holdsVar(start, shardsVar) {
		if n < 1 {
			return 0, fmt.Errorf("it was given %d, and takes a whole number of 1 or more", n)
		}
		return n, nil
	}
	given := lookup(start, shardsVar)
	n, err := strconv.Atoi(given)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s is %q, and takes a whole number of 1 or more", shardsVar, given)
	}
	return n, nil
}

// testFlag is the value of go test's flag name, as -test.name holds it.
func testFlag(name string) string {
	if f := flag.Lookup("test." + name); f != nil {
		return f.Value.String()
	}
	return ""
}

// shardPicks is whether the run's flags leave its tests to be split, and which test, by its name, they
// pick. A pattern that does not compile is left to m.Run, which says so.
func shardPicks() (picks func(string) bool, ok bool) {
	for _, name := range []string{"list", "bench", "fuzz", "trace", "coverprofile", "cpuprofile", "memprofile", "blockprofile", "mutexprofile"} {
		if testFlag(name) != "" {
			return nil, false
		}
	}
	run, skip := testFlag("run"), testFlag("skip")
	if testing.CoverMode() != "" || strings.Contains(run+skip, "/") {
		return nil, false
	}
	runs, err := regexp.Compile(run)
	if err != nil {
		return nil, false
	}
	skips, err := regexp.Compile(skip)
	if err != nil {
		return nil, false
	}
	return func(name string) bool {
		return runs.MatchString(name) && (skip == "" || !skips.MatchString(name))
	}, true
}

// runAsShard is Run in a child of Shards: m's tests in this process, and after them the line that says
// they returned. A child asked for its names says where they start, past what TestMain printed.
func runAsShard(m interface{ Run() int }) int {
	out := os.Stdout //nolint:forbidigo // the child's word to its parent, on the stream the parent reads, held before a test can replace it
	if testFlag("list") != "" {
		if _, err := fmt.Fprintf(out, "\n%s\n", shardNamesLine); err != nil {
			return 1
		}
	}
	code := m.Run()
	if _, err := fmt.Fprintf(out, "\n%s%d\n", shardDoneLine, code); err != nil {
		return max(code, 1)
	}
	return code
}

// shardRun is one run split among children: what each is started with, the deadline they share, and
// the names no child has yet.
type shardRun struct {
	ctx         context.Context //nolint:containedctx // the run's own, made and ended by Run
	self        string
	start       []string
	flags, rest []string // the run's arguments, parted where its flags end
	limit       time.Duration
	end         time.Time // when limit is over; not set where limit is 0

	mu   sync.Mutex // over what is below, and stdout
	left [][]string
	red  bool
}

// newShardRun is a run of children in the environment start, with this process's arguments, and what
// ends it. Its deadline starts here.
func newShardRun(start []string) (*shardRun, func(), error) {
	self, err := os.Executable()
	if err != nil {
		return nil, nil, fmt.Errorf("this system names no running test binary: %w", err)
	}
	r := &shardRun{self: self, start: start}
	r.flags, r.rest = shardArgs(os.Args[1:], flag.NArg())
	r.flags = append(r.flags, "-test.testlogfile=") // one file, which go test has this process alone write
	if testFlag("shuffle") == "on" {
		r.flags = append(r.flags, "-test.shuffle="+strconv.FormatInt(time.Now().UnixNano(), 10))
	}
	ctx, cancel := context.WithCancel(context.Background()) //nolint:forbidigo // go.concurrency.1: Main takes no context; the run's -timeout is what ends this one
	r.ctx = ctx
	if d, err := time.ParseDuration(testFlag("timeout")); err == nil && d > 0 {
		r.limit, r.end = d, time.Now().Add(d)
		bounded, stop := context.WithDeadlineCause(ctx, r.end.Add(childGrace), fmt.Errorf("still running %s past the run's -timeout of %s", childGrace, d))
		r.ctx = bounded
		return r, func() { stop(); cancel() }, nil
	}
	return r, cancel, nil
}

// shardArgs parts args, whose last operands are no flags, where a flag can still be added: before the
// first operand, and before the -- that ends the flags.
func shardArgs(args []string, operands int) (flags, rest []string) {
	at := len(args) - operands
	if at > 0 && args[at-1] == "--" {
		at--
	}
	return slices.Clone(args[:at]), args[at:]
}

// child runs this binary as a child with the run's flags and more after them, of which the last of a
// name holds, and is what it printed and why it failed, nil where it ended with code 0.
func (r *shardRun) child(more ...string) (out []byte, err error) {
	var left time.Duration // 0 is no limit, as the run's own is then
	if r.limit > 0 {
		if left = time.Until(r.end); left <= 0 {
			return nil, fmt.Errorf("the run's -timeout of %s was over before it started", r.limit)
		}
	}
	ctx, cancel := context.WithCancelCause(r.ctx)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, r.self, slices.Concat(r.flags, more, []string{"-test.timeout=" + left.String()}, r.rest)...) //nolint:forbidigo,gosec // cli.process.1: testkit imports no runner; G204: this test binary itself, with its own arguments
	cmd.Env = append(slices.Clone(r.start), shardChildVar+"=1")
	cmd.WaitDelay = childGrace
	said := &capped{limit: shardOutput, end: cancel}
	cmd.Stdout, cmd.Stderr = said, said // one writer, so os/exec copies both by one goroutine, in order
	defer lockThread()()                // as rerun: the child's Pdeathsig follows the thread that started it
	t, err := newTree(cmd)
	if err != nil {
		return nil, fmt.Errorf("its tree: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, t.close())
	}
	if err := t.started(cmd.Process); err != nil {
		return nil, errors.Join(fmt.Errorf("its tree: %w", err), t.kill(cmd.Process), t.exited(false), ignoreExit(cmd.Wait()), t.close())
	}
	treeErr := t.exited(true)
	err = cmd.Wait()
	treeErr = errors.Join(treeErr, t.close())
	if ctx.Err() != nil {
		return said.b, fmt.Errorf("it was ended: %w", context.Cause(ctx))
	}
	code, err := exited(cmd, err)
	if err == nil && code != 0 {
		err = fmt.Errorf("exit status %d", code)
	}
	return said.b, errors.Join(err, treeErr)
}

// names is each test, example and fuzz target of the binary that picks takes, once and in the
// package's order, from a child's -test.list. A name both the package and its external tests have is
// one name, since a -test.run of it runs both.
func (r *shardRun) names(picks func(string) bool) ([]string, error) {
	out, err := r.child("-test.list=.")
	printed, _, returned := shardSaid(out)
	_, listed, found := bytes.Cut(printed, []byte("\n"+shardNamesLine+"\n"))
	if err == nil && (!found || !returned) {
		err = errors.New("the child ended before it named them")
	}
	if err != nil {
		return nil, fmt.Errorf("%w\n%s", err, out)
	}
	var names []string
	seen := map[string]bool{}
	for name := range strings.Lines(string(listed)) {
		name = strings.TrimSuffix(name, "\n")
		if name == "" || strings.HasPrefix(name, "Benchmark") || seen[name] || !picks(name) {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, nil
}

// shardChunks parts names, in order, into about four parts for each of n children, so a child that
// drew slow tests does not hold up the rest, and none longer than a command line takes.
func shardChunks(names []string, n int) [][]string {
	size := max(1, (len(names)+4*n-1)/(4*n))
	var all [][]string
	var part []string
	held := 0
	for _, name := range names {
		if len(part) == size || len(part) > 0 && held+len(name) >= shardPattern {
			all, part, held = append(all, part), nil, 0
		}
		part = append(part, name)
		held += len(name) + 1
	}
	return append(all, part)
}

// run runs every part of r.left, n children at a time, and is the run's code.
func (r *shardRun) run(n int) int {
	var wg sync.WaitGroup
	for range min(n, len(r.left)) {
		wg.Go(func() {
			for names := r.next(); names != nil; names = r.next() {
				out, err := r.child("-test.run=^(" + strings.Join(names, "|") + ")$") // Go's own identifiers, which hold nothing a pattern reads
				r.ended(names, out, err)
			}
		})
	}
	wg.Wait()
	verdict, code := "PASS", 0
	if r.red {
		verdict, code = "FAIL", 1
	}
	if _, err := fmt.Fprintf(os.Stdout, "%s%s\n", framing(), verdict); err != nil { //nolint:forbidigo // go test reads the run's result from this stream
		return 1
	}
	return code
}

// next takes the names the next child runs, and is nil when none is to start: none is left, or one
// failed under -failfast.
func (r *shardRun) next() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.left) == 0 || r.red && testFlag("failfast") == "true" {
		return nil
	}
	names := r.left[0]
	r.left = r.left[1:]
	return names
}

// ended prints what the child that ran names printed, whole, and after a red one why it is red and its
// tests. Output that go test could not be given is red too.
func (r *shardRun) ended(names []string, out []byte, err error) {
	printed, code, returned := shardSaid(out)
	switch {
	case err != nil:
	case !returned:
		err = errors.New("it ended with code 0 before its tests returned")
	case code != 0:
		err = fmt.Errorf("its tests returned %d, and it ended with code 0", code)
	}
	if err != nil {
		if len(printed) > 0 && !bytes.HasSuffix(printed, []byte("\n")) {
			printed = append(printed, '\n')
		}
		printed = fmt.Appendf(printed, "testkit: a child of Shards failed: %v; its tests: %s\n", err, strings.Join(names, " "))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, werr := os.Stdout.Write(printed) //nolint:forbidigo // the child's own output, on the stream go test reads
	r.red = r.red || err != nil || werr != nil
}

// shardSaid is what a child printed less its own closing PASS or FAIL, as the parent prints one for
// the whole run, and less the line that says its tests returned; the code on that line; and whether
// the line was there.
func shardSaid(out []byte) (printed []byte, code int, returned bool) {
	at := bytes.LastIndex(out, []byte("\n"+shardDoneLine))
	if at < 0 {
		return slices.Clone(out), 0, false
	}
	line, after, _ := bytes.Cut(out[at+1:], []byte("\n"))
	code, err := strconv.Atoi(string(line[len(shardDoneLine):]))
	before := out[:at]
	last := bytes.LastIndexByte(bytes.TrimSuffix(before, []byte("\n")), '\n') + 1
	if v := strings.TrimPrefix(string(before[last:]), "\x16"); v == "PASS\n" || v == "FAIL\n" {
		before = before[:last]
	}
	return slices.Concat(before, after), code, err == nil
}

// framing is what the testing package puts before a line test2json is to read, under -test.v=test2json.
func framing() string {
	if testFlag("v") == "test2json" {
		return "\x16"
	}
	return ""
}
