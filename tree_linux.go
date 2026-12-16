package testkit

import (
	"runtime"
	"syscall" //nolint:depguard // arch.ports.24: Linux's Pdeathsig, which testkit, importing none of birdtable's libraries, names itself, as nonetwork_linux.go does
)

// deathSignal has Linux send the child SIGKILL when the thread that started it ends: a second guard,
// beside the reaper, for the child alone, as Pdeathsig reaches no process the child started.
func deathSignal(attr *syscall.SysProcAttr) { attr.Pdeathsig = syscall.SIGKILL }

// lockThread holds the calling goroutine to its thread until the returned func is called. Pdeathsig
// follows the thread that started the child, not the process, so the child is started and waited for
// on one thread, which the runtime ends only when a goroutine locked to it exits: never this one.
func lockThread() func() {
	runtime.LockOSThread()
	return runtime.UnlockOSThread
}
