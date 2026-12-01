package testkit

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// The access K32GetProcessMemoryInfo needs, which syscall does not name.
const (
	processQueryLimitedInformation = 0x1000
	processVMRead                  = 0x10
)

// processMemoryCounters is PROCESS_MEMORY_COUNTERS, as psapi.h lays it out.
type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

// holdPeak opens a handle of its own on the child, before Wait closes os.Process's, so the process's
// figures can still be read once it has ended; its read gives the child's peak working set and closes
// the handle. Until Wait, os.Process holds the child, so its id names no later process. A handle that
// cannot be opened, a read that fails, or a figure of 0 is errors.ErrUnsupported, with the reason.
// K32GetProcessMemoryInfo is kernel32's, a KnownDLL, which Windows loads from its own system folder.
func holdPeak(p *os.Process) (func(*os.ProcessState) (int64, error), error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation|processVMRead, false, uint32(p.Pid)) //nolint:gosec // G115: a process id is a DWORD
	if err != nil {
		return nil, fmt.Errorf("%w: the child could not be held to read its peak working set: %w", errors.ErrUnsupported, err)
	}
	return func(*os.ProcessState) (int64, error) {
		defer syscall.CloseHandle(h) //nolint:errcheck // a handle only read
		counters := processMemoryCounters{cb: uint32(unsafe.Sizeof(processMemoryCounters{}))}
		ok, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo").Call(uintptr(h),
			uintptr(unsafe.Pointer(&counters)), uintptr(counters.cb)) //nolint:gosec // G103: the call writes the struct Windows defines by its address
		if ok == 0 {
			return -1, fmt.Errorf("%w: the child's peak working set could not be read: %w", errors.ErrUnsupported, err)
		}
		if counters.peakWorkingSetSize == 0 {
			return -1, fmt.Errorf("%w: Windows gave no peak working set for the ended child", errors.ErrUnsupported)
		}
		return int64(counters.peakWorkingSetSize) / 1024, nil //nolint:gosec // G115: a working set is far below 1<<63 bytes
	}, nil
}
