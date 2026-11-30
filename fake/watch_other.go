//go:build !darwin && !dragonfly && !freebsd && !netbsd && !openbsd && !linux && !windows

package fake

// waitFor is false at once: this system has no watch of a process the stand-in did not start, so its
// limit alone ends it.
func waitFor(int, string) bool { return false }

// namespace is the pid namespace of this process: Linux's alone, "" here.
func namespace() string { return "" }
