//go:build linux || darwin

package testkit

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall" //nolint:depguard // arch.ports.24: the group's Setpgid and kill, which testkit, importing none of birdtable's libraries, names itself, as killat_unix.go does
)

// reaperScript is the reaper: it reads the group's id, then waits for the test process's word. A pipe
// that ends with no word is a test process that died, so it kills the group; the word, or a pipe that
// ends before the group's id, kills nothing. It kills by number, so it checks what it read just before:
// digits alone, with no 0 in front, above 1 and at most 2147483647, a pid_t's widest. Anything else kills
// nothing and exits 0: a 1 would be kill -- -1, every process the caller may signal.
const reaperScript = `read -r g || exit 0; read -r w && exit 0
case $g in "" | *[!0-9]* | 0* | 1 | ???????????*) exit 0 ;; esac
[ "$g" -le 2147483647 ] && kill -s KILL -- "-$g" 2>/dev/null
exit 0`

// tree is a started child's process group: the child is its leader, and each process it starts is in
// it unless it leaves by setsid or setpgid. Each end the child is given (its context, Kill, a test
// process that dies) kills the group, and so does a Start child's own exit, which leaves nothing of
// its group running. The group is killed only while the child is unreaped, so its
// id is still the child's and no later group that took it is ever sent the kill.
//
// The reaper is /bin/sh, in a group of its own so the group's kill never reaches it, with the read end
// of a pipe as its stdin. The test process holds the pipe's one write end, close-on-exec, so no other
// child holds it. When the test process dies, by SIGKILL or a -timeout panic, the pipe ends with no
// word and the reaper kills the group. On a normal end the word is written while the child is
// unreaped, and the reaper exits.
type tree struct {
	cmd    *exec.Cmd //nolint:forbidigo // cli.process.1: the child Start or Rerun starts, handed here
	reaper *exec.Cmd //nolint:forbidigo // cli.process.1: /bin/sh, which testkit, importing no runner, starts itself
	word   *os.File  // the pipe's write end, the test process's alone

	mu   sync.Mutex
	gone bool // the child has exited and may be reaped: its group's id may soon be another's
}

// newTree makes cmd's child the leader of a group of its own, killed by its context's end, and starts
// the reaper that will kill the group if the test process dies.
func newTree(cmd *exec.Cmd) (*tree, error) { //nolint:forbidigo // cli.process.1: as tree's cmd
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	deathSignal(cmd.SysProcAttr)
	t := &tree{cmd: cmd}
	cmd.Cancel = t.end
	r, w, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("the reaper's pipe: %w", err)
	}
	t.word = w
	t.reaper = exec.Command("/bin/sh", "-c", reaperScript) //nolint:noctx,forbidigo // cli.process.1: as tree's reaper; it ends by its pipe, which ends with this process at the latest
	t.reaper.Stdin, t.reaper.Dir, t.reaper.Env = r, "/", []string{}
	t.reaper.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = t.reaper.Start()
	_ = r.Close() //nolint:errcheck // the reaper holds its own copy of the read end
	if err != nil {
		_ = w.Close() //nolint:errcheck // nothing reads the pipe
		return nil, fmt.Errorf("starting the reaper: %w", err)
	}
	return t, nil
}

// started gives the reaper the started child's group, by the check killGroup makes: a pid it refuses is
// its error, and the reaper is given nothing.
func (t *tree) started(p *os.Process) error {
	return killGroupBy(func(group int, _ syscall.Signal) error {
		if _, err := fmt.Fprintln(t.word, strconv.Itoa(-group)); err != nil {
			return fmt.Errorf("giving the reaper the group %d: %w", -group, err)
		}
		return nil
	}, p.Pid)
}

// end kills the child's group, unless the child has exited and may be reaped, which is
// os.ErrProcessDone. It is cmd's Cancel, which os/exec may call after its Wait reaped the child.
func (t *tree) end() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gone || t.cmd.Process == nil || t.cmd.Process.Pid <= 0 {
		return os.ErrProcessDone
	}
	return killGroup(t.cmd.Process.Pid)
}

// kill is Running.Kill's end: the group's kill.
func (t *tree) kill(*os.Process) error { return t.end() }

// exited waits until the child has exited, leaving it unreaped. With endLeft it then kills the group,
// what the child left in it, while the child's unreaped id still holds the group's, so no other group
// can have taken it. Then it marks the child gone, so no kill is sent once Wait may reap it, and lets
// the reaper go while the group's id is still the child's.
func (t *tree) exited(endLeft bool) error {
	pid := t.cmd.Process.Pid
	err := exitedUnreaped(pid)
	if endLeft && err == nil {
		// ESRCH, and EPERM on macOS, is a group with no process left the test may signal, the child
		// unreaped alone: a group with one is sent the kill and gives no error.
		if kerr := killGroup(pid); kerr != nil && !errors.Is(kerr, syscall.ESRCH) && !errors.Is(kerr, syscall.EPERM) {
			err = fmt.Errorf("killing what the child %d left in its group: %w", pid, kerr)
		}
	}
	t.mu.Lock()
	t.gone = true
	t.mu.Unlock()
	return errors.Join(err, t.release(true))
}

// close lets the reaper go, with no word if the child never started: then it has no group to kill.
func (t *tree) close() error { return t.release(false) }

// release ends the pipe, with the word when said, and waits for the reaper. Only the first call does.
func (t *tree) release(say bool) error {
	if t.word == nil {
		return nil
	}
	var err error
	if say {
		_, err = t.word.WriteString("\n")
	}
	err = errors.Join(err, t.word.Close())
	t.word = nil
	if werr := t.reaper.Wait(); werr != nil {
		err = errors.Join(err, fmt.Errorf("the reaper: %w", werr))
	}
	return err
}
