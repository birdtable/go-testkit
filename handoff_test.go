package testkit

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// takeABuild is the helper's word for a child that builds the program in the folder it is given,
// with main.version set to the value given after it, if any, runs it, and logs how many go builds it
// ran.
const takeABuild = "take a build"

// takeBuild is the child takeABuild names.
func takeBuild(t *testing.T, args []string) {
	t.Helper()
	b, want := Build(args[0]), "unset"
	if len(args) > 1 {
		b, want = b.X("main.version", args[1]), args[1]
	}
	if r := b.Run(); r.Code != 0 || !strings.HasPrefix(r.Stdout, want+"\n") {
		t.Fatalf("the program the child built or was handed: %d, want version %s\n%s", r.Code, want, r.Out())
	}
	t.Log("builds=" + strconv.FormatInt(goBuilds.Load(), 10) + ";")
}

// buildsLine is the count takeBuild logs.
var buildsLine = regexp.MustCompile(`builds=(\d+);`)

// handed is how many go builds a child that takes a build with args ran.
func handed(t *testing.T, args ...string) int {
	t.Helper()
	code, out, err := Rerun(bounded(t), testCap, append([]string{takeABuild}, args...)...)
	m := buildsLine.FindSubmatch(out)
	if err != nil || code != 0 || m == nil {
		t.Fatalf("the child: %d, %v\n%s", code, err, out)
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// builtHere plants progFlags, builds it in this process, with main.version set to each of versions
// as well, and is its folder.
func builtHere(t *testing.T, versions ...string) string {
	t.Helper()
	dir := plantProgram(t, progFlags)
	for _, b := range append([]*Binary{Build(dir)}, xs(dir, versions)...) {
		if r := b.Run(); r.Code != 0 {
			t.Fatalf("building and running %s: %s", dir, r.Out())
		}
	}
	if hand.to == "" {
		t.Fatal("no Isolate of Main's records the builds for the tests' children")
	}
	return dir
}

// xs is a Binary of dir with main.version set to each of versions.
func xs(dir string, versions []string) []*Binary {
	var out []*Binary
	for _, v := range versions {
		out = append(out, Build(dir).X("main.version", v))
	}
	return out
}

// entryOf is the name and the whole of the entry this process recorded for the build of dir, with
// -ldflags or without.
func entryOf(t *testing.T, dir string, ldflags bool) (string, []byte) {
	t.Helper()
	des, err := os.ReadDir(hand.to)
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		body, err := os.ReadFile(filepath.Join(hand.to, de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		line, _, _ := strings.Cut(string(body), "\n")
		var k handKey
		if json.Unmarshal([]byte(line), &k) == nil && k.Pkg == dir && (k.Ldflags != "") == ldflags {
			return de.Name(), body
		}
	}
	t.Fatalf("no entry in %s for %s (ldflags %t)", hand.to, dir, ldflags)
	return "", nil
}

// handFolder makes a folder this account alone can write, as an Isolate makes its own, holding each
// entry of entries by its name, and is its path.
func handFolder(t *testing.T, entries map[string][]byte) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "builds")
	if err := makeFolder(dir); err != nil {
		t.Fatal(err)
	}
	wrote := 0
	for name, body := range entries {
		f, err := createOwn(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.Write(body)
		if err = errors.Join(err, f.Close()); err != nil {
			t.Fatal(err)
		}
		wrote++
	}
	if wrote != len(entries) {
		t.Fatalf("wrote %d of %d entries", wrote, len(entries))
	}
	return dir
}

// A child of a test process runs the program its parent built under Main, by the same key, without
// building it, and builds one of another key: here main.version differs.
//
// What it costs when this fails: every test child builds each program again, which is what the
// hand-off is for; or a child runs a program built with other flags than it asked for.
func TestAChildRunsTheProgramItsParentBuiltAndBuildsOneOfAnotherKey(t *testing.T) { //nolint:paralleltest // serial: the rows of this file read and change the folder the process hands its builds through
	dir := builtHere(t)
	if n := handed(t, dir); n != 0 {
		t.Errorf("a child of the process that built %s ran %d go builds of it, want 0", dir, n)
	}
	if n := handed(t, dir, "other"); n != 1 {
		t.Errorf("a child asked for %s with another main.version ran %d go builds, want 1", dir, n)
	}
}

// A folder another account can write is refused, and the child builds: the folder the process hands
// its builds through, while another account can write it (a mode of 0o777 on Linux and macOS, an
// entry of the DACL that lets Everyone write it on Windows).
//
// What it costs when this fails: another account on the machine puts a program in the folder, and a
// test child runs it as the one its parent built.
func TestAChildBuildsWhenAnotherAccountCanWriteTheFolder(t *testing.T) { //nolint:paralleltest // serial: it lets others write the folder the process hands its builds through, for the test
	dir := builtHere(t)
	letOthersWrite(t, hand.to, true)
	if n := handed(t, dir); n != 1 {
		t.Errorf("a child handed a folder another account can write ran %d go builds, want 1", n)
	}
}

// The variable from a process that has ended points at nothing, and the child builds; a value that
// is no absolute path is never read as one, though from the folder the child starts in it names a
// folder the child would take from.
//
// What it costs when this fails: a child fails, or reads a folder a value names relative to wherever
// it was started.
func TestAChildBuildsWhenTheFolderNamedIsGoneOrNoAbsolutePath(t *testing.T) { //nolint:paralleltest // serial: it sets the variable and the folder the process runs in, which Rerun's child inherits
	dir := builtHere(t)
	name, body := entryOf(t, dir, false)
	held := handFolder(t, map[string][]byte{name: body})
	t.Setenv(buildsVar, held)
	if n := handed(t, dir); n != 0 {
		t.Fatalf("a child handed a copy of the entry ran %d go builds, want 0, so the rows below would prove nothing", n)
	}
	t.Chdir(filepath.Dir(held))
	t.Setenv(buildsVar, filepath.Base(held))
	if n := handed(t, dir); n != 1 {
		t.Errorf("a child given %s, no absolute path, ran %d go builds, want 1", filepath.Base(held), n)
	}
	t.Setenv(buildsVar, held)
	if err := os.RemoveAll(held); err != nil {
		t.Fatal(err)
	}
	if n := handed(t, dir); n != 1 {
		t.Errorf("a child given %s, which is gone, ran %d go builds, want 1", held, n)
	}
}

// A child refuses a build it cannot trust, and builds: a folder named by a link, an entry that is a
// link, an entry another account can write, and an entry under the name of another key than its own.
// A copy of the entry, as it is, in a folder of this account's alone, is taken, so each refusal is the
// one thing its row changes.
//
// What it costs when this fails: a program another account placed, or one built with other flags, runs
// as the one the child asked for.
func TestAChildRefusesAHandedBuildItCannotTrust(t *testing.T) { //nolint:paralleltest // serial: it sets the variable Rerun's child inherits
	dir := builtHere(t, "other")
	name, body := entryOf(t, dir, false)
	otherName, _ := entryOf(t, dir, true)
	good := handFolder(t, map[string][]byte{name: body})
	link := func(to string) string {
		at := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	linkedEntry := handFolder(t, nil)
	if err := os.Symlink(filepath.Join(good, name), filepath.Join(linkedEntry, name)); err != nil {
		t.Fatal(err)
	}
	writable := handFolder(t, map[string][]byte{name: body})
	letOthersWrite(t, filepath.Join(writable, name), false)
	for _, row := range []struct {
		what, folder string
		args         []string
		want         int
	}{
		{"a copy of the entry, as it is", good, []string{dir}, 0},
		{"a folder named by a link", link(good), []string{dir}, 1},
		{"an entry that is a link", linkedEntry, []string{dir}, 1},
		{"an entry another account can write", writable, []string{dir}, 1},
		{"the entry under the name of the key with main.version set", handFolder(t, map[string][]byte{otherName: body}), []string{dir, "other"}, 1},
	} {
		t.Setenv(buildsVar, row.folder)
		if n := handed(t, row.args...); n != row.want {
			t.Errorf("%s: the child ran %d go builds, want %d", row.what, n, row.want)
		}
	}
}
