//go:build !windows

package testkit

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// holdPeak holds nothing here: the peak resident set size is in the child's own wait, its rusage,
// whose Maxrss is maxrssUnit bytes a unit. A figure of 0 is none the system gives, as no running
// program holds no memory, and is errors.ErrUnsupported.
func holdPeak(*os.Process) (func(*os.ProcessState) (int64, error), error) {
	return func(state *os.ProcessState) (int64, error) {
		usage, ok := state.SysUsage().(*syscall.Rusage)
		if !ok || usage == nil || usage.Maxrss <= 0 {
			return -1, fmt.Errorf("%w: the child's wait gave no peak resident set size on this system", errors.ErrUnsupported)
		}
		return int64(usage.Maxrss) * maxrssUnit, nil //nolint:unconvert // Maxrss is an int32 on some systems
	}, nil
}
