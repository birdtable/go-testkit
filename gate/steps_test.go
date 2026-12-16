package gate

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repo makes a git repository in the test's folder, which the test has changed to a folder of its own
// (t.Chdir in the test itself, so that paralleltest reads it as serial), and gives a function that
// runs git there, failing the test where git fails.
func repo(t *testing.T) func(args ...string) {
	t.Helper()
	g := func(args ...string) {
		t.Helper()
		if _, err := Git(t.Context(), append([]string{"-c", "user.name=gate", "-c", "user.email=gate@example.invalid", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	g("init", "-q", "-b", "main")
	return g
}

// put writes body to the file named by its slash-separated path in the test's folder.
func put(t *testing.T, name, body string) {
	t.Helper()
	p := filepath.FromSlash(name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// step runs s with args and gives Run's code and what it said.
func step(s Step, args ...string) (int, string, string) {
	var out, errs bytes.Buffer
	code := Run(context.Background(), map[string]Step{"s": s}, append([]string{"s"}, args...), &out, &errs)
	return code, out.String(), errs.String()
}

// What it costs when this fails: a line of the promise index is taken back since the last tag with
// no break file listing it, and the release passes; or a tag on HEAD itself, the release being made,
// hides the line it takes back from the tag before.
func TestContractIsRedForALineTakenBackUnlisted(t *testing.T) {
	t.Chdir(t.TempDir())
	g := repo(t)
	const a, b = ".\tTestA\tall\tA holds", ".\tTestB\tall\tB holds"
	put(t, "api/contract.txt", a+"\n"+b+"\n")
	g("add", ".")
	g("commit", "-q", "-m", "one")
	if code, out, errs := step(Contract()); code != 0 || !strings.Contains(out, "no earlier tag") {
		t.Errorf("contract with no tag exited %d: %s%s, and want 0 and no earlier tag", code, out, errs)
	}
	g("tag", "v0.1.0")
	put(t, "api/contract.txt", a+"\n")
	g("commit", "-q", "-am", "two")
	if code, out, errs := step(Contract()); code != 1 || !strings.Contains(errs, "lost a line since v0.1.0") || !strings.Contains(errs, b) {
		t.Errorf("contract with a line taken back exited %d: %s%s, and want 1 and the line", code, out, errs)
	}
	g("tag", "v0.2.0")
	if code, out, errs := step(Contract()); code != 1 || !strings.Contains(errs, "since v0.1.0") {
		t.Errorf("contract on a commit tagged v0.2.0 exited %d: %s%s, and want 1, held to v0.1.0", code, out, errs)
	}
	put(t, "api/breaks/v0.1.0.contract.txt", b+"\n")
	if code, out, errs := step(Contract()); code != 0 || !strings.Contains(out, "no line of v0.1.0's index is gone unlisted") {
		t.Errorf("contract with the line listed exited %d: %s%s, and want 0", code, out, errs)
	}
	if code, _, _ := step(Contract(), "x"); code != 2 {
		t.Errorf("contract given an argument exited %d, and want 2", code)
	}
}

// What it costs when this fails: a clone that never fetched the last tag holds the tree to an older
// one, or to none, and a taken-back line passes.
func TestContractIsRedInAShallowClone(t *testing.T) {
	t.Chdir(t.TempDir())
	g := repo(t)
	put(t, "api/contract.txt", "x\n")
	g("add", ".")
	g("commit", "-q", "-m", "one")
	g("commit", "-q", "--allow-empty", "-m", "two")
	src, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	shallow := filepath.Join(t.TempDir(), "shallow")
	g("clone", "-q", "--depth", "1", "file://"+filepath.ToSlash(src), shallow)
	t.Chdir(shallow)
	if code, out, errs := step(Contract()); code != 1 || !strings.Contains(errs, "the clone is shallow") {
		t.Errorf("contract in a shallow clone exited %d: %s%s, and want 1", code, out, errs)
	}
}

// What it costs when this fails: a removed line passes because a line of the break file or the tree
// equals it, or an empty line or a line kept is called lost.
func TestLostIsEachLineGoneAndUnlisted(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ old, cur, declared, want string }{
		{"a\nb\n", "a\nb\n", "", ""},
		{"a\nb\n", "a\n", "", "b"},
		{"a\nb\n", "a\n", "b\n", ""},
		{"a\nb\nc\n", "", "c\n", "a|b"},
		{"a\n\nb", "b", "", "a"},
		{"a\r\nb\n", "a\nb\n", "", "a\r"},
	} {
		if got := strings.Join(lost(c.old, c.cur, c.declared), "|"); got != c.want {
			t.Errorf("lost(%q, %q, %q) is %q, and want %q", c.old, c.cur, c.declared, got, c.want)
		}
	}
}

// What it costs when this fails: the module grows past its ceiling and passes, or a test file, a
// tool's or an excluded folder's Go counts against it.
func TestSizeCountsTheNonTestGoLinesUnderTheCeiling(t *testing.T) {
	t.Chdir(t.TempDir())
	g := repo(t)
	put(t, "a.go", "package a\n\nfunc A() {}\n")        // 3
	put(t, "sub/b.go", "package sub\n")                 // 1, untracked but not ignored
	put(t, "a_test.go", "package a\n\n\n\n\n")          // a test: left out
	put(t, "tools/gate/main.go", "package main\n\n\n")  // tools/: left out
	put(t, "ui/testdata/p.go", "package p\n\n\n\n\n\n") // excluded by the caller
	put(t, "ignored/c.go", "package c\n\n\n\n\n\n\n\n") // ignored by .gitignore
	put(t, ".gitignore", "ignored/\n")
	g("add", "a.go", "a_test.go", ".gitignore")
	s := Size("ui/testdata")
	if code, out, errs := step(s, "4"); code != 0 || out != "4\n" {
		t.Errorf("size 4 exited %d and printed %q%s, and want 0 and 4", code, out, errs)
	}
	if code, out, errs := step(s, "3"); code != 1 || out != "4\n" || !strings.Contains(errs, "size 4 is over the ceiling of 3") {
		t.Errorf("size 3 exited %d and printed %q%s, and want 1 and over the ceiling", code, out, errs)
	}
	if code, out, _ := step(Size(), "100"); code != 0 || out != "10\n" {
		t.Errorf("size with no exclusion printed %q and exited %d, and want 10 and 0", out, code)
	}
	for _, args := range [][]string{nil, {"x"}, {"-1"}, {"010"}, {"1", "2"}, {"99999999999999999999"}} {
		if code, _, _ := step(s, args...); code != 2 {
			t.Errorf("size %q exited %d, and want 2", args, code)
		}
	}
	if code, out, _ := step(Size("a.go", "sub", "ui"), "0"); code != 0 || out != "0\n" {
		t.Errorf("size 0 of nothing printed %q and exited %d, and want 0 and 0", out, code)
	}
}

// What it costs when this fails: gitleaks scans no history, says it found nothing, and the tier
// passes having scanned 0 commits.
func TestSecretsGuardIsRedWhereThereIsNoHistoryOfTheTreesOwn(t *testing.T) {
	t.Chdir(t.TempDir())
	g := repo(t)
	if code, _, errs := step(SecretsGuard()); code != 1 || !strings.Contains(errs, "the repository has no commit") {
		t.Errorf("secrets-guard with no commit exited %d: %s, and want 1", code, errs)
	}
	put(t, "a", "a\n")
	g("add", "a")
	g("commit", "-q", "-m", "one")
	if code, out, errs := step(SecretsGuard()); code != 0 {
		t.Errorf("secrets-guard with a commit exited %d: %s%s, and want 0", code, out, errs)
	}
	put(t, "sub/b", "b\n")
	t.Chdir("sub")
	if code, _, errs := step(SecretsGuard()); code != 1 || !strings.Contains(errs, "a folder above this tree") {
		t.Errorf("secrets-guard in a folder below the top exited %d: %s, and want 1", code, errs)
	}
	t.Chdir(t.TempDir())
	if code, _, errs := step(SecretsGuard()); code != 1 || !strings.Contains(errs, "git reads no repository here") {
		t.Errorf("secrets-guard outside any repository exited %d: %s, and want 1", code, errs)
	}
	if code, _, _ := step(SecretsGuard(), "x"); code != 2 {
		t.Errorf("secrets-guard given an argument exited %d, and want 2", code)
	}
}
