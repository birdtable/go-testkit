//go:build !linux

package testkit

import "testing"

// startFloor is 0: only Linux carries a parent's peak into a child's figure.
func startFloor(*testing.T) int64 { return 0 }
