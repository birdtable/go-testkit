package fake

import (
	"os"
	"testing"
	"time"
)

// On Linux a stand-in whose pid namespace is not the one Program recorded, or whose namespace was not
// recorded, watches nothing, since the process id names another process there or none: the watch
// returns false at once, and the limit alone ends the stand-in.
//
// What it costs when this fails: a stand-in run in a containment's new pid namespace ends with the
// process that took its test's id there, or watches its own pid 1 and never ends by it.
func TestAStandInInAnotherPidNamespaceWatchesNothing(t *testing.T) {
	t.Parallel()
	if namespace() == "" {
		t.Fatal("this process's pid namespace cannot be read from /proc/self/ns/pid")
	}
	for _, ns := range []string{"pid:[0]", ""} {
		// A watch of this process, which runs on: one that waits, or says it ended, is the bug.
		said := make(chan bool, 1)
		go func() { said <- waitFor(os.Getpid(), ns) }()
		select {
		case gone := <-said:
			if gone {
				t.Errorf("a watch from the namespace %q said the running test process ended", ns)
			}
		case <-time.After(childLimit):
			t.Errorf("a watch from the namespace %q waited on the test process for %s", ns, childLimit)
		}
	}
}
