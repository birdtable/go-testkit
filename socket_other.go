//go:build !windows

package testkit

import "syscall"

// closeSocket closes bindSocket's socket off Windows, where a socket is a file descriptor.
func closeSocket(fd int) error { return syscall.Close(fd) }
