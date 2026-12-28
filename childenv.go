package testkit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit/internal/homevars"
)

// Role is a folder a program looks for by what it keeps there, whatever variable names it on the
// system. An Env gives a child each of them:
//
//	Role     Every system but Windows  Windows
//	Home     HOME                      HOME, USERPROFILE, HOMEDRIVE and HOMEPATH
//	Config   XDG_CONFIG_HOME           LOCALAPPDATA, APPDATA and XDG_CONFIG_HOME
//	State    XDG_STATE_HOME            LOCALAPPDATA and XDG_STATE_HOME
//	Data     XDG_DATA_HOME             LOCALAPPDATA and XDG_DATA_HOME
//	Cache    XDG_CACHE_HOME            LOCALAPPDATA and XDG_CACHE_HOME
//	Runtime  XDG_RUNTIME_DIR           LOCALAPPDATA and XDG_RUNTIME_DIR
//	Temp     TMPDIR, TMP and TEMP      TMPDIR, TMP and TEMP
//
// So on Windows Config, State, Data, Cache and Runtime are one folder, and to move one is to move all
// five; elsewhere no two roles share a folder. A program that reads none of a role's variables is not
// moved by it: a macOS program that keeps its files in ~/Library reads the home alone.
type Role int

// The roles of a child's folders.
const (
	Home    Role = iota + 1 // the person's home
	Config                  // settings
	State                   // what a program keeps between its runs
	Data                    // what a program stores for the person
	Cache                   // what a program can make again
	Runtime                 // sockets
	Temp                    // temporary files
)

// Env is the environment of one child, its folders by role. ChildEnv makes one. It is for the one
// goroutine that runs its test, as a refusal ends that test.
type Env struct {
	t     testing.TB
	goos  string
	roles []homevars.Role // the system's; a Role's is at its number less one, as in each list below
	dirs  []string        // the folder of each
	hand  []bool          // whether Set named it
	given []bool          // whether Dir or Getenv gave it out
}

// ChildEnv is the environment for a child of t with folders of its own: a new home, a new runtime
// folder and a new temp folder, each a ShortDir, so t fails where ShortDir would fail it. The other
// roles are beneath the home, where a program looks on a new machine: .config, .local/state,
// .local/share and .cache, and on Windows AppData\Local for the five that share a folder, Runtime
// among them. Those are not made: a program makes its own, and a test that writes there first makes
// the folder it writes in.
//
// Two machines are two ChildEnv calls, which share no folder:
//
//	one := testkit.ChildEnv(t)
//	one.Set(testkit.State, testkit.ShortDir(t)) // the child puts a socket under it
//	conf := one.Dir(testkit.Config)             // where the child looks: write its settings there
//	cmd.Env = one.Environ("NO_COLOR=1")
//
//	two := testkit.ChildEnv(t) // a second machine
//	two.Set(testkit.Home, t.TempDir())
//
// On Windows Runtime is 14 bytes longer than a ShortDir, so a child that needs all of a ShortDir's
// room for its socket's path is given one by Set. Git's global configuration stays the one Isolate
// set, so a child's git reads no .gitconfig of the new home.
func ChildEnv(t testing.TB) *Env {
	t.Helper()
	return envOf(t, homevars.Here)
}

// envOf is ChildEnv with the roles of goos, so a test holds Windows' table on every system.
func envOf(t testing.TB, goos string) *Env {
	t.Helper()
	roles := homevars.Roles(goos)
	n := len(roles)
	e := &Env{t: t, goos: goos, roles: roles, dirs: make([]string, n), hand: make([]bool, n), given: make([]bool, n)}
	one := filepath.Join(os.TempDir(), "one-home")
	if err := os.MkdirAll(one, 0o700); err != nil {
		t.Fatal(err)
	}
	e.follow(one)
	for i, r := range roles {
		if r.At == "" {
			e.dirs[i] = ShortDir(t)
		}
	}
	return e
}

// follow makes home the home, and puts each role that has a place beneath it there.
func (e *Env) follow(home string) {
	for i, r := range e.roles {
		if r.At != "" && (e.dirs[i] == "" || Role(i+1) != Data) {
			e.dirs[i] = filepath.Join(home, filepath.FromSlash(r.At))
		}
	}
}

// at is r's place in e's lists. A number that is no role fails the test, naming the method fn.
func (e *Env) at(fn string, r Role) int {
	e.t.Helper()
	if r < Home || int(r) > len(e.roles) {
		e.t.Fatalf("testkit: Env.%s was given %d, which is no Role", fn, int(r))
	}
	return int(r) - 1
}

// shares is whether the roles at i and j are one folder on e's system: one variable names both.
func (e *Env) shares(i, j int) bool {
	return slices.ContainsFunc(e.roles[i].Vars, func(k string) bool { return slices.Contains(e.roles[j].Vars, k) })
}

// Set makes dir the folder of r, and of each role that shares r's on this system. It does not make the
// folder. No role moves another without a word, so Set fails the test, and moves nothing, where:
//   - dir is not absolute, as a program reads such a value as none;
//   - r shares its folder, as it can on Windows alone, with a role that Set gave another folder, or
//     whose folder Dir or Getenv gave out;
//   - r is Home and any other role was set, or the folder of any other but Temp was given out, as
//     the rest would follow the home on one system and not on another. This holds on every system:
//     set the home first, or make a second ChildEnv for a second machine.
//
// Environ gives no folder out, so on Windows a role set after a child has run may move others that the
// child used, by the table at Role.
func (e *Env) Set(r Role, dir string) {
	e.t.Helper()
	at := e.at("Set", r)
	name := e.roles[at].Name
	if !filepath.IsAbs(dir) {
		e.t.Fatalf("testkit: Env.Set of the %s folder was given %q, which is not an absolute path", name, dir)
	}
	dir = filepath.Clean(dir)
	for i, o := range e.roles {
		how := "was given out by Dir or Getenv"
		if e.hand[i] {
			how = "was set"
		}
		switch {
		case i == at || !e.hand[i] && !e.given[i]:
		case r == Home && (e.hand[i] || Role(i+1) != Temp):
			e.t.Fatalf("testkit: Env.Set of the home folder comes after the %s folder %s: set the home first, or make a second ChildEnv for a second machine", o.Name, how)
		case e.shares(at, i) && e.dirs[i] != dir:
			e.t.Fatalf("testkit: Env.Set of the %s folder to %s would move the %s folder, which %s as %s: the two are one folder on this system, so give them one, before Dir or Getenv gives it out", name, dir, o.Name, how, e.dirs[i])
		}
	}
	if r == Home {
		e.follow(dir)
	}
	for i := range e.roles {
		if e.shares(at, i) {
			e.dirs[i] = dir
		}
	}
	e.hand[at] = true
}

// Dir is the folder of r, where the child looks. It is the base: a program has a folder of its own
// below it, and on Windows most often one for each role in that. A program that finds its folders by a
// function from name to value is asked with Getenv. Dir does not make the folder. Once Dir gave a
// folder out, only a Set of r itself moves it.
func (e *Env) Dir(r Role) string {
	e.t.Helper()
	return e.dirs[e.at("Dir", r)]
}

// IsSet is whether Set gave r its folder, by r's name or by that of a role that shares it, so a harness
// lays a default of its own only where the test set none, on Windows too. A Set of Home is one of Home
// alone, though others followed it.
func (e *Env) IsSet(r Role) bool {
	e.t.Helper()
	at := e.at("IsSet", r)
	for i := range e.roles {
		if e.hand[i] && e.shares(at, i) {
			return true
		}
	}
	return false
}

// Getenv is the value the child has for the variable name, empty for none, as os.Getenv would give it
// there, but for a pair given to Environ. It is for a resolver that takes a function in os.Getenv's
// place, which then finds the child's own folders. It gives a folder out as Dir does, for each role the
// name is a variable of.
func (e *Env) Getenv(name string) string {
	for i, r := range e.roles {
		if slices.ContainsFunc(r.Vars, func(k string) bool { return sameName(k, name) }) {
			e.given[i] = true
		}
	}
	return lookup(e.environ(), name)
}

// Environ is the child's whole environment: what Clean gives of the test process's own, with each
// variable of a role in it once and naming that role's folder, which Clean has no say in, and then
// pairs, each NAME=value, passed as given and winning over what Clean gives. A pair that names a
// variable of a role fails the test, as Dir would no longer say where the child looks: Set moves it.
func (e *Env) Environ(pairs ...string) []string {
	e.t.Helper()
	for _, kv := range pairs {
		if k, _, _ := strings.Cut(kv, "="); e.names(k) {
			e.t.Fatalf("testkit: Env.Environ was given a pair for %s, which names the folder of a role: move the folder with Set", k)
		}
	}
	return append(e.environ(), pairs...)
}

// environ is Environ with no pairs.
func (e *Env) environ() []string {
	env := slices.DeleteFunc(Clean(os.Environ()), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return e.names(k)
	})
	return append(env, e.folders()...)
}

// folders is NAME=value for each variable of a role, each name once.
func (e *Env) folders() []string {
	var env []string
	for i, r := range e.roles {
		for _, k := range r.Vars {
			if kv := k + "=" + e.dirs[i]; !slices.Contains(env, kv) {
				env = append(env, kv)
			}
		}
	}
	return append(env, homevars.HalvesOf(e.goos, e.dirs[Home-1])...)
}

// names is whether k is a variable of a role.
func (e *Env) names(k string) bool {
	return slices.ContainsFunc(e.folders(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return sameName(name, k)
	})
}

// sameName is whether a and b name one variable on this system (foldNames).
func sameName(a, b string) bool { return a == b || foldNames && strings.EqualFold(a, b) }
