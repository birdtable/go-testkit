package testkit

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/go-testkit/internal/homevars"
)

// eachRole is every Role, in order.
func eachRole() []Role { return []Role{Home, Config, State, Data, Cache, Runtime, Temp} }

// roleVars is the variables the doc of Role says a program on goos finds r by, written out here so that
// the table the code reads is held to it. HOMEDRIVE and HOMEPATH, which hold a half each, are apart.
func roleVars(goos string, r Role) []string {
	if goos == "windows" {
		return map[Role][]string{
			Home:    {"HOME", "USERPROFILE"},
			Config:  {"XDG_CONFIG_HOME", "APPDATA", "LOCALAPPDATA"},
			State:   {"XDG_STATE_HOME", "LOCALAPPDATA"},
			Data:    {"XDG_DATA_HOME", "LOCALAPPDATA"},
			Cache:   {"XDG_CACHE_HOME", "LOCALAPPDATA"},
			Runtime: {"XDG_RUNTIME_DIR", "LOCALAPPDATA"},
			Temp:    {"TMPDIR", "TMP", "TEMP"},
		}[r]
	}
	return map[Role][]string{
		Home:    {"HOME"},
		Config:  {"XDG_CONFIG_HOME"},
		State:   {"XDG_STATE_HOME"},
		Data:    {"XDG_DATA_HOME"},
		Cache:   {"XDG_CACHE_HOME"},
		Runtime: {"XDG_RUNTIME_DIR"},
		Temp:    {"TMPDIR", "TMP", "TEMP"},
	}[r]
}

// refusal is the message f fails the test of ft with, empty where it does not fail it.
func refusal(ft *fatalTB, f func()) string {
	ft.msg = ""
	var wg sync.WaitGroup
	wg.Go(f)
	wg.Wait()
	return ft.msg
}

// foldersOf is each role's folder in e, read without giving one out.
func foldersOf(e *Env) []string { return slices.Clone(e.dirs) }

// TestChildEnvGivesAChildEachRolesFolder: a child started with an Env whose state folder is a ShortDir
// finds, by each variable of each role on this system, the folder Dir names for the role, and Getenv
// gives the value the child has. The home and the temp folder are there. Each variable is in Environ
// once, the caller's own pair last, and the rest is as Clean gives it.
//
// What it costs when this fails: a test writes a program's settings where the program does not look, or
// the program reads and writes the folders of the run, and a test of it passes on what another test left.
func TestChildEnvGivesAChildEachRolesFolder(t *testing.T) {
	t.Parallel()
	if deepHostRefuses(t) {
		return
	}
	e := ChildEnv(t)
	short := ShortDir(t)
	e.Set(State, short)
	environ := e.Environ("TESTKIT_CHILDENV_ROW=given")
	got := child(t, environ)
	if dir := e.Dir(State); dir != short {
		t.Errorf("Dir(State) is %s after a Set of %s", dir, short)
	}
	rest, clean := byName(environ), byName(Clean(os.Environ()))
	for _, r := range eachRole() {
		dir := e.Dir(r)
		for _, k := range roleVars(homevars.Here, r) {
			if got[k] != dir || e.Getenv(k) != dir {
				t.Errorf("role %d: the child has %s=%q and Getenv gives %q, want Dir's %s", r, k, got[k], e.Getenv(k), dir)
			}
			delete(rest, k)
			delete(clean, k)
		}
	}
	for _, r := range []Role{Home, Temp} {
		if fi, err := os.Stat(e.Dir(r)); err != nil || !fi.IsDir() {
			t.Errorf("role %d: %s is not a folder that is there: %v", r, e.Dir(r), err)
		}
	}
	if halves := homevars.Halves(homevars.Here); len(halves) == 2 {
		if p := got[halves[0]] + got[halves[1]]; p != e.Dir(Home) {
			t.Errorf("the child has %v joined as %q, want the home %s", halves, p, e.Dir(Home))
		}
		for _, k := range halves {
			delete(rest, k)
			delete(clean, k)
		}
	}
	clean["TESTKIT_CHILDENV_ROW"] = "given"
	if !maps.Equal(rest, clean) {
		t.Errorf("Environ, the roles' variables aside, is\n%q\nwant Clean's and the caller's pair\n%q", rest, clean)
	}
	seen := map[string]bool{}
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if seen[k] {
			t.Errorf("Environ holds %s twice", k)
		}
		seen[k] = true
	}
	if last := environ[len(environ)-1]; last != "TESTKIT_CHILDENV_ROW=given" {
		t.Errorf("Environ ends with %q, want the caller's pair", last)
	}
}

// TestASetHomeTakesTheRolesBeneathItAlong: on each system's table, the roles beneath the home are where
// a program looks on a new machine, and a Set of Home puts each at the same place beneath the new one.
// The temp folder stays, and off Windows the runtime folder. IsSet says the home alone was set.
//
// What it costs when this fails: a test that plays a second machine reads and writes the first one's
// settings, and passes on them.
func TestASetHomeTakesTheRolesBeneathItAlong(t *testing.T) {
	t.Parallel()
	if deepHostRefuses(t) {
		return
	}
	for goos, at := range map[string][]string{
		"linux":   {"", ".config", ".local/state", ".local/share", ".cache"},
		"windows": {"", "AppData/Local", "AppData/Local", "AppData/Local", "AppData/Local", "AppData/Local"},
	} {
		e := envOf(t, goos)
		before := foldersOf(e)
		home := t.TempDir()
		for _, h := range []string{before[0], home} {
			if h == home {
				e.Set(Home, home)
			}
			for i, dir := range foldersOf(e) {
				want := before[i]
				if i < len(at) {
					want = filepath.Join(h, filepath.FromSlash(at[i]))
				}
				if dir != want {
					t.Errorf("%s: role %d is at %s with the home %s, want %s", goos, i+1, dir, h, want)
				}
			}
		}
		for _, r := range eachRole() {
			if e.IsSet(r) != (r == Home) {
				t.Errorf("%s: IsSet(%d) is %v after a Set of the home alone", goos, r, e.IsSet(r))
			}
		}
	}
}

// TestSetMovesNoRoleThatSharesTheFolderWithoutAWord: for each two of the roles Windows keeps in one
// folder, by its table on every system, a Set of one is refused once the other was set to another
// folder, or given out by Dir or by Getenv of LOCALAPPDATA, and moves nothing; a Set to the same folder
// passes, and IsSet then says both were set. On every other system's table each Set moves its own role
// alone.
//
// What it costs when this fails: on Windows a test's settings are written to a folder its program no
// longer looks in, and the program runs on its defaults with no word of it.
func TestSetMovesNoRoleThatSharesTheFolderWithoutAWord(t *testing.T) {
	t.Parallel()
	if deepHostRefuses(t) {
		return
	}
	one, other := t.TempDir(), t.TempDir()
	five := []Role{Config, State, Data, Cache, Runtime}
	for _, held := range five {
		for _, moved := range five {
			if held == moved {
				continue
			}
			for _, row := range []struct {
				how, says string
				hold      func(*Env)
			}{
				{"set", "which was set", func(e *Env) { e.Set(held, one) }},
				{"given by Dir", "which was given out", func(e *Env) { e.Dir(held) }},
				{"given by Getenv", "which was given out", func(e *Env) { e.Getenv("LOCALAPPDATA") }},
			} {
				ft := &fatalTB{TB: t}
				e := envOf(ft, "windows")
				row.hold(e)
				before := foldersOf(e)
				if msg := refusal(ft, func() { e.Set(moved, other) }); !strings.Contains(msg, row.says) || !slices.Equal(foldersOf(e), before) {
					t.Errorf("windows: role %d %s, then role %d set elsewhere: refused with %q, folders %q, want it to say %q and %q", held, row.how, moved, msg, foldersOf(e), row.says, before)
				}
				if msg := refusal(ft, func() { e.Set(moved, before[held-1]) }); msg != "" {
					t.Errorf("windows: role %d %s, then role %d set to the same folder: refused with %q", held, row.how, moved, msg)
				}
				if !e.IsSet(held) || !e.IsSet(moved) || e.IsSet(Home) || e.IsSet(Temp) {
					t.Errorf("windows: after a Set of role %d, IsSet is %v for it, %v for role %d, %v for the home and %v for temp", moved, e.IsSet(moved), e.IsSet(held), held, e.IsSet(Home), e.IsSet(Temp))
				}
			}
			ft := &fatalTB{TB: t}
			e := envOf(ft, "linux")
			want := foldersOf(e)
			want[moved-1] = other
			e.Dir(held)
			if msg := refusal(ft, func() { e.Set(moved, other) }); msg != "" || !slices.Equal(foldersOf(e), want) || e.IsSet(held) || !e.IsSet(moved) {
				t.Errorf("linux: role %d given out, then role %d set: %q, folders %q, want %q", held, moved, msg, foldersOf(e), want)
			}
		}
	}
}

// TestSetRefusesTheHomeOnceAnotherRoleIsHeld: on each system's table a Set of Home is refused, and moves
// nothing, once any other role was set, or the folder of any but Temp was given out by Dir or Getenv,
// and says to set the home first or make a second ChildEnv. It passes after a first Set of Home, after
// Environ, and after Dir of Home or Temp.
//
// What it costs when this fails: a test that plays two machines shares a settings folder between them on
// Windows alone, and stays green.
func TestSetRefusesTheHomeOnceAnotherRoleIsHeld(t *testing.T) {
	t.Parallel()
	if deepHostRefuses(t) {
		return
	}
	dir, home := t.TempDir(), t.TempDir()
	for _, goos := range []string{"linux", "windows"} {
		for _, r := range eachRole() {
			for _, row := range []struct {
				how    string
				hold   func(*Env)
				passes bool
			}{
				{"set", func(e *Env) { e.Set(r, dir) }, r == Home},
				{"given by Dir", func(e *Env) { e.Dir(r) }, r == Home || r == Temp},
				{"given by Getenv", func(e *Env) { e.Getenv(roleVars(goos, r)[0]) }, r == Home || r == Temp},
				{"in Environ alone", func(e *Env) { e.Environ() }, true},
			} {
				ft := &fatalTB{TB: t}
				e := envOf(ft, goos)
				row.hold(e)
				before := foldersOf(e)
				msg := refusal(ft, func() { e.Set(Home, home) })
				switch {
				case row.passes:
					if msg != "" || e.dirs[0] != home {
						t.Errorf("%s: role %d %s, then the home set: refused with %q, the home %s, want it moved to %s", goos, r, row.how, msg, e.dirs[0], home)
					}
				case !strings.Contains(msg, "set the home first") || !strings.Contains(msg, "second ChildEnv") || !slices.Equal(foldersOf(e), before):
					t.Errorf("%s: role %d %s, then the home set: refused with %q, folders %q, want it refused with the way out, and %q", goos, r, row.how, msg, foldersOf(e), before)
				}
			}
		}
	}
}

// TestEnvRefusesWhatWouldNotReachTheChild: Set refuses an empty and a relative folder; Set, Dir and
// IsSet refuse a number that is no Role; and Environ refuses a pair for each variable of a role,
// HOMEDRIVE and HOMEPATH on Windows among them, there in any case, naming the variable.
//
// What it costs when this fails: a program reads the folder as none and falls back to another, or a pair
// moves a folder that Dir still names, and the test looks where its program never wrote.
func TestEnvRefusesWhatWouldNotReachTheChild(t *testing.T) {
	t.Parallel()
	if deepHostRefuses(t) {
		return
	}
	ft := &fatalTB{TB: t}
	e := ChildEnv(ft)
	before := foldersOf(e)
	dir := t.TempDir()
	for _, bad := range []string{"", ".", filepath.Join("state", "app")} {
		if msg := refusal(ft, func() { e.Set(State, bad) }); !strings.Contains(msg, "not an absolute path") {
			t.Errorf("Set(State, %q): refused with %q, want it to say the path is not absolute", bad, msg)
		}
	}
	for _, r := range []Role{-1, 0, Temp + 1} {
		for name, f := range map[string]func(){
			"Set":   func() { e.Set(r, dir) },
			"Dir":   func() { e.Dir(r) },
			"IsSet": func() { e.IsSet(r) },
		} {
			if msg := refusal(ft, f); !strings.Contains(msg, "Env."+name) || !strings.Contains(msg, "no Role") {
				t.Errorf("%s of Role(%d): refused with %q, want it to name the method and say it is no Role", name, r, msg)
			}
		}
	}
	for _, k := range slices.Concat(homes(), homevars.Halves(homevars.Here)) {
		if msg := refusal(ft, func() { e.Environ("A=b", k+"="+dir) }); !strings.Contains(msg, "a pair for "+k) {
			t.Errorf("Environ with a pair for %s: refused with %q, want it to name the variable", k, msg)
		}
		low := strings.ToLower(k)
		if msg := refusal(ft, func() { e.Environ(low + "=" + dir) }); (msg != "") != namesFoldHere {
			t.Errorf("Environ with a pair for %s: refused with %q, and this system reads names folded: %v", low, msg, namesFoldHere)
		}
	}
	if !slices.Equal(foldersOf(e), before) {
		t.Errorf("the folders after the refusals are %q, want %q", foldersOf(e), before)
	}
}

// TestTwoChildEnvsShareNoFolderAndEachEndsWithItsTest: the Envs of two tests have no folder in common,
// and the end of one test removes the folders made for its own and leaves the other's.
//
// What it costs when this fails: two programs meant as two machines meet in one folder, or every run
// leaves folders behind in /tmp or the account's temporary folder.
func TestTwoChildEnvsShareNoFolderAndEachEndsWithItsTest(t *testing.T) {
	t.Parallel()
	if deepHostRefuses(t) {
		return
	}
	end := func(ct *cleanupTB) {
		for _, f := range slices.Backward(ct.cleanups) {
			f()
		}
		ct.cleanups = nil
	}
	first, second := &cleanupTB{TB: t}, &cleanupTB{TB: t}
	t.Cleanup(func() { end(first); end(second) })
	one, two := foldersOf(ChildEnv(first)), foldersOf(ChildEnv(second))
	for i, dir := range one {
		if slices.Contains(two, dir) {
			t.Errorf("role %d of one test is %s, a folder of the other's too", i+1, dir)
		}
	}
	end(first)
	for _, r := range []Role{Home, Temp} {
		if _, err := os.Lstat(one[r-1]); !os.IsNotExist(err) {
			t.Errorf("%s after its test's end: %v, want it gone", one[r-1], err)
		}
		if _, err := os.Lstat(two[r-1]); err != nil {
			t.Errorf("%s after the other test's end: %v, want it there", two[r-1], err)
		}
	}
}
