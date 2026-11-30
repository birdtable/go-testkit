package fake

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec" //nolint:depguard // the rows start a child test binary and a stand-in by their paths, as a product's test does
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// placeAndWait is the first argument by which a child of TestAStandInEndsWithinTwoSecondsOfItsKilledTestProcess
// places a Spin stand-in and waits to be killed.
const placeAndWait = "place-a-spin-and-wait"

// startedLine is what that child writes, with the stand-in's process id, once the stand-in is started.
const startedLine = "started "

// spinning is what that stand-in writes once its watch is set, before it spins.
const spinning = "spinning"

// A Spin stand-in placed and started by a test binary ends within 2 seconds of that binary's kill, on
// every system: SIGKILL on Unix, TerminateProcess on Windows, so no cleanup of the binary's runs. It
// ends with the line that says its test process ended. The row waits on the stand-in's own end: the
// pipe it holds as stdout reads to its end once the stand-in, its last writer, is gone.
//
// What it costs when this fails: a test binary killed by a -timeout or by its runner leaves a stand-in
// spinning a core, or sleeping, for as long as the machine stays up.
func TestAStandInEndsWithinTwoSecondsOfItsKilledTestProcess(t *testing.T) {
	if dir, child := placeIn(); child {
		placeASpinAndWait(t, dir)
		return
	}
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	//nolint:gosec,noctx // G204: this test binary itself with literal arguments; the row kills it itself
	cmd := exec.Command(self, "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.timeout="+(2*childLimit).String(),
		"--", placeAndWait, t.TempDir())
	cmd.Stdout, cmd.Stderr = w, w
	err = cmd.Start()
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		for sc := bufio.NewScanner(r); sc.Scan(); {
			lines <- sc.Text()
		}
	}()
	pid, said := placed(t, cmd, lines)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	bound := time.After(2 * time.Second)
	_ = cmd.Wait() // a killed child's error is its kill
	for open := true; open; {
		var l string
		select {
		case l, open = <-lines:
			if open {
				said = append(said, l)
			}
		case <-bound:
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill() // the stand-in this row started, which the row ends as it fails
			}
			t.Fatalf("the stand-in %d ran on 2 s after its test process %d was killed; the two said %q", pid, cmd.Process.Pid, said)
		}
	}
	end := fmt.Sprintf("%s the test process %d that placed it ended", ended, cmd.Process.Pid)
	if !slices.Contains(said, end) {
		t.Errorf("the two said %q; want a line %q", said, end)
	}
}

// placed reads lines until the child cmd has said which stand-in it started and that stand-in has said
// it spins, and is the stand-in's process id and every line read. A child that ends first, or takes past
// childLimit, fails t.
func placed(t *testing.T, cmd *exec.Cmd, lines <-chan string) (int, []string) {
	t.Helper()
	limit := time.After(childLimit)
	var said []string
	pid, spins := 0, false
	for pid == 0 || !spins {
		select {
		case l, open := <-lines:
			if !open {
				err := cmd.Wait()
				t.Fatalf("the child ended (%v) before its stand-in spun; it said %q", err, said)
			}
			said = append(said, l)
			spins = spins || l == spinning
			if p, found := strings.CutPrefix(l, startedLine); found {
				var err error
				if pid, err = strconv.Atoi(p); err != nil {
					t.Fatal(err)
				}
			}
		case <-limit:
			_ = cmd.Process.Kill() // the child this row started, which the row ends as it fails
			_ = cmd.Wait()
			t.Fatalf("the child's stand-in did not spin within %s; it said %q", childLimit, said)
		}
	}
	return pid, said
}

// placeIn is the folder a child of the row places its stand-in in, and whether this test binary is
// that child: started with "--", placeAndWait and the folder as its last arguments.
func placeIn() (string, bool) {
	i := slices.Index(os.Args, "--")
	if i < 0 || len(os.Args) != i+3 || os.Args[i+1] != placeAndWait {
		return "", false
	}
	return os.Args[i+2], true
}

// placeASpinAndWait is the child's side: it places a stand-in in dir that says it spins and spins,
// starts it with this binary's stdout as its stdout and stderr, says its process id, and waits for its
// kill, or childLimit.
func placeASpinAndWait(t *testing.T, dir string) {
	t.Helper()
	path := Program(t, dir, "spin", Out(spinning+"\n"), Spin())
	cmd := exec.Command(path) //nolint:gosec,noctx // G204: the stand-in this child placed; its parent kills the child to end it
	// The pipe the row reads is this binary's stdout, and the stand-in holds it too, so the row reads
	// its end once the stand-in is gone.
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stdout //nolint:forbidigo // cli.errors.3: the pipe this child was given, handed on
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Println(startedLine + strconv.Itoa(cmd.Process.Pid)) //nolint:forbidigo // the child's word to its parent, on the pipe it reads
	<-time.After(childLimit)
	t.Errorf("the child was not killed within %s", childLimit)
}

// A Sleep(1h) stand-in placed Within 3 seconds ends at 3 seconds, with code 125 and the one line on
// stderr that starts "fake: ended:", and does no later step.
//
// What it costs when this fails: a stand-in whose test process cannot be watched, or whose process id
// a later process took, runs on past its test, and a test reads its limit as the step's own exit.
func TestAStandInEndsAtItsLimitWith125AndALineThatSaysSo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := Within(3*time.Second).Program(t, dir, "sleep", Sleep(time.Hour), Out("not reached\n"))
	r := start(t, path, dir, "", nil)
	if r.code != failed || r.stdout != "" || !strings.HasPrefix(r.stderr, ended+" its limit passed at ") || strings.Count(r.stderr, "\n") != 1 {
		t.Errorf("code %d, stdout %q, stderr %q; want code %d, no output and one line that starts %q", r.code, r.stdout, r.stderr, failed, ended)
	}
	if r.took < 3*time.Second || r.took > childLimit/2 {
		t.Errorf("it ended after %s; want 3 s and not far past", r.took)
	}
}

// A run ends at its limit after it started, or at its test's deadline where that is sooner, one already
// passed among them.
//
// What it costs when this fails: a stand-in outlives the -timeout of the test that placed it, or ends
// before its limit under a test with no deadline.
func TestARunEndsAtItsLimitOrItsTestsDeadlineWhicheverIsSooner(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_000_000, 0)
	limit := time.Minute
	for _, c := range []struct {
		name     string
		deadline time.Time
		want     time.Time
	}{
		{name: "no deadline", want: start.Add(limit)},
		{name: "a deadline sooner", deadline: start.Add(time.Second), want: start.Add(time.Second)},
		{name: "a deadline later", deadline: start.Add(time.Hour), want: start.Add(limit)},
		{name: "a deadline passed", deadline: start.Add(-time.Hour), want: start.Add(-time.Hour)},
	} {
		f := file{Parent: 1, Limit: int64(limit)}
		if !c.deadline.IsZero() {
			f.Deadline = c.deadline.UnixNano()
		}
		if got := ends(f, start); !got.Equal(c.want) {
			t.Errorf("%s: ends at %s; want %s", c.name, got, c.want)
		}
	}
}

// Program records in the steps file this process as the test process, its pid namespace, the test's
// deadline and a limit of 10 minutes, or Within's; Within keeps a From's package; and Within of 0 or
// less is refused and places nothing.
//
// What it costs when this fails: a stand-in watches a process that is not its test's, outlives the
// test's deadline, or runs with no limit.
func TestProgramRecordsTheTestProcessItsDeadlineAndItsLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	deadline, _ := t.Deadline()
	for _, c := range []struct {
		name  string
		place func() string
		limit time.Duration
	}{
		{name: "Program", place: func() string { return Program(t, dir, "default", Out("x")) }, limit: defaultLimit},
		{name: "Within", place: func() string { return Within(time.Second).Program(t, dir, "within", Out("x")) }, limit: time.Second},
	} {
		f := readSteps(t, stepsFile(c.place()))
		if f.Parent != os.Getpid() || f.Namespace != namespace() || f.Limit != int64(c.limit) || f.Deadline != unixNano(deadline) {
			t.Errorf("%s: wrote %+v; want the test process %d, the namespace %q, the limit %s and the deadline %s",
				c.name, f, os.Getpid(), namespace(), c.limit, deadline)
		}
	}
	if b := From("example.com/tool").Within(time.Second); b.pkg != "example.com/tool" || b.limit != time.Second {
		t.Errorf("From's Within is %+v; want its package and the limit", b)
	}
	before := names(t, dir)
	for _, d := range []time.Duration{0, -time.Second} {
		r := &refusing{TB: t}
		if path := Within(d).Program(r, dir, "refused", Out("x")); path != "" || !strings.Contains(r.refused, "refused a Within of "+d.String()) {
			t.Errorf("Within(%s): placed %q, refused %q; want nothing placed and its refusal", d, path, r.refused)
		}
	}
	if after := names(t, dir); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Errorf("a refused Within placed something: %q, was %q", after, before)
	}
}

// readSteps is the steps file at path, which must be one.
func readSteps(t *testing.T, path string) file {
	t.Helper()
	var f file
	if err := json.Unmarshal([]byte(read(t, path)), &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// unixNano is when in Unix nanoseconds, and 0 for the zero time, as a steps file holds no deadline.
func unixNano(when time.Time) int64 {
	if when.IsZero() {
		return 0
	}
	return when.UnixNano()
}
