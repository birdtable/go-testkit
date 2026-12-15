//go:build !linux

package testkit

// lockThread holds no thread off Linux, where no death signal follows the thread that started a child.
func lockThread() func() { return func() {} }
