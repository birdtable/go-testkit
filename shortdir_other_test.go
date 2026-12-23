//go:build !windows

package testkit

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestShortDirIsThisAccountsAlone: off Windows the folder, in the shared /tmp, is a folder of mode
// 0700, not a link, so another account neither reads nor plants a socket in it.
//
// What it costs when this fails: another account on the machine reads, replaces or listens in
// place of a test's socket.
func TestShortDirIsThisAccountsAlone(t *testing.T) {
	t.Parallel()
	dir := ShortDir(t)
	fi, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("ShortDir %s is %v, want a folder of mode 0700", dir, fi.Mode())
	}
}

// shortEnvSetsTemp is true off Windows, where ShortEnv gives a child a TMPDIR of its own.
const shortEnvSetsTemp = true

// TestShortEnvsTempFolderHoldsASocketInAnAppsOwnFolder: off Windows a socket of a 40-byte name listens
// in the folder <app>-<uid>, for an app's name of 20 bytes and a uid of 10 digits, the most one has,
// below ShortEnv's TMPDIR read through its links, which on macOS is under /private/tmp and so 8 bytes
// longer than as given.
//
// What it costs when this fails: a program that keeps its socket in its own folder of the temp folder,
// as go-files' appdirs.Temp gives one, starts on Linux and fails its listen on macOS.
func TestShortEnvsTempFolderHoldsASocketInAnAppsOwnFolder(t *testing.T) {
	t.Parallel()
	tmp, err := filepath.EvalSymlinks(byName(ShortEnv(t))["TMPDIR"])
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(tmp, strings.Repeat("a", 20)+"-4294967294")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(dir, strings.Repeat("s", 40))
	if len(at) > SocketPathMax {
		t.Fatalf("the socket's path %s is %d bytes, over SocketPathMax (%d)", at, len(at), SocketPathMax)
	}
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", at)
	if err != nil {
		t.Fatalf("a socket at a path of %d bytes below ShortEnv's TMPDIR: %v", len(at), err)
	}
	_ = l.Close()
}

// TestCleanDropsAShortDirFolderOffWindows: Clean drops an XDG_RUNTIME_DIR and a TMPDIR that name a
// ShortDir folder, as its doc and ShortDir's say, and keeps what stands beside them.
//
// What it costs when this fails: the docs send a test to ShortEnv for a reason that no longer holds,
// or Clean passes a folder outside Isolate's own.
func TestCleanDropsAShortDirFolderOffWindows(t *testing.T) {
	t.Parallel()
	own(t) // an Isolate is in force, so Clean reads its folder
	dir := ShortDir(t)
	if got := Clean([]string{"XDG_RUNTIME_DIR=" + dir, "TMPDIR=" + dir, "PATH=/bin"}); !slices.Equal(got, []string{"PATH=/bin"}) {
		t.Errorf("Clean gave %q, want PATH alone", got)
	}
}

// rootBranch names ShortDir's root branch off Windows, where /tmp is the root and there is no 8.3
// short form: "long" unless /tmp itself is over the budget, which it is not.
func rootBranch() string {
	sr, _ := shortRoot()
	if len(filepath.Clean(sr)) > maxRootLen {
		return "deep"
	}
	return "long"
}
