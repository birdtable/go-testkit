package testkit

import (
	"bytes"
	"errors"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSocketPlantsAFileThatIsNotRegularWhoseReadFailsAndThatLeavesWithTheTest: on every system,
// Socket plants a file at a path longer than any system's limit on a socket's name, inside a
// folder, that os.Lstat, os.Stat and os.ReadDir report as a socket and not regular, and whose
// open and read fail at once. Once the test that planted it ends, the path is gone and the folder
// can be removed. The bound on the read is the test binary's timeout: a read that waited would
// hold the test until it.
//
// The folder is in ShortDir's, and the system's temporary folder (TMPDIR, TMP and TEMP) names
// ShortDir's too, so the folder Socket makes its socket in before the rename is short and on the
// same volume as the path, however long the host's own temporary folder is.
//
// What it costs when this fails: a consumer's refusal of a file that is not regular in a folder
// goes untested where the plant is a regular file, a read of it hangs the consumer's test, or the
// folder holding it cannot be removed and fails the consumer's test on Windows.
func TestSocketPlantsAFileThatIsNotRegularWhoseReadFailsAndThatLeavesWithTheTest(t *testing.T) { //nolint:paralleltest // serial: it sets TMPDIR, TMP and TEMP with t.Setenv, which every os.TempDir reads.
	short := socketFolder(t)
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, short)
	}
	folder := filepath.Join(short, strings.Repeat("f", 100))
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "socket")
	if len(path) <= 108 {
		t.Fatalf("the path %s is %d bytes, within a socket name's limit, so it proves no rename", path, len(path))
	}
	// Registered before Socket's own, so it runs after it: cleanups run last first.
	t.Cleanup(func() {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the plant after its test ended: %v; want it gone", err)
		}
		if err := os.Remove(folder); err != nil {
			t.Errorf("removing the folder that held the plant: %v", err)
		}
	})
	Socket(t, path)
	for name, stat := range map[string]func(string) (fs.FileInfo, error){"Lstat": os.Lstat, "Stat": os.Stat} {
		fi, err := stat(path)
		if err != nil || fi.Mode().IsRegular() || fi.Mode().Type() != fs.ModeSocket {
			t.Errorf("os.%s of the plant: %v, %v; want a socket, not regular", name, modeOrNone(fi), err)
		}
	}
	ents, err := os.ReadDir(folder)
	if err != nil || len(ents) != 1 || ents[0].Type() != fs.ModeSocket {
		t.Errorf("os.ReadDir of the folder: %v, %v; want the one entry, a socket", ents, err)
	}
	if data, err := os.ReadFile(path); err == nil {
		t.Errorf("os.ReadFile of the plant read %d bytes and no error; want its open refused", len(data))
	}
}

// TestSocketFailsWhereSomethingIsAtThePathAndLeavesItAsItWas: Socket at a path that holds a file
// fails the test naming the path, and the file is left as it was.
//
// What it costs when this fails: a plant at a path the test had written replaces that file without
// a word, as a rename does, and the test reads a socket where it wrote its data.
func TestSocketFailsWhereSomethingIsAtThePathAndLeavesItAsItWas(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "taken")
	if err := os.WriteFile(path, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		Socket(tb, path)
		tb.Error("Socket went on past a path that was taken")
	})
	if !strings.Contains(r.failed, "something is at "+path+" already") {
		t.Errorf("Socket at a taken path failed with %q; want it naming %s as taken", r.failed, path)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, []byte("kept")) {
		t.Errorf("the file at the taken path: %q, %v; want it kept as it was", data, err)
	}
}

// TestSocketHoldsNoListenerSoADialToItIsRefused: Socket holds no listener past the call, so a dial
// to the plant fails. The plant is in ShortDir's folder, so its path is short enough to dial on
// every system and the dial's failure is the closed socket, not the name's length.
//
// What it costs when this fails: a listener held open past the call answers a consumer's connect,
// and leaves a socket open after the test that a leak check counts.
func TestSocketHoldsNoListenerSoADialToItIsRefused(t *testing.T) {
	t.Parallel()
	path := filepath.Join(socketFolder(t), "s")
	Socket(t, path)
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", path)
	if err == nil {
		_ = c.Close()
		t.Errorf("a dial to the plant at %s connected; want it refused, as no listener is held", path)
	}
}

// TestSocketMakesAShortPathsSocketWhereItEndsUpNeverInTheTempFolder: Socket at a path within
// SocketPathMax, as ShortDir's is, makes the socket at that path and never in os.TempDir, so it
// plants one with the system's temporary folder (TMPDIR, TMP and TEMP) naming a folder that is not
// there. Before, it made every socket under os.TempDir and renamed it to the path, which fails with
// EXDEV where the two are on two filesystems, as a TMPDIR off a tmpfs /tmp is on Linux. A folder
// that is not there fails that way on every system, so no second filesystem is needed to show it.
//
// What it costs when this fails: a consumer's test that plants a socket in ShortDir's folder fails
// on a host whose temporary folder and /tmp are two filesystems.
func TestSocketMakesAShortPathsSocketWhereItEndsUpNeverInTheTempFolder(t *testing.T) { //nolint:paralleltest // serial: it sets TMPDIR, TMP and TEMP with t.Setenv, which every os.TempDir reads.
	path := filepath.Join(socketFolder(t), "s")
	missing := filepath.Join(filepath.Dir(path), "missing")
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, missing)
	}
	if got := os.TempDir(); got != missing {
		t.Fatalf("os.TempDir is %s with the temporary folder set; want %s", got, missing)
	}
	Socket(t, path)
	if fi, err := os.Lstat(path); err != nil || fi.Mode().Type() != fs.ModeSocket {
		t.Errorf("os.Lstat of the plant: %v, %v; want a socket", modeOrNone(fi), err)
	}
}

// TestSocketRefusesAPathThatStartsWithAnAt: Socket at a path whose first byte is '@' fails the
// test naming the path, on every system, and plants nothing there. Linux binds such a name as an
// abstract socket, which has no file and no permissions, so Socket would return with no file at the
// path and leave nothing a test could find in its folder.
//
// What it costs when this fails: a consumer's test that plants "@name" checks a folder that holds no
// socket, and on Linux a socket any process in the network namespace can reach outlives the call.
func TestSocketRefusesAPathThatStartsWithAnAt(t *testing.T) {
	// Serial: t.Chdir into the test's folder, so the relative path lands there.
	dir := t.TempDir()
	t.Chdir(dir)
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		Socket(tb, "@s")
		tb.Error("Socket went on past a path that starts with '@'")
	})
	if !strings.Contains(r.failed, "@s starts with '@'") || strings.Contains(r.failed, "Socket went on") {
		t.Errorf("Socket at @s failed with %q; want it refusing the path for its leading '@'", r.failed)
	}
	if _, err := os.Lstat(filepath.Join(dir, "@s")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the path after the refusal: %v; want nothing there", err)
	}
}

// TestSocketFailsWhereAFolderOfThePathIsMissing: Socket at a path whose folder is not there fails
// the test naming the path, and plants nothing. The path is in ShortDir's folder, so it is within
// SocketPathMax and the failure is the missing folder's, however long the host's temporary folder is.
//
// What it costs when this fails: a plant asked for in a folder the test never made passes the call,
// and the test goes on to check a file that is not there.
func TestSocketFailsWhereAFolderOfThePathIsMissing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(socketFolder(t), "missing", "socket")
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		Socket(tb, path)
		tb.Error("Socket went on past a path whose folder is missing")
	})
	if !strings.Contains(r.failed, path) || strings.Contains(r.failed, "Socket went on") {
		t.Errorf("Socket at a path whose folder is missing failed with %q; want it naming %s", r.failed, path)
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the path after the refusal: %v; want nothing there", err)
	}
}

// TestSocketsFolderRefusesARootTooLongForASocketsPathAndLeavesNothing: the folder Socket makes its
// socket in is refused where the socket's path in it would pass SocketPathMax, naming the limit, and
// the folder is removed.
//
// What it costs when this fails: a consumer whose TMPDIR is long gets the system's bind error, which
// names no limit, or a folder left behind in its temporary folder at each call.
func TestSocketsFolderRefusesARootTooLongForASocketsPathAndLeavesNothing(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), strings.Repeat("d", SocketPathMax))
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := socketDir(root)
	if err == nil || !strings.Contains(err.Error(), "over SocketPathMax") {
		t.Errorf("socketDir of a root of %d bytes: %q, %v; want a refusal naming SocketPathMax", len(root), dir, err)
	}
	if ents, err := os.ReadDir(root); err != nil || len(ents) != 0 {
		t.Errorf("the root after the refusal: %v, %v; want it empty", ents, err)
	}
}

// longTempLen is the length of the temporary folder TestTheSocketTestsPassWithATemporaryFolderOf110Bytes
// hands its child: past SocketPathMax on every system, and longer than the 104 to 106 bytes of the
// agents' own temporary folders the socket tests were once red under.
const longTempLen = 110

// TestTheSocketTestsPassWithATemporaryFolderOf110Bytes: this test binary, started again with the
// system's temporary folder (TMPDIR, TMP and TEMP) naming a folder of longTempLen bytes, passes every
// socket test. The child's TestMain makes its own folders beneath that one, as a go test run under
// such a folder does, so each t.TempDir there is longer still and no socket's path in one is within
// SocketPathMax. Every row of socket_test.go must pass by name: a run of no test is no green. Off
// Windows none may skip. On Windows, ShortDir's root is that temporary folder, so a row whose folder
// is socketFolder's may skip with socketFolder's reason, and with no other.
//
// What it costs when this fails: the push tier is red on a host whose temporary folder is long, an
// agent's own among them, for its folder's name and not for the code, and a gate that is red for its
// host's folder name is a gate that lies.
func TestTheSocketTestsPassWithATemporaryFolderOf110Bytes(t *testing.T) {
	t.Parallel()
	base := ShortDir(t)
	pad := longTempLen - len(base) - 1
	if pad < 1 {
		t.Fatalf("ShortDir's folder %s is %d bytes, leaving no room for a folder of %d", base, len(base), longTempLen)
	}
	long := filepath.Join(base, strings.Repeat("d", pad))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	if len(long) != longTempLen {
		t.Fatalf("the temporary folder %s is %d bytes; want %d", long, len(long), longTempLen)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), self, "-test.run=^TestSocket", "-test.count=1", "-test.v") //nolint:gosec // this test binary itself
	cmd.Env = append(Clean(os.Environ()), "TMPDIR="+long, "TMP="+long, "TEMP="+long)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the socket tests with a temporary folder of %d bytes: %v\n%s", len(long), err, out)
	}
	// The rows whose folder is socketFolder's, which may skip on Windows alone, and only for its reason.
	short := map[string]bool{
		"TestSocketPlantsAFileThatIsNotRegularWhoseReadFailsAndThatLeavesWithTheTest": true,
		"TestSocketHoldsNoListenerSoADialToItIsRefused":                               true,
		"TestSocketMakesAShortPathsSocketWhereItEndsUpNeverInTheTempFolder":           true,
		"TestSocketFailsWhereAFolderOfThePathIsMissing":                               true,
	}
	skips := strings.Count(string(out), "--- SKIP: ")
	for _, name := range []string{
		"TestSocketPlantsAFileThatIsNotRegularWhoseReadFailsAndThatLeavesWithTheTest",
		"TestSocketFailsWhereSomethingIsAtThePathAndLeavesItAsItWas",
		"TestSocketHoldsNoListenerSoADialToItIsRefused",
		"TestSocketMakesAShortPathsSocketWhereItEndsUpNeverInTheTempFolder",
		"TestSocketRefusesAPathThatStartsWithAnAt",
		"TestSocketFailsWhereAFolderOfThePathIsMissing",
		"TestSocketsFolderRefusesARootTooLongForASocketsPathAndLeavesNothing",
	} {
		if strings.Contains(string(out), "--- PASS: "+name+" ") {
			continue
		}
		if runtime.GOOS == "windows" && short[name] && strings.Contains(string(out), "--- SKIP: "+name+" ") {
			skips--
			continue
		}
		t.Errorf("%s did not pass with a temporary folder of %d bytes:\n%s", name, len(long), out)
	}
	if skips != 0 || (runtime.GOOS == "windows" && strings.Count(string(out), "--- SKIP: ") != strings.Count(string(out), noShortFolder)) {
		t.Errorf("a socket test skipped with a temporary folder of %d bytes other than where socketFolder can make no folder on Windows:\n%s", len(long), out)
	}
}

// noShortFolder begins socketFolder's reason for a skip.
const noShortFolder = "no folder short enough for a socket's path can be made here"

// socketFolder is ShortDir's folder, for a socket test whose socket's path must be within
// SocketPathMax, or a skip of t, with its reason, where no such folder can be made: ShortDir's root
// and its 8.3 short form are both too long. That is only on Windows, whose root is the account's own
// temporary folder (TMP); off Windows the root is /tmp, always short enough, so a test there never
// skips. ShortDir's root is never widened to a shared folder to avoid the skip. Any other failure of
// ShortDir fails t.
func socketFolder(t *testing.T) string {
	t.Helper()
	if root, shortErr := shortRoot(); len(filepath.Clean(root)) > maxRootLen {
		t.Skipf("%s: ShortDir's root %s is %d bytes, over the %d it may have; %s", noShortFolder, root, len(filepath.Clean(root)), maxRootLen, shortDirRemedy(shortErr))
	}
	return ShortDir(t)
}

// modeOrNone is fi's mode, or none for no fi.
func modeOrNone(fi fs.FileInfo) any {
	if fi == nil {
		return "none"
	}
	return fi.Mode()
}
