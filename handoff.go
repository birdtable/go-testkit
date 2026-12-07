package testkit

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec" //nolint:depguard // testkit imports none of birdtable's libraries: LookPath alone, to name the go a build runs
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

// buildsVar names the folder through which a test process hands the programs Build compiled to the
// test processes it starts. kept carries it, so Clean and Isolate do.
const buildsVar = "TESTKIT_BUILDS"

// A handoff is the folder a test process takes builds from, which a parent made and named to it
// (from), or the one it made itself and records each of its builds in (to). An Isolate sets one of
// the two; outside an Isolate neither is set, and every build is the process's own.
type handoff struct{ from, to string }

// hand is the handoff of the Isolate in force, written with active and made, before the tests run
// and after they end, and read by compile.
var hand handoff //nolint:gochecknoglobals // the handoff of the Isolate in force, written with active, before the tests and after them

// handFor is the handoff an Isolate making the folder own sets, with prev the one in force: a folder
// the environment names that is prev's is kept, so a nested Isolate hands as the outer one does; one
// that is an absolute path to a folder this account alone can write, opened as take opens it, is
// taken from; and with any other value, or none, the Isolate makes own's builds folder, names it in
// the environment and records in it. A value that is no absolute path is never read as a path.
func handFor(own string, prev handoff) (handoff, error) {
	v := os.Getenv(buildsVar)
	if v != "" && (v == prev.from || v == prev.to) {
		return prev, nil
	}
	if filepath.IsAbs(v) {
		if dir, err := openTrusted(v); err == nil {
			return handoff{from: v}, dir.Close()
		}
	}
	to := filepath.Join(own, "builds")
	if err := makeFolder(to); err != nil {
		return handoff{}, fmt.Errorf("making the folder builds are handed through: %w", err)
	}
	return handoff{to: to}, os.Setenv(buildsVar, to)
}

// A handKey is everything a handed build must match to stand for a build of the process's own, as
// one comparable struct, compared whole: the package, its -ldflags and -trimpath, -cover, a
// BuildAt's commit and the folder and target in its tree, the system and architecture, the go the
// build runs, the folder it runs in, and each GO, CGO_, CC, CXX, AR and PKG_CONFIG variable of its
// environment, but GOCOVERDIR, sorted and joined by NUL.
type handKey struct {
	Pkg, Ldflags                 string
	Trimpath, Cover              bool
	Top, Commit, Dir, Target     string
	GOOS, GOARCH, Go, Where, Env string
}

// handKeyOf is key's handKey, for a build that runs in the folder where, "" for this process's own,
// with the environment env, and false when there is none: no go on PATH or no folder of this
// process's own. A BuildAt's folder is its own temporary one, so its key holds none.
func handKeyOf(key buildKey, cover bool, where string, env []string) (handKey, bool) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		return handKey{}, false
	}
	if key.at.commit != "" {
		where = ""
	} else if !filepath.IsAbs(where) {
		wd, err := os.Getwd()
		if err != nil {
			return handKey{}, false
		}
		where = filepath.Join(wd, where)
	}
	var vars []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch u := strings.ToUpper(k); {
		case u == "GOCOVERDIR":
		case strings.HasPrefix(u, "GO"), strings.HasPrefix(u, "CGO_"), slices.Contains([]string{"CC", "CXX", "AR", "PKG_CONFIG"}, u):
			vars = append(vars, kv)
		}
	}
	slices.Sort(vars)
	at := key.at
	return handKey{Pkg: key.pkg, Ldflags: key.ldflags, Trimpath: key.trimpath, Cover: cover,
		Top: at.top, Commit: at.commit, Dir: at.dir, Target: at.target,
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Go: gobin, Where: where, Env: strings.Join(vars, "\x00")}, true //nolint:forbidigo // arch.ports.1: names the system a build is for in its key, matched, not branched on
}

// entryName is the name of the entry whose first line is line, the key as JSON: its SHA-256 in hex.
func entryName(line []byte) string {
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:])
}

// recordBuild writes the program at bin into the folder to as hk's entry: hk as one line of JSON, then
// the program, in a file this account alone can read or write, made by name with nothing replaced
// and renamed into place whole, so a child never reads half of one.
func recordBuild(to string, hk handKey, bin string) error {
	line, err := json.Marshal(hk)
	if err != nil {
		return err
	}
	src, err := os.Open(bin) //nolint:gosec // G304: the program compile built, at the path it gave
	if err != nil {
		return err
	}
	part := filepath.Join(to, entryName(line)+"."+rand.Text()+".part")
	f, err := createOwn(part)
	if err != nil {
		return errors.Join(err, src.Close())
	}
	_, err = f.Write(append(line, '\n'))
	if err == nil {
		_, err = io.Copy(f, src)
	}
	if err = errors.Join(err, f.Close(), src.Close()); err == nil {
		err = os.Rename(part, filepath.Join(to, entryName(line))) //nolint:gosec // G703: to is the folder handFor made under the Isolate's own, never one the environment chose
	}
	if err != nil {
		return errors.Join(err, os.Remove(part)) //nolint:gosec // G703: part is in to, the folder handFor made under the Isolate's own
	}
	return nil
}

// take copies hk's entry in the folder from to dst, a new file, and is nil, or why it did not. The
// folder is opened without following a link, and is this account's alone to write (trusted, on the
// handle opened); every later open is beneath an os.Root of it, the same folder, so no path is read
// twice. The entry must be a regular file, not a link, the one Lstat saw, and this account's alone
// to write, on its own handle, and its first line must be hk, compared whole; what follows it is
// copied from that handle, and dst is what runs.
func take(from string, hk handKey, dst string) error {
	dir, err := openTrusted(from)
	if err != nil {
		return err
	}
	defer dir.Close() //nolint:errcheck // a folder only read
	root, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a folder only read
	if err := sameAs(root, ".", dir); err != nil {
		return err
	}
	want, err := json.Marshal(hk)
	if err != nil {
		return err
	}
	name := entryName(want)
	seen, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !seen.Mode().IsRegular() {
		return fmt.Errorf("the entry %s is no regular file: %v", name, seen.Mode())
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // a file only read
	if got, err := f.Stat(); err != nil || !os.SameFile(seen, got) {
		return errors.Join(fmt.Errorf("the entry %s opened is not the one read", name), err)
	}
	if err := trusted(f); err != nil {
		return fmt.Errorf("the entry %s: %w", name, err)
	}
	r := bufio.NewReaderSize(f, 64<<10)
	line, err := r.ReadSlice('\n')
	if err != nil {
		return err
	}
	var got handKey
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil || dec.More() || got != hk {
		return errors.Join(fmt.Errorf("the entry %s holds another key", name), err)
	}
	return placeFrom(r, dst)
}

// openTrusted is the folder dir, opened without following a link, where it is a folder this account
// alone can write, read on the handle opened.
func openTrusted(dir string) (*os.File, error) {
	f, err := openFolder(dir)
	if err != nil {
		return nil, err
	}
	if err := trusted(f); err != nil {
		return nil, errors.Join(fmt.Errorf("the folder %s: %w", dir, err), f.Close())
	}
	return f, nil
}

// sameAs is nil when name beneath root, opened, is the file f has open, and why not otherwise.
func sameAs(root *os.Root, name string, f *os.File) error {
	g, err := root.Open(name)
	if err != nil {
		return err
	}
	a, err := g.Stat()
	err = errors.Join(err, g.Close())
	b, err2 := f.Stat()
	if err = errors.Join(err, err2); err != nil || !os.SameFile(a, b) {
		return errors.Join(fmt.Errorf("%s is not the folder opened", f.Name()), err)
	}
	return nil
}

// placeFrom writes what r holds to path, a new file with mode 0o755 less the umask, holding
// syscall.ForkLock for reading while it is open for writing, as install does, so no child forked then
// holds it and no start of it fails ETXTBSY.
func placeFrom(r io.Reader, path string) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755) //nolint:gosec // G302, G304: a program the test runs, in compile's own folder, and O_EXCL replaces nothing
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, r)
	if err = errors.Join(err, dst.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
