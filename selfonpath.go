package testkit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SelfOnPath links the running test binary into <own>/bin as name (name+".exe" on Windows)
// and puts that folder first on PATH for the tests and for Clean's children.
//
// <own> is the folder Isolate made, so restore removes the link with it and puts the run's PATH back.
// Under Main or Isolate a name that is not one file name (empty, ".", "..", or holding a separator)
// is their error, as is a link the system refuses, as Windows does with Developer Mode off: no test
// runs. Build and BuildAt refuse it, naming it, as they make no folder of their own.
//
// A start of name runs this test binary, so its TestMain branches, before Main, on the name it was
// started by, filepath.Base(os.Args[0]) without .exe: under name it does the stand-in's work and exits.
// A start that reaches Main would run the tests, the one that made it too, without an end. Main refuses
// it with an error where it can tell: by the link's full path, or by name with the link's folder on the
// PATH it was given, as on Clean's. For a fixed answer alone, package fake is simpler.
func SelfOnPath(name string) Option {
	return func(c *conf) { c.self = append(c.self, name) }
}

// selfBin is the folder beneath Isolate's that SelfOnPath links the test binary in.
const selfBin = "bin"

// linkedStart is Main's refusal of a process that was started by a link SelfOnPath made in a run above
// it, and nil where it cannot tell. arg0 is the name it was started by, and path the PATH it was given:
// a bare name is looked for in every folder of path, not the first that has it alone, and a path is read
// as it stands, so this binary started by its own path is no linked start, though a link has its name.
func linkedStart(arg0, path string) error {
	dirs, name := []string{filepath.Dir(arg0)}, filepath.Base(arg0)
	if name == arg0 {
		dirs = filepath.SplitList(path)
	}
	for _, d := range dirs {
		if filepath.Base(d) != selfBin || !strings.HasPrefix(filepath.Base(filepath.Dir(d)), ownPrefix) {
			continue
		}
		for _, f := range []string{filepath.Join(d, name), filepath.Join(d, name+exeSuffix)} {
			if linksSelf(f) {
				return fmt.Errorf("SelfOnPath linked this test binary as %s, and it was started by that name and reached Main, so no test ran: "+
					"branch in TestMain, before Main, on the name in os.Args[0], do the stand-in's work there and exit", f)
			}
		}
	}
	return nil
}

// linksSelf is whether f is a link to the running test binary.
func linksSelf(f string) bool {
	if _, err := os.Readlink(f); err != nil {
		return false
	}
	self, err := os.Executable()
	if err != nil {
		return false
	}
	this, err := os.Stat(self)
	if err != nil {
		return false
	}
	linked, err := os.Stat(f) //nolint:gosec // G703: the path this process was started by, stated alone and never opened
	return err == nil && os.SameFile(this, linked)
}

// selfOnPath makes the folder bin, links the running test binary there by link under each of names,
// and then puts bin first on PATH; with no names it does nothing. Each name is read as given and as
// the file it makes: one that is not one file name either way is refused before any link is made.
func selfOnPath(bin string, names []string, link func(target, link string) error) error {
	if len(names) == 0 {
		return nil
	}
	for _, n := range names {
		if !oneFileName(n) || !oneFileName(n+exeSuffix) {
			return fmt.Errorf("SelfOnPath was given %q, which is not one file name, so the test binary was put on PATH under no name", n)
		}
	}
	self, err := os.Executable()
	if err == nil {
		err = os.Mkdir(bin, 0o700)
	}
	if err != nil {
		return fmt.Errorf("SelfOnPath could not make %s for the test binary: %w", bin, err)
	}
	for i, n := range names {
		if slices.Contains(names[:i], n) {
			continue // a name given twice is linked once
		}
		f := filepath.Join(bin, n+exeSuffix)
		if err := link(self, f); err != nil {
			return fmt.Errorf("SelfOnPath could not link the test binary as %s, where %s it never can: %w", f, refusesLinks, err)
		}
	}
	path := bin
	if old := os.Getenv("PATH"); old != "" {
		path += string(os.PathListSeparator) + old
	}
	return os.Setenv("PATH", path)
}

// oneFileName says whether n names one file in the folder it is joined to: not empty, ".", "..",
// a path that leaves the folder, a name the system reserves, or one holding a separator. It reads n
// as given, so a suffix added after cannot make ".." one file name, as "...exe" is.
func oneFileName(n string) bool {
	return n != "." && filepath.IsLocal(n) && filepath.Base(n) == n
}
