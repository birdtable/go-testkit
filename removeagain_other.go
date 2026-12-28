//go:build !windows

package testkit

// passing is false off Windows, where a file another process has open is removed all the same, so no
// wait ends a refusal.
func passing(error) bool { return false }
