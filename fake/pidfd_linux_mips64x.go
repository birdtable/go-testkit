//go:build linux && (mips64 || mips64le)

package fake

// pidfdOpen is pidfd_open's number in the n64 table, 5000 past the generic one.
const pidfdOpen = 5434
