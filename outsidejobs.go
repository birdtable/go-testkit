package testkit

import "testing"

// outsideHelperWord makes a process of this binary OutsideJobs' helper, with its two pipes' ids after
// it. It is an argument and no variable, which a child of the test would inherit.
const outsideHelperWord = "testkit-outside-jobs-helper"

// outsideSecondWord makes a process of this binary OutsideJobs' second, with the asking account's SID
// after it; an argument, as outsideHelperWord is.
const outsideSecondWord = "testkit-outside-jobs-second"

// outsideAsker is the SID that args give OutsideJobs' second process, and whether they are its at all.
func outsideAsker(args []string) (string, bool) {
	if n := len(args); n > 2 && args[n-2] == outsideSecondWord {
		return args[n-1], true
	}
	return "", false
}

// OutsideJobs runs the calling test once more, in a second process of this test binary that no
// Windows Job Object holds, and fails t unless the test passed there: it is true in that process,
// where the test goes on, and false in the one that asked, where the test returns. So a test of what
// code does in no job opens with it:
//
//	if !testkit.OutsideJobs(t) {
//		return
//	}
//
// It is for Windows on a GitHub-hosted runner alone. Anywhere else it starts nothing and fails t with
// the reason, never a skip; off Windows the reason holds errors.ErrUnsupported's text. It reads the
// runner from GITHUB_ACTIONS and RUNNER_ENVIRONMENT, in the environment the process started in, so it
// needs Main and no Keep. That read keeps a developer's machine and a self-hosted runner from it by
// accident, since nothing there ends a process outside every job with the run; it holds nobody back.
// A subtest, and a test with no deadline (a benchmark, or -timeout 0), are refused too.
//
// Windows' own WMI starts the second process, by a helper, which is this binary too. The helper does
// what TestMain does before Main, in the environment and the folder WMI gives it, and then runs no
// test. The second process runs t's test alone, by its name, in t's folder and with the environment
// Clean gives, so what a Keep lets through reaches it as it reaches a Rerun's child, by a pipe that
// lets in this account alone. The run's own flags, -test.short or a package's, are not passed. In it
// OutsideJobs asks Windows whether any job holds the process, and fails t there if one does, or if the
// process is another account's than the test's that asked. The account alone is compared: not the
// elevation, the integrity level or the session. A containment given to Main, as package contain's
// Contain, makes a job, so the test fails: put such a test in a package without one.
//
// The test passed there when that process ended with code 0, which Main gives only where the test went
// on past OutsideJobs and ended neither failed nor skipped. A test that ends that process itself with
// code 0, by syscall.Exit, is past Main's check and counts as passed. What the process printed is
// logged and not read. It is ended before t's deadline, once it printed more than 4 MiB, and when the
// process that asked is gone; a process it started is not ended with it. Where the helper was killed
// first, the second process ends by its own -test.timeout, 10 s past t's deadline. Another process of
// this account, or an administrator, is not kept out of any of this.
func OutsideJobs(t testing.TB) bool {
	t.Helper()
	return outsideJobsHere(t)
}
