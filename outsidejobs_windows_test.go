package testkit

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall" //nolint:depguard // arch.ports.24: the pipes' and the jobs' calls, as the code under test names them
	"testing"
	"time"
)

// onHostedRunner is whether a GitHub-hosted runner started this process, read from the environment
// before TestMain, and so before Main drops the variables: what the rows below expect comes from it
// and never from OutsideJobs' own answer.
var onHostedRunner = os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" //nolint:gochecknoglobals // read once, before Main drops them

// inSecond is whether this process is one OutsideJobs, or a row in its place, started as the second.
func inSecond() bool {
	n := len(os.Args)
	return n > 2 && os.Args[n-2] == outsideSecondWord
}

// asking is a test as OutsideJobs asks it: its name and its deadline, where it has one.
type asking struct {
	testing.TB
	name     string
	deadline time.Time
}

func (a asking) Name() string                { return a.name }
func (a asking) Deadline() (time.Time, bool) { return a.deadline, !a.deadline.IsZero() }

// outsideBound is the deadline of a test here that has WMI start the helper: that start took under a
// second alone on a hosted runner and up to 7 s beside a whole run, and a loaded runner may take longer.
const outsideBound = 5 * time.Minute

// outsideRecorded is OutsideJobs asked by t, with t's name and a deadline outsideBound on, on a recorder.
func outsideRecorded(t *testing.T) (on bool, r *recorder) {
	t.Helper()
	by := time.Now().Add(outsideBound)
	r = record(t, func(tb testing.TB) {
		tb.Helper()
		on = OutsideJobs(asking{tb, t.Name(), by})
	})
	return on, r
}

// On a GitHub-hosted runner OutsideJobs has the test go on in a process no job holds, and a child that
// process starts broken away is in none either; the test that asked passes. On any other machine
// OutsideJobs fails the test and starts nothing. Which of the two is expected comes from the
// environment the process started in.
//
// What it costs when this fails: a test of what code does in no job runs inside the runner's, passes
// there, and says nothing of the case it was written for; or a process outside every job is left on a
// developer's machine.
func TestOutsideJobsGoesOnInAProcessNoJobHolds(t *testing.T) {
	t.Parallel()
	if !onHostedRunner && !inSecond() {
		on, r := outsideRecorded(t)
		if on || r.skipped != "" || !strings.Contains(r.failed, "not a GitHub-hosted runner") || !strings.Contains(r.failed, "nothing was started") {
			t.Errorf("OutsideJobs off a hosted runner: went on %v, skipped %q, failed %q; want it refused, and nothing started", on, r.skipped, r.failed)
		}
		return
	}
	if !OutsideJobs(t) {
		if inSecond() {
			t.Error("OutsideJobs did not go on in the second process")
		}
		return
	}
	if !inSecond() {
		t.Fatal("OutsideJobs went on in the process that asked")
	}
	if held, err := jobHolds(startSuspended(t, 0x01000000)); err != nil || held { // CREATE_BREAKAWAY_FROM_JOB
		t.Errorf("a child started broken away: held by a job %v, %v; want it in none", held, err)
	}
}

// startSuspended starts this test binary suspended, with flags too, and gives a handle that may ask
// about it. It never runs, and is killed when t ends, by the cleanup alone: t.Context() ends just before
// the cleanups run, so a child started with it is killed by exec too, and Windows refuses the later kill.
func startSuspended(t *testing.T, flags uint32) syscall.Handle {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(context.WithoutCancel(t.Context()), self, "-test.run=^$") //nolint:gosec // G204: this test binary, which never runs
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createSuspended | flags}
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting a suspended child: %v", err)
	}
	t.Cleanup(func() {
		if err := errors.Join(cmd.Process.Kill(), ignoreExit(cmd.Wait())); err != nil {
			t.Errorf("ending the suspended child: %v", err)
		}
	})
	const queryLimited = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION
	h, err := syscall.OpenProcess(queryLimited, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatalf("opening the suspended child: %v", err)
	}
	t.Cleanup(func() { _ = syscall.CloseHandle(h) })
	return h
}

// A second process whose test returns before OutsideJobs fails the test that asked, by Main's word and
// not the test's: the test there passed, and proved nothing. Off a hosted runner nothing is started, and
// the test that asked fails all the same.
//
// What it costs when this fails: a test with an early return above OutsideJobs is green for good, and
// never once ran outside a job.
func TestATestThatReturnsBeforeOutsideJobsFailsTheOneThatAsked(t *testing.T) {
	t.Parallel()
	if inSecond() {
		return
	}
	want := "it did not go on past OutsideJobs"
	if !onHostedRunner {
		want = "nothing was started"
	}
	if on, r := outsideRecorded(t); on || !strings.Contains(r.failed, want) {
		t.Errorf("went on %v, failed %q; want a failure that holds %q", on, r.failed, want)
	}
}

// Main's word on the second process: with code 0 it fails the run unless a test passed by OutsideJobs;
// a code that is not 0 stands as it is, and a process that is no second has nothing to answer for.
//
// What it costs when this fails: a second process in which no test ran ends with 0, which the test that
// asked reads as passed; or every package's own run fails.
func TestASecondProcessWithNoTestPassedOutsideFailsItsRun(t *testing.T) {
	t.Parallel()
	second := []string{"x.test", "-test.v", outsideSecondWord, "01"}
	passed := outsideRunOf(nil, second)
	passed.passed.Store(true)
	for name, tc := range map[string]struct {
		r    *outsideRun
		code int
		red  bool
	}{
		"none passed":           {outsideRunOf(nil, second), 0, true},
		"one passed":            {passed, 0, false},
		"a code of its own":     {outsideRunOf(nil, second), 1, false},
		"no second":             {outsideRunOf(nil, []string{"x.test", "-test.v"}), 0, false},
		"the word with no mark": {outsideRunOf(nil, []string{"x.test", outsideSecondWord}), 0, false},
	} {
		if err := tc.r.ended(tc.code); (err != nil) != tc.red {
			t.Errorf("%s: %v; want an error %v", name, err, tc.red)
		}
	}
}

// OutsideJobs starts nothing, and fails its test with the reason, where either of the runner's two
// variables is unset or holds another value, in a subtest, in a test with no deadline and with no Main.
// With none of these it asks once, passes on code 0 alone, and never goes on in the process that asked.
//
// What it costs when this fails: a process outside every job, which nothing ends with the run, is left
// on a developer's machine or a self-hosted runner; or a test that failed outside a job reads as passed.
func TestOutsideJobsStartsNothingWhereItIsRefused(t *testing.T) {
	t.Parallel()
	const actions, hosted = "GITHUB_ACTIONS=true", "RUNNER_ENVIRONMENT=github-hosted"
	by, _ := bounded(t).Deadline()
	run := func(start ...string) *outsideRun { return outsideRunOf(start, []string{"x.test"}) }
	for name, tc := range map[string]struct {
		r     *outsideRun
		test  string
		by    time.Time
		code  uint32
		err   error
		asked int
		want  string // what the failure holds, and "" for none
	}{
		"no variable":            {r: run(), test: "TestA", by: by, want: "not a GitHub-hosted runner"},
		"no GITHUB_ACTIONS":      {r: run(hosted), test: "TestA", by: by, want: "not a GitHub-hosted runner"},
		"another GITHUB_ACTIONS": {r: run("GITHUB_ACTIONS=1", hosted), test: "TestA", by: by, want: "not a GitHub-hosted runner"},
		"no RUNNER_ENVIRONMENT":  {r: run(actions), test: "TestA", by: by, want: "not a GitHub-hosted runner"},
		"a self-hosted runner":   {r: run(actions, "RUNNER_ENVIRONMENT=self-hosted"), test: "TestA", by: by, want: "not a GitHub-hosted runner"},
		"a subtest":              {r: run(actions, hosted), test: "TestA/b", by: by, want: "a subtest"},
		"no deadline":            {r: run(actions, hosted), test: "TestA", want: "no deadline"},
		"no Main":                {test: "TestA", by: by, want: "needs a TestMain"},
		"asked, code 0":          {r: run(actions, hosted), test: "TestA", by: by, asked: 1},
		"asked, code 3":          {r: run(actions, hosted), test: "TestA", by: by, code: 3, asked: 1, want: "ended with code 3"},
		"asked, an error":        {r: run(actions, hosted), test: "TestA", by: by, err: ErrOutputCap, asked: 1, want: ErrOutputCap.Error()},
	} {
		asked, on := 0, false
		ask := func(_ context.Context, test string, deadline time.Time) (uint32, []byte, error) {
			asked++
			if test != tc.test || !deadline.Equal(tc.by) {
				t.Errorf("%s: asked for %s by %v, want %s by %v", name, test, deadline, tc.test, tc.by)
			}
			return tc.code, []byte("--- PASS: TestA"), tc.err
		}
		r := record(t, func(tb testing.TB) {
			tb.Helper()
			on = outsideJobs(asking{tb, tc.test, tc.by}, tc.r, ask)
		})
		if on || asked != tc.asked || r.skipped != "" || (r.failed != "") != (tc.want != "") || !strings.Contains(r.failed, tc.want) {
			t.Errorf("%s: went on %v, asked %d times, skipped %q, failed %q; want %d and a failure that holds %q", name, on, asked, r.skipped, r.failed, tc.asked, tc.want)
		}
		if refused := tc.asked == 0; refused != strings.Contains(r.failed, "nothing was started") {
			t.Errorf("%s: failed %q; want it to say nothing was started: %v", name, r.failed, refused)
		}
	}
}

// A process with the second's mark that a job does hold, as each program testkit starts is held by one,
// fails its test and names the Job Object, and does not go on.
//
// What it costs when this fails: a helper that was itself in a job hands the test a process in that job,
// and the test passes there as if it were in none.
func TestASecondProcessAJobHoldsFailsItsTest(t *testing.T) {
	t.Parallel()
	if inSecond() {
		if OutsideJobs(t) {
			t.Log("went on")
		}
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := selfSID()
	if err != nil {
		t.Fatal(err)
	}
	by, _ := bounded(t).Deadline()
	args := secondArgs(outsideSetting{Test: t.Name(), Asker: hex.EncodeToString(sid), Deadline: by})
	res := Program(self).Dir(dir).StartFor(t, 0, args...).Wait()
	if res.Code == 0 || !strings.Contains(res.Out(), "a Job Object holds it too") || strings.Contains(res.Out(), "went on") {
		t.Errorf("the second process in a job: code %d; want it failed there, for the job:\n%s", res.Code, res.Out())
	}
}

// A second process that is another account's than the test's that asked is refused, by the SID it was
// given and its own.
//
// What it costs when this fails: a test goes on as an account it did not start as, and what it says of
// what that account may do is of another.
func TestASecondProcessOfAnotherAccountIsRefused(t *testing.T) {
	t.Parallel()
	sid, err := selfSID()
	if err != nil {
		t.Fatal(err)
	}
	const other = "another account's"
	if err := outsideHere("01"); err == nil || !strings.Contains(err.Error(), other) {
		t.Errorf("another account's SID: %v; want it refused", err)
	}
	if err := outsideHere(hex.EncodeToString(sid)); err != nil && strings.Contains(err.Error(), other) {
		t.Errorf("this account's own SID: %v; want it taken", err)
	}
}

// A setting whose length is one above outsideSettingCap is refused by that length, before any of it is
// read or room is made for it.
//
// What it costs when this fails: the helper, which is outside every job, makes room for as much as the
// four bytes it read say, 4 GiB at most.
func TestASettingLongerThanItsCapIsRefusedByItsLength(t *testing.T) {
	t.Parallel()
	head := binary.LittleEndian.AppendUint32(nil, outsideSettingCap+1)
	if _, err := readOutsideSetting(bytes.NewReader(head)); err == nil || !strings.Contains(err.Error(), "a setting of 1048577 bytes, and none is above 1048576") {
		t.Errorf("a setting one byte above the cap: %v; want it refused by its length", err)
	}
}

// A pipe the helper never opens ends the wait at its bound, with an error, and is closed after it.
//
// What it costs when this fails: a helper that WMI made and that then died holds the test until go
// test's own timeout, which names no cause.
func TestAHelperThatNeverOpensItsPipeEndsTheWait(t *testing.T) {
	t.Parallel()
	p, err := newOutsideEnd()
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if err := p.connect(time.Now().Add(50 * time.Millisecond)); !errors.Is(err, syscall.ERROR_OPERATION_ABORTED) || p.f != nil {
		t.Errorf("a pipe nobody opened: %v; want its wait cancelled", err)
	}
}

// The second process ends when the asking test's end of the pipe does: the helper's own code, run here
// with its two pipes, ends a second process that is up and hangs once that end is closed.
//
// What it costs when this fails: a test killed by its timeout, or a cancelled run, leaves a process
// outside every job, which nothing else ends.
func TestTheSecondProcessEndsWithTheAskersPipe(t *testing.T) {
	t.Parallel()
	if inSecond() {
		limit, stop := context.WithTimeout(t.Context(), helperLimit)
		defer stop()
		<-limit.Done()
		outlived(t)
	}
	ctx := bounded(t)
	by, _ := ctx.Deadline()
	say, hear := endOf(t), endOf(t)
	served := make(chan error, 1)
	go func() { served <- serveHere(say.id, hear.id) }()
	if err := errors.Join(say.connect(by), hear.connect(by)); err != nil {
		t.Fatal(err)
	}
	setting, err := outsideSettingOf(t.Name(), by)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(say.f.SetWriteDeadline(by), hear.f.SetReadDeadline(by)); err != nil {
		t.Fatal(err)
	}
	if _, err := say.f.Write(append(binary.LittleEndian.AppendUint32(nil, uint32(len(setting))), setting...)); err != nil {
		t.Fatal(err)
	}
	// A cap of 0 ends the read at the first frame: the second process is up and printed.
	if _, _, err := readOutside(hear.f, 0); !errors.Is(err, ErrOutputCap) {
		t.Fatalf("the second process's first output: %v; want a frame of it", err)
	}
	if err := say.f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, hear.f); err != nil {
		t.Fatalf("the helper did not end the second process: %v", err)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("the helper's work: %v", err)
		}
	case <-ctx.Done():
		t.Error("the helper's work did not end with the asking test's pipe")
	}
}

// endOf is newOutsideEnd, closed when t ends.
func endOf(t *testing.T) *outsidePipeEnd {
	t.Helper()
	p, err := newOutsideEnd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.close)
	return p
}

// serveHere is helpOutside in this process, which closes hear too, as the helper's own end does.
func serveHere(say, hear string) error {
	from, err := openOutside(say, syscall.GENERIC_READ)
	if err != nil {
		return err
	}
	to, err := openOutside(hear, syscall.GENERIC_WRITE)
	if err != nil {
		return errors.Join(err, from.Close())
	}
	return errors.Join(serveSecond(from, to), to.Close())
}

// What the helper sends is read back whole, with the exit code; output past the cap is ErrOutputCap; and
// a stream that ends before the code, or inside a frame, or holds a frame the helper never sends, is an
// error and no code of 0 that reads as passed.
//
// What it costs when this fails: a helper killed half way is read as a test that passed, or a second
// process that floods fills the memory of the run.
func TestWhatTheHelperSendsIsReadToItsExitCodeAndNoFurther(t *testing.T) {
	t.Parallel()
	said := bytes.Repeat([]byte("0123456789abcdef"), (outsideFrame+16)/16) // more than one frame
	var sent bytes.Buffer
	if n, err := (outsideFrames{&sent}).Write(said); err != nil || n != len(said) {
		t.Fatalf("sending %d bytes: %d, %v", len(said), n, err)
	}
	output := bytes.Clone(sent.Bytes())
	if err := (outsideFrames{&sent}).code(3); err != nil {
		t.Fatal(err)
	}
	if code, out, err := readOutside(bytes.NewReader(sent.Bytes()), len(said)); code != 3 || !bytes.Equal(out, said) || err != nil {
		t.Errorf("read back: code %d, %d bytes, %v; want 3 and the %d bytes sent", code, len(out), err, len(said))
	}
	if _, out, err := readOutside(bytes.NewReader(sent.Bytes()), len(said)-1); !errors.Is(err, ErrOutputCap) || len(out) >= len(said) {
		t.Errorf("a byte past the cap: %d bytes, %v; want ErrOutputCap", len(out), err)
	}
	for name, tc := range map[string]struct {
		sent []byte
		want error // nil for an error of any kind
	}{
		"nothing":            {nil, io.EOF},
		"no exit code":       {output, io.EOF},
		"half a frame":       {output[:len(output)-1], io.ErrUnexpectedEOF},
		"another kind":       {[]byte{'?', 0, 0, 0, 0}, nil},
		"a frame over 32 KB": {binary.LittleEndian.AppendUint32([]byte{outsideSaid}, outsideFrame+1), nil},
	} {
		if code, _, err := readOutside(bytes.NewReader(tc.sent), outsideCap); err == nil || code != 0 || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%s: code %d, %v; want an error", name, code, err)
		}
	}
}
