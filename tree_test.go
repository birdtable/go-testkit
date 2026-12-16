package testkit

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// progTree starts itself again as its child, with the word child, which waits; then prints its own
// pid and its child's, and waits; with the word exit it returns once it has printed, leaving its child
// running. The child has no stream of its parent's, so only an end that reaches it ends it: what
// Start's or Rerun's end does to what a program started. With the word exit-holding it returns too,
// and its child holds its stdout and stderr, so the program's Wait waits for the child as well.
const progTree = `package main

import (
	"fmt"
	"os"
	"os/exec"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "child" {
		time.Sleep(time.Hour)
		return
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	c := exec.Command(self, "child")
	if len(os.Args) > 1 && os.Args[1] == "exit-holding" {
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
	}
	if err := c.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Printf("%d %d\n", os.Getpid(), c.Process.Pid)
	if len(os.Args) > 1 && (os.Args[1] == "exit" || os.Args[1] == "exit-holding") {
		return
	}
	time.Sleep(time.Hour)
}
`

// startTree starts progTree under ctx and returns it and its child's pid, once the child is up.
func startTree(t *testing.T, ctx context.Context, args ...string) (*Running, int) {
	t.Helper()
	r, err := Build(plantProgram(t, progTree)).Start(ctx, args...)
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(r.Stdout()).ReadString('\n')
	pids := strings.Fields(line)
	if err != nil || len(pids) != 2 {
		_ = r.Kill()
		t.Fatalf("the program said %q, %v, not its pid and its child's: %+v", line, err, r.Wait())
	}
	child, err := strconv.Atoi(pids[1])
	if err != nil {
		_ = r.Kill()
		t.Fatal(err)
	}
	return r, child
}

// pidGone is whether the process pid has ended before ctx ends, by waitGone: no process of the test
// is its parent.
func pidGone(ctx context.Context, pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return true // Windows opens no process that has ended
	}
	defer p.Release()
	return waitGone(ctx, p)
}

// survivors is each of pids still running once the bound after an end is spent; each is killed, so a
// failed row leaves nothing running.
func survivors(t *testing.T, pids ...int) []int {
	t.Helper()
	limit, stop := context.WithTimeout(context.Background(), Scale(t, 2*time.Second, rerunStretch, 0))
	defer stop()
	var left []int
	for _, pid := range pids {
		if !pidGone(limit, pid) {
			left = append(left, pid)
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
				_ = p.Release()
			}
		}
	}
	return left
}

// TestStartsContextEndEndsWhatTheProgramStarted: a started program whose context ends is ended with
// what it started: the child it left running, a process of the program's group on Linux and macOS
// and of its Job Object on Windows, is gone too, read by its pid.
//
// What it costs when this fails: a test whose deadline ends the program under test leaves the
// program's own children running, past the test and past the test binary, holding ports and files.
func TestStartsContextEndEndsWhatTheProgramStarted(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(bounded(t))
	defer cancel()
	r, child := startTree(t, ctx)
	cancel()
	res := r.Wait()
	if left := survivors(t, child); len(left) > 0 {
		t.Errorf("the program's context ended it (code %d), and its child, pid %d, still ran", res.Code, child)
	}
}

// TestKillEndsWhatTheProgramStarted: Kill ends a started program with what it started: the child it
// left running is gone too, read by its pid.
//
// What it costs when this fails: a test that kills the program under test leaves its children
// running, past the test and the test binary.
func TestKillEndsWhatTheProgramStarted(t *testing.T) {
	t.Parallel()
	r, child := startTree(t, bounded(t))
	if err := r.Kill(); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	res := r.Wait()
	if left := survivors(t, child); len(left) > 0 {
		t.Errorf("Kill ended the program (code %d), and its child, pid %d, still ran", res.Code, child)
	}
}

// TestAProgramThatEndsByItselfEndsWhatItStarted: a started program that exits by itself, leaving the
// child it started running, keeps its own code, and the child is gone too, read by its pid: the
// program's group is killed as it exits on Linux and macOS, and its Job ends with its Wait on Windows.
//
// What it costs when this fails: a program under test that starts a worker and exits leaves the
// worker running past the test and the test binary.
func TestAProgramThatEndsByItselfEndsWhatItStarted(t *testing.T) {
	t.Parallel()
	r, child := startTree(t, bounded(t), "exit")
	res := r.Wait()
	if res.Code != 0 {
		t.Errorf("the program that ended by itself has %+v, want code 0", res)
	}
	if left := survivors(t, child); len(left) > 0 {
		t.Errorf("the program ended by itself (code %d), and its child, pid %d, still ran", res.Code, child)
	}
}

// TestAProgramThatEndsByItselfEndsWhatItLeftHoldingItsStreams: a started program that exits by
// itself, leaving a child that holds its stdout and stderr, keeps its code 0, so its Wait was not held
// to its WaitDelay of 1 s, which would give code -1 and exec.ErrWaitDelay, and the child is gone too,
// read by its pid: on each system the tree is ended as the program exits, before its Wait.
//
// What it costs when this fails: a program under test that starts a worker sharing its output and
// exits has code -1 and a WaitDelay error on one system and code 0 on another.
func TestAProgramThatEndsByItselfEndsWhatItLeftHoldingItsStreams(t *testing.T) {
	t.Parallel()
	r, child := startTree(t, bounded(t), "exit-holding")
	res := r.Wait()
	if res.Code != 0 {
		t.Errorf("the program that ended by itself, its child holding its streams, has %+v, want code 0", res)
	}
	if left := survivors(t, child); len(left) > 0 {
		t.Errorf("the program ended by itself (code %d), and its child holding its streams, pid %d, still ran", res.Code, child)
	}
}

// TestARerunChildsEndEndsWhatItStarted: a Rerun child whose context ends is ended with the
// grandchild it left holding its streams, read by the grandchild's pid; the release file lets a
// grandchild no end reached go, so a failed row leaves nothing running.
//
// What it costs when this fails: a helper that starts a program leaves it running when its deadline
// ends the helper, and on a slow runner the program writes into the next test's files.
func TestARerunChildsEndEndsWhatItStarted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ready, release := filepath.Join(dir, "ready"), filepath.Join(dir, "release")
	t.Cleanup(func() { _ = os.WriteFile(release, nil, 0o600) })
	ctx, cancel := context.WithCancel(bounded(t))
	defer cancel()
	go func() {
		if awaitFile(ctx, ready) {
			cancel()
		}
	}()
	code, out, err := Rerun(ctx, testCap, leaveAndHang, dir)
	b, rerr := os.ReadFile(ready)
	if rerr != nil {
		t.Fatalf("the child left no grandchild: code %d, %v\n%s", code, err, out)
	}
	pid, perr := strconv.Atoi(string(b))
	if perr != nil {
		t.Fatal(perr)
	}
	if left := survivors(t, pid); len(left) > 0 {
		t.Errorf("the child's context ended it (code %d, %v), and its grandchild, pid %d, still ran", code, err, pid)
	}
}

// startATree is the helper's startTreeWord: it starts the program in the folder pkg, writes its own
// pid, the program's and the program's child's to the file pids, and waits for its parent to kill it.
func startATree(t *testing.T, limit context.Context, pkg, pids string) {
	t.Helper()
	r, err := Build(pkg).Start(limit)
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(r.Stdout()).ReadString('\n')
	if err != nil {
		t.Fatalf("the program said %q, %v: %+v", line, err, r.Wait())
	}
	said := fmt.Sprintf("%d %s", os.Getpid(), strings.TrimSpace(line))
	if os.WriteFile(pids+".tmp", []byte(said), 0o600) != nil || os.Rename(pids+".tmp", pids) != nil {
		t.Fatal("writing the pids")
	}
	<-limit.Done()
	outlived(t)
}

// startTreeWord, with a program's folder and a file path after it, makes the helper startATree.
const startTreeWord = "start a tree"
