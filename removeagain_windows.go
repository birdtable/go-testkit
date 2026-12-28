package testkit

import (
	"errors"
	"syscall" //nolint:depguard // arch.ports.24: Windows' error numbers, which testkit, importing none of birdtable's libraries, names itself
)

// The refusals of a removal that syscall does not name.
const (
	errSharingViolation = syscall.Errno(32)  // ERROR_SHARING_VIOLATION: another process has the file open
	errDirNotEmpty      = syscall.Errno(145) // ERROR_DIR_NOT_EMPTY: a removed file is there until its last handle closes
)

// passing is whether err is a refusal that can end when another process lets go of a file: in use,
// access denied, which is Windows' answer for a program that runs or a file already on its way out, or
// a folder not empty. Access denied is also its answer for a file this account may not remove, which
// no wait ends, so that removal fails after the waits and not at once.
func passing(err error) bool {
	return errors.Is(err, errSharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED) || errors.Is(err, errDirNotEmpty)
}
