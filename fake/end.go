package fake

import (
	"fmt"
	"sync"
	"time"
)

// ended starts the stderr line of a stand-in its test's end or its limit ended.
const ended = "fake: ended:"

// guard ends the stand-in, started at start, as f says: when the test process that placed it ends, and
// at the latest at its end. Each end takes ending first, as Main does, and never lets it go.
func guard(f file, start time.Time, ending *sync.Mutex) {
	end := ends(f, start)
	time.AfterFunc(time.Until(end), func() {
		quit(ending, fmt.Sprintf("its limit passed at %s", end.Format(time.RFC3339Nano)))
	})
	go func() {
		if waitFor(f.Parent, f.Namespace) {
			quit(ending, fmt.Sprintf("the test process %d that placed it ended", f.Parent))
		}
	}()
}

// ends is when a run of f started at start ends at the latest: its limit after start, or its test's
// deadline where that is sooner.
func ends(f file, start time.Time) time.Time {
	end := start.Add(time.Duration(f.Limit))
	if f.Deadline != 0 {
		if deadline := time.Unix(0, f.Deadline); deadline.Before(end) {
			return deadline
		}
	}
	return end
}
