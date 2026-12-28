//go:build !windows

package testkit

import (
	"errors"
	"strings"
	"testing"
)

// Off Windows, which alone has Job Objects, OutsideJobs fails its test, never a skip, with a reason that
// holds errors.ErrUnsupported's text, and starts nothing.
//
// What it costs when this fails: a test of what code does outside every job reads as passed, or as
// skipped for a reason nobody sees, on a system where it proved nothing.
func TestOutsideJobsFailsItsTestOffWindows(t *testing.T) {
	t.Parallel()
	on := false
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		on = OutsideJobs(tb)
	})
	if on || r.skipped != "" || !strings.Contains(r.failed, errors.ErrUnsupported.Error()) {
		t.Errorf("OutsideJobs: went on %v, skipped %q, failed %q; want a failure that holds %q", on, r.skipped, r.failed, errors.ErrUnsupported)
	}
}
