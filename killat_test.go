package testkit

import (
	"errors"
	"testing"
)

// markWord, with a folder after it, makes the helper leave a grandchild that holds its pipes, print
// killMarker on a line of its own once the grandchild is up, and hang until its parent ends it.
const markWord = "leave a grandchild and print the marker"

// killMarker is the line the helper's markWord case prints where RerunKillAt is to kill it.
const killMarker = "testkit: kill here"

// The marker is seen at a line's start alone, however the writes split it, and once it is whole.
//
// What it costs when this fails: a child is killed at a line that only holds the marker in its middle,
// as a log of it does, before it reached the point its test was to crash it at; or never killed, as its
// marker came in two writes.
func TestTheMarkerIsSeenAtALineStartAloneHoweverItsWritesSplitIt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		writes []string
		seen   bool
	}{
		"its own line":            {[]string{"=== RUN x\n", "mark\n"}, true},
		"the first line":          {[]string{"mark"}, true},
		"split across writes":     {[]string{"=== RUN x\nma", "r", "k\n"}, true},
		"a line it starts":        {[]string{"marked\n"}, true},
		"mid-line":                {[]string{"    log: mark\n"}, false},
		"mid-line across writes":  {[]string{"a", "mark\n"}, false},
		"its start alone":         {[]string{"mar\n", "k\n"}, false},
		"after a near miss":       {[]string{"mamark\n"}, false},
		"a later line after miss": {[]string{"mamark\nmark\n"}, true},
	} {
		a := atLine{marker: "mark", seen: make(chan struct{})}
		for _, w := range tc.writes {
			if n, err := a.Write([]byte(w)); n != len(w) || err != nil {
				t.Fatalf("%s: the write of %q took %d bytes, %v; want all and no error", name, w, n, err)
			}
		}
		if a.hit() != tc.seen {
			t.Errorf("%s: the writes %q saw the marker %t; want %t", name, tc.writes, a.hit(), tc.seen)
		}
	}
}

// An empty marker, or one with a newline or a carriage return, which no line starts with, is refused
// before a child starts, on every system.
//
// What it costs when this fails: a test whose marker can never match waits out its whole deadline, and
// reads as a child that never reached its crash point.
func TestRerunKillAtRefusesAMarkerNoLineCanStartWith(t *testing.T) {
	t.Parallel()
	for _, marker := range []string{"", "a\nb", "a\r", "\n"} {
		if out, err := RerunKillAt(bounded(t), testCap, marker, "hang"); !errors.Is(err, ErrRefused) || errors.Is(err, ErrNotKilled) || out != nil {
			t.Errorf("the marker %q: %v, printed %q; want ErrRefused and no child", marker, err, out)
		}
	}
}
