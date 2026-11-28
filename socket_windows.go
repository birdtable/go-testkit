package testkit

import "syscall"

// closeSocket closes bindSocket's socket on Windows by closesocket: Winsock's socket is not a handle
// CloseHandle may close, as syscall.Close does, and only closesocket releases its state.
func closeSocket(fd syscall.Handle) error { return syscall.Closesocket(fd) }
