package testkit

import (
	"fmt"
	"io"
	"os"
	"time"
)

// removal is how removeOwn waits out a refusal that passing says a moment can end: the wait before each
// try, how it waits, and where it says so. A test gives a sleep and a writer of its own.
type removal struct {
	waits []time.Duration
	sleep func(time.Duration)
	said  io.Writer
}

// newRemoval is the removal of every run: eight tries, whose waits grow and are 10 s in all.
func newRemoval() removal {
	return removal{
		waits: []time.Duration{
			50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond,
			800 * time.Millisecond, 1600 * time.Millisecond, 3200 * time.Millisecond, 3650 * time.Millisecond,
		},
		sleep: time.Sleep,
		said:  os.Stderr, //nolint:forbidigo // cli.errors.3: Main has no writer to hand, and the run's log is where a person reads that a file was still held
	}
}

// remove removes own, and while the refusal is one passing says a moment can end, waits and removes
// again until waits is spent. The refusal it waits out and the end are said, each with the system's error,
// which names the file; removeOwn's own first is not. Any other error is returned at once, with no wait.
func (r removal) remove(own string) error {
	err := os.RemoveAll(own)
	if !passing(err) {
		return err //nolint:wrapcheck // removeOwn's own removal, whose error names the file
	}
	var bound time.Duration
	for _, w := range r.waits {
		bound += w
	}
	r.say("the removal of the run's own folder was refused, and is tried again for %s: %v", bound, err)
	first, start, tries := err, time.Now(), 0
	for _, w := range r.waits {
		r.sleep(w)
		tries++
		if err = os.RemoveAll(own); !passing(err) {
			break
		}
	}
	took := time.Since(start).Round(time.Millisecond)
	if err != nil {
		r.say("the run's own folder was not removed, by %d more tries in %s: %v", tries, took, err)
		return err //nolint:wrapcheck // as above
	}
	r.say("the run's own folder was removed, by %d more tries in %s, after the refusal: %v", tries, took, first)
	return nil
}

// say writes one line of the removal. A write that fails changes nothing: the removal's own error is
// the one Main returns.
func (r removal) say(format string, args ...any) {
	_, _ = fmt.Fprintf(r.said, "testkit: "+format+"\n", args...) //nolint:errcheck // as the doc says: the removal's own error is the one returned
}
