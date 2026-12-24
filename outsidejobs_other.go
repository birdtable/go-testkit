//go:build !windows

package testkit

import (
	"errors"
	"testing"
)

// outsideJobsHere is OutsideJobs off Windows: it fails t and starts nothing.
func outsideJobsHere(t testing.TB) bool {
	t.Helper()
	t.Fatalf("testkit: OutsideJobs: only Windows has Job Objects, so nothing was started: %v", errors.ErrUnsupported)
	return false
}

// serveOutside and beginOutside do nothing off Windows: no process is OutsideJobs' helper or its second.
func serveOutside([]string) (int, bool, error) { return 0, false, nil }

func beginOutside([]string, []string) func(code int) error { return func(int) error { return nil } }
