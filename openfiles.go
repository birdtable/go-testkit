package testkit

import (
	"reflect"
	"sync"
	"testing"
)

// NoOpenFiles fails t, when the test ends, for each file or folder under dir that this process still
// holds open, dir itself among them. Call it right after the folder is made: cleanups run last
// registered first, so a call made after t.TempDir() runs before that folder's removal, and after
// every close the test deferred or registered later.
//
// On Linux and macOS it lists this process's descriptors and reports each entry under dir whose
// device and inode a descriptor holds, by its path and the descriptor's number, so a path through a
// link is matched as surely as a plain one. On Windows it reads nothing: there the removal of the
// folder is the check, since Windows refuses to remove a file a handle holds and testing fails a test
// whose TempDir cannot be removed. So for a t.TempDir folder a leak fails the test on all three.
//
// It does not see, on any system, a file removed while still open, a descriptor a child process
// holds, or a handle of another process. A dir that cannot be walked when the test ends fails t with
// the error, as does a descriptor list that cannot be read; a dir that is no longer there reports
// nothing.
func NoOpenFiles(t testing.TB, dir string) {
	t.Helper()
	t.Cleanup(func() {
		t.Helper()
		reportOpen(t, dir)
	})
}

// TempDir is t.TempDir with NoOpenFiles' look on it: a new folder, removed with t, that fails t when
// this process still holds a file or folder open under it. testing removes all of a test's folders at
// one place, set by the first of them, so TempDir looks once a test, over every folder it gave t, at
// the place of t's first folder from testkit: TempDir's, or one that Link, Links, HardLink, HoldRead,
// KeepsModes, Modes or Isolated makes for itself. A close registered after that folder runs first, so
// it counts. Two limits: after a plain t.TempDir the look comes earlier than the removal, and a
// close registered between the two is not seen, so use TempDir for all of a test's folders. A
// testing.TB that wraps t counts as another test, so ask for all of a test's folders by the same one.
// A t that cannot be a map's key gets a look of its own for each folder, at that call. It sees what
// NoOpenFiles sees and no more.
func TempDir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	if keyed(t) {
		lookAtEnd(t, dir)
	} else {
		NoOpenFiles(t, dir)
	}
	return dir
}

// ownDir is t.TempDir for a folder testkit makes for itself. It holds the place of t's look, which
// is where testing will remove it, and is not looked at, so it turns no test red.
func ownDir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	if keyed(t) {
		lookAtEnd(t)
	}
	return dir
}

// look is one test's look to come: the folders TempDir gave it.
type look struct{ dirs []string }

// looks holds each test's look until it runs, under its lock, since a test's goroutines may call.
var looks = struct { //nolint:gochecknoglobals // one look a test, whichever call of testkit's comes first
	sync.Mutex
	of map[testing.TB]*look
}{of: map[testing.TB]*look{}}

// keyed is whether t can be a map's key: one that cannot would panic there.
func keyed(t testing.TB) bool {
	t.Helper()
	return reflect.ValueOf(t).Comparable()
}

// lookAtEnd adds dirs to t's look, and registers the look where t has none to come. It registers
// under the lock, so no call returns before the look has its place.
func lookAtEnd(t testing.TB, dirs ...string) {
	t.Helper()
	looks.Lock()
	defer looks.Unlock()
	l := looks.of[t]
	if l == nil {
		l = &look{}
		looks.of[t] = l
		t.Cleanup(func() {
			t.Helper()
			for _, dir := range l.end(t) {
				reportOpen(t, dir)
			}
		})
	}
	l.dirs = append(l.dirs, dirs...)
}

// end takes l out of looks, so a later call starts a new one, and is the folders to look at.
func (l *look) end(t testing.TB) []string {
	t.Helper()
	looks.Lock()
	defer looks.Unlock()
	if looks.of[t] == l {
		delete(looks.of, t)
	}
	return l.dirs
}
