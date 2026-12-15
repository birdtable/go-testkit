package testkit

import (
	"strings"
	"testing"
)

// progDeathSignal prints the signal its parent's death sends it, by PR_GET_PDEATHSIG.
const progDeathSignal = `package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

func main() {
	var sig int32
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_GET_PDEATHSIG, uintptr(unsafe.Pointer(&sig)), 0); errno != 0 {
		fmt.Println("prctl:", errno)
		return
	}
	fmt.Println(sig)
}
`

// TestAStartedProgramDiesWithTheTestProcessOnLinux: on Linux a started program is sent SIGKILL when
// the test process's thread that started it dies, a second guard beside the reaper, which ends the
// program even when the reaper itself was killed.
//
// What it costs when this fails: a test binary killed with its reaper, as a cgroup's kill does,
// leaves the program it started running.
func TestAStartedProgramDiesWithTheTestProcessOnLinux(t *testing.T) {
	t.Parallel()
	r, err := Build(plantProgram(t, progDeathSignal)).Start(bounded(t))
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Code != 0 || strings.TrimSpace(res.Stdout) != "9" {
		t.Errorf("the program's death signal: code %d, %q; want 9, SIGKILL\n%s", res.Code, res.Stdout, res.Stderr)
	}
}
