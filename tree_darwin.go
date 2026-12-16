package testkit

import "syscall" //nolint:depguard // arch.ports.24: the SysProcAttr tree_unix.go sets, as there

// deathSignal sets nothing: macOS has no Pdeathsig, and the reaper alone ends a group whose test
// process died.
func deathSignal(*syscall.SysProcAttr) {}
