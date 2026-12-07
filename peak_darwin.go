package testkit

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// maxrssUnit is the bytes in a unit of a rusage's Maxrss: macOS gives it in bytes.
const maxrssUnit = 1

// waitid's arguments that syscall does not name, as sys/wait.h gives them: P_PID, and WEXITED with
// WNOWAIT, which waits for the exit and leaves the process unreaped.
const (
	pPID            = 1
	wExitedNoWait   = 0x04 | 0x20
	rusageInfoV4Num = 4 // RUSAGE_INFO_V4, the first flavor that holds ri_lifetime_max_phys_footprint
)

// rusageInfoV4 is struct rusage_info_v4, as sys/resource.h lays it out: a uuid and 35 uint64s, the 28
// from ri_user_time to ri_logical_writes, ri_lifetime_max_phys_footprint, and the 6 from
// ri_instructions to ri_runnable_time.
type rusageInfoV4 struct {
	uuid                     [16]byte
	before                   [28]uint64
	lifetimeMaxPhysFootprint uint64
	after                    [6]uint64
}

// syscall has neither waitid nor proc_pid_rusage, so each is called as nonetwork_darwin.go calls
// sandbox_init: imported from libSystem by name, reached by a trampoline in peak_darwin_*.s, and called
// by guardSyscall6.

//go:cgo_import_dynamic libc_waitid waitid "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_proc_pid_rusage proc_pid_rusage "/usr/lib/libSystem.B.dylib"

// The trampolines' addresses, set by peak_darwin_*.s.
var (
	libcWaitidTrampolineAddr        uintptr //nolint:gochecknoglobals // the assembly's name, set by it and read here alone
	libcProcPidRusageTrampolineAddr uintptr //nolint:gochecknoglobals // as above
)

// exitedUnreaped waits until the child pid has exited, by waitid with WNOWAIT, which leaves it
// unreaped, so its pid is still its own.
func exitedUnreaped(pid int) error {
	var info [13]uint64 // siginfo_t's 104 bytes, which waitid writes and nothing reads
	for {
		r, _, errno := guardSyscall6(libcWaitidTrampolineAddr, pPID, uintptr(pid), uintptr(unsafe.Pointer(&info)), wExitedNoWait, 0, 0) //nolint:gosec // G103, G115: waitid writes the siginfo_t by its address; a pid is positive
		if int32(r) == 0 {                                                                                                              //nolint:gosec // G115: a C int, returned in the register's low 32 bits
			return nil
		}
		if errno != syscall.EINTR {
			return fmt.Errorf("waiting for the child %d to exit: %w", pid, errno)
		}
	}
}

// footprintBeforeReap waits for p to exit, leaving it unreaped (exitedUnreaped), and reads its
// ri_lifetime_max_phys_footprint by proc_pid_rusage, which macOS answers for an exited process until its
// reap. A wait or read that fails, or a figure of 0, is -1.
func footprintBeforeReap(p *os.Process) int64 {
	if exitedUnreaped(p.Pid) != nil {
		return -1
	}
	var usage rusageInfoV4
	r, _, _ := guardSyscall6(libcProcPidRusageTrampolineAddr, uintptr(p.Pid), rusageInfoV4Num, uintptr(unsafe.Pointer(&usage)), 0, 0, 0) //nolint:errcheck,dogsled,gosec // its int is its whole answer; G103: it writes the struct by its address
	if int32(r) != 0 || usage.lifetimeMaxPhysFootprint == 0 {                                                                            //nolint:gosec // G115: as above
		return -1
	}
	return int64(usage.lifetimeMaxPhysFootprint) //nolint:gosec // G115: a footprint is far below 1<<63 bytes
}
