// The trampolines to libSystem's waitid and proc_pid_rusage that peak_darwin.go imports by name, as
// nonetwork_darwin_arm64.s reaches sandbox_init.

#include "textflag.h"

TEXT libc_waitid_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_waitid(SB)
GLOBL	·libcWaitidTrampolineAddr(SB), RODATA, $8
DATA	·libcWaitidTrampolineAddr(SB)/8, $libc_waitid_trampoline<>(SB)

TEXT libc_proc_pid_rusage_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_proc_pid_rusage(SB)
GLOBL	·libcProcPidRusageTrampolineAddr(SB), RODATA, $8
DATA	·libcProcPidRusageTrampolineAddr(SB)/8, $libc_proc_pid_rusage_trampoline<>(SB)
