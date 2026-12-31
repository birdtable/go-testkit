package testkit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// endTB is a recorder that holds its cleanups until end runs them, the last first. Its TempDir is one
// folder, whose removal is registered at the first call, as testing's is.
type endTB struct {
	*recorder
	temp     string
	cleanups []func()
}

func (e *endTB) Cleanup(f func()) { e.cleanups = append(e.cleanups, f) }

func (e *endTB) TempDir() string {
	if e.temp == "" {
		dir, err := os.MkdirTemp(e.recorder.TempDir(), "end")
		if err != nil {
			e.Fatalf("the folder could not be made: %v", err)
		}
		e.temp = dir
		e.Cleanup(func() {
			if err := os.RemoveAll(dir); err != nil {
				e.Errorf("removal: %v", err)
			}
		})
	}
	return e.temp
}

func (e *endTB) end() {
	for _, f := range slices.Backward(e.cleanups) {
		f()
	}
}

// A link whose target was not there when it was made, and is a folder when the test ends, fails the
// test, naming both; a link to nothing, to a file made later or to a folder there already does not.
// The links are under the test's own temp folder, so the look comes before its removal.
//
// What it costs when this fails: a link made before its folder is green on Linux and macOS and the
// wrong kind on Windows, red there in some runs and not others.
func TestALinkMadeBeforeItsFolderFailsTheTestAtItsEnd(t *testing.T) {
	t.Parallel()
	Links(t)
	mkdir := func(p string) error { return os.Mkdir(p, 0o700) }
	write := func(p string) error { return os.WriteFile(p, nil, 0o600) }
	nothing := func(string) error { return nil }
	for _, c := range []struct {
		name     string
		relative bool
		before   func(target string) error
		after    func(target string) error
		fails    bool
	}{
		{name: "a folder made later", before: nothing, after: mkdir, fails: true},
		{name: "a folder made later, by a relative text", relative: true, before: nothing, after: mkdir, fails: true},
		{name: "nothing ever there", before: nothing, after: nothing},
		{name: "a file made later", before: nothing, after: write},
		{name: "a folder there already", before: mkdir, after: nothing},
		{name: "a folder there already, by a relative text", relative: true, before: mkdir, after: nothing},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var link, want string
			var end *endTB
			r := record(t, func(tb testing.TB) {
				tb.Helper()
				end = &endTB{recorder: tb.(*recorder)}
				dir := end.TempDir()
				target := filepath.Join(dir, "target")
				link = filepath.Join(dir, "links", "link")
				if err := os.Mkdir(filepath.Dir(link), 0o700); err != nil {
					end.Fatalf("%v", err)
				}
				if err := c.before(target); err != nil {
					end.Fatalf("%v", err)
				}
				text := target
				want = target
				if c.relative {
					text = filepath.Join("..", "target")
					want = filepath.Dir(link) + string(os.PathSeparator) + text
				}
				Link(end, text, link)
				if err := c.after(target); err != nil {
					end.Fatalf("%v", err)
				}
			})
			end.end()
			switch {
			case !c.fails && r.failed != "":
				t.Errorf("the test failed with %q, want no failure", r.failed)
			case c.fails && (!strings.Contains(r.failed, link) || !strings.Contains(r.failed, want) || !strings.Contains(r.failed, "make the target first")):
				t.Errorf("the test failed with %q, want the link %s, its target %s and \"make the target first\"", r.failed, link, want)
			}
		})
	}
}
