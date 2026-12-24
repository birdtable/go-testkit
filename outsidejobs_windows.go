package testkit

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall" //nolint:depguard // arch.ports.24: the pipes' and the jobs' kernel32 calls, which testkit, importing none of birdtable's libraries, names itself
	"testing"
	"time"
	"unsafe"
)

// outsideSecondWord makes a process of this binary OutsideJobs' second, with the asking account's SID
// after it; an argument, as outsideHelperWord is.
const outsideSecondWord = "testkit-outside-jobs-second"

// OutsideJobs' bounds: how long the helper has to open its pipes once WMI said it made it, how long it
// has to end once it was told to, the most kept of what the second process prints, and the most one
// frame of that and the setting may be.
const (
	outsideConnect    = 30 * time.Second
	outsideEnd        = 10 * time.Second
	outsideCap        = 4 << 20
	outsideFrame      = 32 << 10
	outsideSettingCap = 1 << 20
)

// The kinds of frame the helper sends: a byte, then four, which are the length of the output that
// follows, or the exit code itself.
const (
	outsideSaid = 'o'
	outsideCode = 'x'
)

// What the pipes' calls take that syscall does not name.
const (
	pipeAccessDuplex       = 0x3
	errPipeConnected       = syscall.Errno(535) // ERROR_PIPE_CONNECTED: the client came before the wait
	securitySQOSPresent    = 0x100000
	securityIdentification = 0x10000 // the pipe's server may learn who opened it, and not act as them
)

// outsidePipe starts each pipe's name; a random id ends it.
const outsidePipe = `\\.\pipe\testkit-outside-`

// outsideLine carries the helper's command line to outsideScript, which reads it as a value, so no
// part of it is PowerShell's to read. The script prints WMI's own return value, 0 for a process made.
const (
	outsideLine   = "TESTKIT_OUTSIDE_LINE"
	outsideScript = `$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine=$env:` + outsideLine + `}; "made $($r.ReturnValue)"`
	outsideMade   = "made 0"
)

// outsideRun is what OutsideJobs reads of the run Main is in: whether a GitHub-hosted runner started
// it; in OutsideJobs' second process, the SID of the account that asked, and "" in any other; and
// whether a test went on past OutsideJobs there and ended neither failed nor skipped.
type outsideRun struct {
	hosted bool
	asker  string
	passed atomic.Bool
}

// outsideNow is the outsideRun of the Main in progress, and nil when there is none.
var outsideNow atomic.Pointer[outsideRun] //nolint:gochecknoglobals // what Main read before it isolated, for a test that has no other way to it

// outsideAsk runs the test name, whose deadline is given, in a second process outside every job, and
// gives its exit code and what it printed.
type outsideAsk func(ctx context.Context, name string, deadline time.Time) (code uint32, out []byte, err error)

// outsideSetting is what the helper is told, by a pipe and never its command line, which other
// accounts may read: the test to run and its deadline, the account that asked, the folder and the
// environment.
type outsideSetting struct {
	Test, Asker, Dir string
	Env              []string
	Deadline         time.Time
}

// serveOutside does the helper's work, and is done, where args are the helper's.
func serveOutside(args []string) (code int, done bool, err error) {
	n := len(args)
	if n < 4 || args[n-3] != outsideHelperWord {
		return 0, false, nil
	}
	if err := helpOutside(args[n-2], args[n-1]); err != nil {
		return 1, true, fmt.Errorf("OutsideJobs' helper: %w", err)
	}
	return 0, true, nil
}

// beginOutside notes, for OutsideJobs, what start and args say of this run, until end, which is the
// run's ended.
func beginOutside(start, args []string) (end func(code int) error) {
	r := outsideRunOf(start, args)
	outer := outsideNow.Swap(r)
	return func(code int) error {
		outsideNow.Store(outer)
		return r.ended(code)
	}
}

// outsideRunOf is the run of a process that started with the environment start and the arguments args.
func outsideRunOf(start, args []string) *outsideRun {
	r := &outsideRun{hosted: lookup(start, "GITHUB_ACTIONS") == "true" && lookup(start, "RUNNER_ENVIRONMENT") == "github-hosted"}
	if n := len(args); n > 2 && args[n-2] == outsideSecondWord {
		r.asker = args[n-1]
	}
	return r
}

// ended is, in the second process, that no test passed by OutsideJobs, where the tests gave code 0:
// one that returned or skipped before it, or that did not run at all, would else read as passed
// outside.
func (r *outsideRun) ended(code int) error {
	if r.asker == "" || code != 0 || r.passed.Load() {
		return nil
	}
	return errors.New("the test ended without passing outside every job: it did not go on past OutsideJobs, or it skipped after it")
}

// outsideJobsHere is OutsideJobs on Windows.
func outsideJobsHere(t testing.TB) bool {
	t.Helper()
	return outsideJobs(t, outsideNow.Load(), askOutside)
}

// outsideJobs is OutsideJobs in the run r, with ask to run the test in the second process.
func outsideJobs(t testing.TB, r *outsideRun, ask outsideAsk) bool {
	t.Helper()
	if r != nil && r.asker != "" {
		if err := outsideHere(r.asker); err != nil {
			t.Fatalf("testkit: OutsideJobs: in the second process: %v", err)
		}
		t.Cleanup(func() {
			if !t.Failed() && !t.Skipped() {
				r.passed.Store(true)
			}
		})
		return true
	}
	deadline, ok := testDeadline(t)
	if why := refusedOutside(r, t.Name(), ok); why != "" {
		t.Fatalf("testkit: OutsideJobs: %s, so nothing was started", why)
	}
	code, out, err := ask(t.Context(), t.Name(), deadline)
	// Each line is led by a bar, so no reader of this run's output takes a result line of the second's for its own.
	said := "| " + strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "\n| ")
	if err != nil {
		t.Fatalf("testkit: OutsideJobs: %v; the second process printed:\n%s", err, said)
	}
	if code != 0 {
		t.Fatalf("testkit: OutsideJobs: the test did not pass outside every job: the second process ended with code %d and printed:\n%s", code, said)
	}
	t.Logf("testkit: OutsideJobs: the test passed outside every job; the second process printed:\n%s", said)
	return false
}

// refusedOutside is why OutsideJobs starts nothing for the test name in the run r, or "".
func refusedOutside(r *outsideRun, name string, deadline bool) string {
	switch {
	case r == nil:
		return "it needs a TestMain that runs the tests by Main"
	case strings.Contains(name, "/"):
		return "it runs a whole test again, and " + name + " is a subtest"
	case !deadline:
		return "the test has no deadline, and a second process is never left to run unbounded"
	case !r.hosted:
		return "this is not a GitHub-hosted runner (GITHUB_ACTIONS=true and RUNNER_ENVIRONMENT=github-hosted), and a process outside every job is not ended with the run"
	}
	return ""
}

// outsideHere is nil in a process that no job holds and that is the account asker's.
func outsideHere(asker string) error {
	const self = ^syscall.Handle(0) // GetCurrentProcess's handle, a constant of Windows
	held, err := jobHolds(self)
	if err == nil && held {
		err = errors.New("a Job Object holds it too; a containment given to Main makes one, and such a test goes in a package without it")
	}
	sid, sidErr := selfSID()
	if sidErr == nil && hex.EncodeToString(sid) != asker {
		sidErr = errors.New("it is another account's than the test's that asked")
	}
	return errors.Join(err, sidErr)
}

// jobHolds is whether any job at all holds the process p is a handle on, which IsProcessInJob answers
// for a job of NULL.
func jobHolds(p syscall.Handle) (bool, error) {
	var held int32
	if ok, _, err := kernel32.NewProc("IsProcessInJob").Call(uintptr(p), 0, uintptr(unsafe.Pointer(&held))); ok == 0 { //nolint:gosec // G103: the call writes its answer by its address
		return false, fmt.Errorf("asking whether a job holds it: %w", err)
	}
	return held != 0, nil
}

// askOutside is OutsideJobs' outsideAsk. Both pipes are closed when it returns, so a helper that comes
// late finds neither.
func askOutside(ctx context.Context, name string, deadline time.Time) (code uint32, out []byte, err error) {
	at, err := startDeadline(time.Now(), deadline, true, 0)
	if err != nil {
		return 0, nil, err
	}
	ctx, cancel := context.WithDeadline(ctx, at)
	defer cancel()
	setting, err := outsideSettingOf(name, deadline)
	if err != nil {
		return 0, nil, err
	}
	say, err := newOutsideEnd()
	if err != nil {
		return 0, nil, err
	}
	defer say.close()
	hear, err := newOutsideEnd()
	if err != nil {
		return 0, nil, err
	}
	defer hear.close()
	if err := startHelper(ctx, say.id, hear.id); err != nil {
		return 0, nil, fmt.Errorf("starting its helper by WMI: %w", err)
	}
	by := earlier(time.Now().Add(outsideConnect), at)
	if err := errors.Join(say.connect(by), hear.connect(by)); err != nil {
		return 0, nil, err
	}
	return talkOutside(say.f, hear.f, setting, at, deadline)
}

// earlier is the earlier of a and b.
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// outsideSettingOf is the setting of the test name, whose deadline is given, as the helper reads it.
func outsideSettingOf(name string, deadline time.Time) ([]byte, error) {
	sid, err := selfSID()
	if err != nil {
		return nil, err
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("the test's folder: %w", err)
	}
	b, err := json.Marshal(outsideSetting{Test: name, Asker: hex.EncodeToString(sid), Dir: dir, Env: Clean(os.Environ()), Deadline: deadline})
	if err != nil {
		return nil, fmt.Errorf("its helper's setting: %w", err)
	}
	return b, nil
}

// talkOutside tells the helper setting by say, and reads from hear what the second process printed and
// its exit code, until at. Then it closes say, at which the helper ends the second process where it
// still runs, and waits for the helper's end, half of what is left to deadline at most: the helper
// runs this binary's file, which go test removes after the run.
func talkOutside(say, hear *os.File, setting []byte, at, deadline time.Time) (code uint32, out []byte, err error) {
	if err := errors.Join(say.SetWriteDeadline(at), hear.SetReadDeadline(at)); err != nil {
		return 0, nil, fmt.Errorf("bounding its pipes: %w", err)
	}
	_, err = say.Write(append(binary.LittleEndian.AppendUint32(nil, uint32(len(setting))), setting...)) //nolint:gosec // G115: a test's environment, which Windows bounds far below 4 GiB
	if err == nil {
		code, out, err = readOutside(hear, outsideCap)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		err = fmt.Errorf("it was ended %v before the test's deadline: %w", deadline.Sub(at).Round(time.Millisecond), err)
	}
	by := earlier(time.Now().Add(outsideEnd), at.Add(deadline.Sub(at)/2))
	err = errors.Join(err, say.Close(), hear.SetReadDeadline(by))
	if _, left := io.Copy(io.Discard, hear); errors.Is(left, os.ErrDeadlineExceeded) {
		err = errors.Join(err, fmt.Errorf("its helper was told to end and had not; the second process ends by its own -test.timeout: %w", left))
	}
	return code, out, err
}

// readOutside reads the helper's frames from r to the exit code, and keeps limit bytes of the output
// at most: a frame past it is ErrOutputCap, and an end before the exit code is an error too.
func readOutside(r io.Reader, limit int) (code uint32, out []byte, err error) {
	var head [5]byte
	for {
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return 0, out, fmt.Errorf("no exit code came from its helper: %w", err)
		}
		n := binary.LittleEndian.Uint32(head[1:])
		switch {
		case head[0] == outsideCode:
			return n, out, nil
		case head[0] != outsideSaid || n > outsideFrame:
			return 0, out, fmt.Errorf("its helper sent a frame of kind %#x and length %d, which it never does", head[0], n)
		case len(out)+int(n) > limit:
			return 0, out, fmt.Errorf("%w of %d bytes", ErrOutputCap, limit)
		}
		said := make([]byte, n)
		if _, err := io.ReadFull(r, said); err != nil {
			return 0, out, fmt.Errorf("what its helper sent ended inside a frame: %w", err)
		}
		out = append(out, said...)
	}
}

// outsideFrames writes to w, the pipe the asking test reads, in frames.
type outsideFrames struct{ w io.Writer }

// Write sends p, output of the second process, in frames of outsideFrame at most.
func (f outsideFrames) Write(p []byte) (int, error) {
	for n := 0; n < len(p); {
		part := p[n:min(n+outsideFrame, len(p))]
		head := binary.LittleEndian.AppendUint32([]byte{outsideSaid}, uint32(len(part))) //nolint:gosec // G115: outsideFrame at most
		if _, err := f.w.Write(append(head, part...)); err != nil {
			return n, fmt.Errorf("sending its output: %w", err)
		}
		n += len(part)
	}
	return len(p), nil
}

// code sends the second process's exit code, the last frame.
func (f outsideFrames) code(c uint32) error {
	if _, err := f.w.Write(binary.LittleEndian.AppendUint32([]byte{outsideCode}, c)); err != nil {
		return fmt.Errorf("sending its exit code: %w", err)
	}
	return nil
}

// outsidePipeEnd is the asking test's end of a pipe: h until a helper opened the other, and then f.
type outsidePipeEnd struct {
	id string
	h  syscall.Handle
	f  *os.File
}

// newOutsideEnd makes a pipe of a random name with one instance, as HoldRead does, that this account
// owns and alone may open. It is made for overlapped I/O, so every wait on it has a bound, and for both
// ways, though one is used: of two pipes made one way each, os.NewFile gave one no deadline.
func newOutsideEnd() (*outsidePipeEnd, error) {
	sa, free, err := ownSA(false)
	if err != nil {
		return nil, err
	}
	defer free()
	id := rand.Text()
	h, err := createPipe(outsidePipe+id, pipeAccessDuplex|syscall.FILE_FLAG_OVERLAPPED, sa)
	if err != nil {
		return nil, err
	}
	return &outsidePipeEnd{id: id, h: h}, nil
}

// connect waits until by for the helper to open the pipe. The wait is the system's, on an event: at by
// it is cancelled, and the system has let go of it before connect returns. Until then the system writes
// to wait, which is on the heap, as what a Call is handed the address of is.
func (p *outsidePipeEnd) connect(by time.Time) error {
	ev, _, err := kernel32.NewProc("CreateEventW").Call(0, 1, 0, 0)
	if ev == 0 {
		return fmt.Errorf("making an event for its pipe: %w", err)
	}
	defer syscall.CloseHandle(syscall.Handle(ev)) //nolint:errcheck // an event no wait is on any more
	wait := &syscall.Overlapped{HEvent: syscall.Handle(ev)}
	ok, _, err := kernel32.NewProc("ConnectNamedPipe").Call(uintptr(p.h), uintptr(unsafe.Pointer(wait))) //nolint:gosec // G103: the call takes the struct Windows defines by its address
	if ok == 0 && errors.Is(err, syscall.ERROR_IO_PENDING) {
		left := uint32(max(time.Until(by), 0) / time.Millisecond) //nolint:gosec // G115: outsideConnect at most
		if got, err := syscall.WaitForSingleObject(syscall.Handle(ev), left); err != nil || got != syscall.WAIT_OBJECT_0 {
			_ = syscall.CancelIoEx(p.h, wait) //nolint:errcheck // one that fails found the wait over, which the result below says
		}
		var n uint32
		if ok, _, err = kernel32.NewProc("GetOverlappedResult").Call(uintptr(p.h), uintptr(unsafe.Pointer(wait)), uintptr(unsafe.Pointer(&n)), 1); ok == 0 { //nolint:gosec // G103: as above
			return fmt.Errorf("its helper did not open its pipe in time, %v at most: %w", outsideConnect, err)
		}
	}
	if ok == 0 && !errors.Is(err, errPipeConnected) {
		return fmt.Errorf("waiting for its helper on its pipe: %w", err)
	}
	p.f = os.NewFile(uintptr(p.h), outsidePipe+p.id)
	return nil
}

// close closes the pipe, which takes its name away; one already closed is left as it is.
func (p *outsidePipeEnd) close() {
	if p.f != nil {
		_ = p.f.Close() //nolint:errcheck // a pipe read to its end, or given up
		return
	}
	_ = syscall.CloseHandle(p.h) //nolint:errcheck // a pipe nobody opened
}

// startHelper has WMI start this binary as OutsideJobs' helper of the pipes say and hear, by the
// system folder's own powershell.exe: a process WMI makes is a child of its service, and so in no job
// of this one's. PowerShell runs in Clean's environment and a tree of its own, as Start's programs do.
func startHelper(ctx context.Context, say, hear string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("this test binary's path: %w", err)
	}
	system, err := systemFolder()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, filepath.Join(system, `WindowsPowerShell\v1.0\powershell.exe`), //nolint:forbidigo,gosec // cli.process.1: testkit imports no runner; G204: the system folder's own program, with literal arguments
		"-NoProfile", "-NonInteractive", "-Command", outsideScript)
	// -test.run=^$ for a TestMain that would run the tests by itself: it then runs none.
	cmd.Env = append(Clean(os.Environ()), outsideLine+"="+syscall.EscapeArg(self)+" -test.run=^$ "+strings.Join([]string{outsideHelperWord, say, hear}, " "))
	stdout, stderr := &capped{limit: outsideFrame, end: cancel}, &capped{limit: outsideFrame, end: cancel}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = time.Second
	defer lockThread()()
	t, err := newTree(cmd)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.Join(err, t.close())
	}
	if err := t.started(cmd.Process); err != nil {
		return errors.Join(err, t.kill(cmd.Process), t.exited(false), ignoreExit(cmd.Wait()), t.close())
	}
	err = errors.Join(t.exited(true), cmd.Wait(), t.close())
	if said := strings.TrimSpace(string(stdout.b)); err != nil || said != outsideMade {
		return errors.Join(fmt.Errorf("PowerShell said %q and %q, want %q", said, strings.TrimSpace(string(stderr.b)), outsideMade), err, context.Cause(ctx))
	}
	return nil
}

// systemFolder is Windows' own system folder, asked of the system and no variable.
func systemFolder() (string, error) {
	var b [syscall.MAX_PATH]uint16
	n, _, err := kernel32.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b))) //nolint:gosec // G103: the call writes the path by its address
	if n == 0 || int(n) >= len(b) {
		return "", fmt.Errorf("reading the system folder: %w", err)
	}
	return syscall.UTF16ToString(b[:n]), nil
}

// helpOutside is the helper's work: it opens its two pipes and has serveSecond do the rest. It leaves
// hear open, for hear's end is how the asking test reads that this process has ended.
func helpOutside(say, hear string) error {
	from, err := openOutside(say, syscall.GENERIC_READ)
	if err != nil {
		return err
	}
	to, err := openOutside(hear, syscall.GENERIC_WRITE)
	if err != nil {
		return errors.Join(err, from.Close())
	}
	return serveSecond(from, to)
}

// serveSecond runs the second process in the setting it reads from from, and sends what that prints
// and its exit code by to. When from ends, as the asking test closed it or its process is gone, the
// second process is ended.
func serveSecond(from io.ReadCloser, to io.Writer) error {
	set, err := readOutsideSetting(from)
	if err != nil {
		return errors.Join(err, from.Close())
	}
	self, err := os.Executable()
	if err != nil {
		return errors.Join(fmt.Errorf("this test binary's path: %w", err), from.Close())
	}
	ctx, cancel := context.WithCancel(context.Background()) //nolint:forbidigo // go.concurrency.1: Main takes no context; the asking test's end of the pipe is what ends this one
	defer cancel()
	go func() {
		defer cancel()
		_, _ = from.Read(make([]byte, 1)) //nolint:errcheck // nothing more is sent, so it ends with the pipe, by whatever error
		_ = from.Close()                  //nolint:errcheck // a pipe that has ended
	}()
	cmd := exec.CommandContext(ctx, self, secondArgs(set)...) //nolint:forbidigo,gosec // cli.process.1: testkit imports no runner; G204: this test binary itself, on one test of its own
	cmd.Dir, cmd.Env = set.Dir, set.Env
	frames := outsideFrames{to}
	cmd.Stdout, cmd.Stderr = frames, frames
	cmd.WaitDelay = time.Second
	err = cmd.Run() // in no tree of testkit's, which would be a job
	code := uint32(1)
	if cmd.ProcessState != nil {
		code = uint32(cmd.ProcessState.ExitCode()) //nolint:gosec // G115: an exit code on Windows is a DWORD
	}
	if err := ignoreExit(err); err != nil {
		if _, err := frames.Write([]byte("\ntestkit: running the second process: " + err.Error() + "\n")); err != nil {
			return err
		}
	}
	return frames.code(code)
}

// secondArgs is the second process's command line: set's test alone and once, its own timeout, a
// rerun's childGrace past the test's deadline, and a panic for an os.Exit(0) inside the test, which
// would else end it with code 0 before Main has judged the run.
func secondArgs(set outsideSetting) []string {
	return []string{
		"-test.run=^" + regexp.QuoteMeta(set.Test) + "$", "-test.count=1", "-test.v", "-test.paniconexit0",
		"-test.timeout=" + (max(time.Until(set.Deadline), 0) + childGrace).String(), outsideSecondWord, set.Asker,
	}
}

// openOutside opens the pipe id as its one client. Its server may learn whose process this is and not
// act as it, and a pipe that is not this account's own is refused.
func openOutside(id string, access uint32) (*os.File, error) {
	path := outsidePipe + id
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, fmt.Errorf("the pipe %q: %w", path, err)
	}
	h, err := syscall.CreateFile(name, access, 0, nil, syscall.OPEN_EXISTING, securitySQOSPresent|securityIdentification, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	if err := trusted(f); err != nil {
		return nil, errors.Join(fmt.Errorf("the pipe %s: %w", path, err), f.Close())
	}
	return f, nil
}

// readOutsideSetting reads the setting from r, its length first.
func readOutsideSetting(r io.Reader) (set outsideSetting, err error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return set, fmt.Errorf("reading its setting: %w", err)
	}
	n := binary.LittleEndian.Uint32(head[:])
	if n > outsideSettingCap {
		return set, fmt.Errorf("a setting of %d bytes, and none is above %d", n, outsideSettingCap)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return set, fmt.Errorf("reading its setting: %w", err)
	}
	if err := json.Unmarshal(b, &set); err != nil {
		return set, fmt.Errorf("reading its setting: %w", err)
	}
	return set, nil
}
