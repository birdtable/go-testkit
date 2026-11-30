//go:build linux && (mips || mipsle)

package fake

// pidfdOpen is pidfd_open's number in the o32 table, 4000 past the generic one.
const pidfdOpen = 4434
