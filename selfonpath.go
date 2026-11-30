package testkit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// SelfOnPath links the running test binary into <own>/bin as name (name+".exe" on Windows)
// and puts that folder first on PATH for the tests and for Clean's children.
//
// <own> is the folder Isolate made, so restore removes the link with it and puts the run's PATH back.
// Under Main or Isolate a name that is not one file name (empty, ".", "..", or holding a separator)
// is their error, as is a link the system refuses, as Windows does with Developer Mode off: no test
// runs. Build and BuildAt refuse it, naming it, as they make no folder of their own.
func SelfOnPath(name string) Option {
	return func(c *conf) { c.self = append(c.self, name) }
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
