//go:build linux && !mips && !mipsle && !mips64 && !mips64le

package fake

// pidfdOpen is pidfd_open's number in the generic table, which every Linux architecture but MIPS
// uses; Go's syscall package names none.
const pidfdOpen = 434
