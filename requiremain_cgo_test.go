package testkit

import (
	"strings"
	"testing"
)

// cgoTree is a module whose packages withmain and nomain import cdep, a package built only with cgo,
// as a wrapper of a C library with no pure Go fallback is: withmain's TestMain calls Main, and nomain
// has tests and no TestMain; pure, which imports nothing, calls Main. cdep has no test file: one would
// make it a package of test files alone with cgo off, which go list lists with no error, and the gap
// would not show. None of it is built: go list and the parser read it.
func cgoTree() map[string]string {
	return map[string]string{
		"go.mod":                "module example.invalid/c\n\ngo 1.27\n",
		"cdep/cdep.go":          "package cdep\n\n// static int one(void) { return 1; }\nimport \"C\"\n\n// One is C's one.\nfunc One() int { return int(C.one()) }\n",
		"withmain/withmain.go":  "package withmain\n\nimport \"example.invalid/c/cdep\"\n\n// One is cdep's.\nfunc One() int { return cdep.One() }\n",
		"withmain/main_test.go": "package withmain\n\nimport (\n\t\"os\"\n\t\"testing\"\n\n\t\"github.com/birdtable/go-testkit\"\n)\n\nfunc TestMain(m *testing.M) {\n\tcode, _ := testkit.Main(m)\n\tos.Exit(code)\n}\n",
		"withmain/x_test.go":    "package withmain\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n",
		"nomain/nomain.go":      "package nomain\n\nimport \"example.invalid/c/cdep\"\n\n// One is cdep's.\nfunc One() int { return cdep.One() }\n",
		"nomain/x_test.go":      "package nomain\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n",
		"pure/pure.go":          "package pure\n",
		"pure/pure_test.go":     "package pure\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n",
		"pure/main_test.go":     "package pure\n\nimport (\n\t\"os\"\n\t\"testing\"\n\n\t\"github.com/birdtable/go-testkit\"\n)\n\nfunc TestMain(m *testing.M) {\n\tcode, _ := testkit.Main(m)\n\tos.Exit(code)\n}\n",
	}
}

// TestRequireMainUnderListAsHostChecksAPackageWhoseDependencyIsCgoOnly: under Main given ListAsHost,
// RequireMain lists a module whose packages import one built only with cgo as the host does, with cgo
// on: the package whose TestMain calls Main passes and is logged as checked, on the host's system
// alone, and the one with tests and no TestMain fails, named. No C compiler is run: go list builds
// nothing. The planted red of the first is withmain failed or left out of the checked line; of the
// second, nomain passing.
//
// What it costs when this fails: a consumer whose package wraps a C library has no RequireMain, and
// checks its TestMain by a search of its own, a copy of the library's job.
func TestRequireMainUnderListAsHostChecksAPackageWhoseDependencyIsCgoOnly(t *testing.T) {
	// serial: t.Chdir into the module, and run clears the process's environment.
	dir := t.TempDir()
	writeTree(t, dir, cgoTree())
	t.Chdir(dir)
	var r *recorder
	code, err := run(runner(func() int {
		r = record(t, func(tb testing.TB) {
			tb.Helper()
			RequireMain(tb)
		})
		return 0
	}), planted(), []Option{ListAsHost()})
	if err != nil || code != 0 {
		t.Fatalf("run: code %d, %v", code, err)
	}
	if r.skipped != "" {
		t.Errorf("RequireMain under ListAsHost skipped with %q, and it never skips", r.skipped)
	}
	wantFailed := "testkit: RequireMain: example.invalid/c/nomain on " + hostOS() + ": it has tests and no TestMain"
	if !strings.Contains(r.failed, wantFailed) || strings.Count(r.failed, "testkit: RequireMain: ") != 1 {
		t.Errorf("RequireMain under ListAsHost failed with:\n%s\nwant it to fail once, with %q", r.failed, wantFailed)
	}
	wantChecked := "testkit: RequireMain: listed as the host, " + hostOS() + " with cgo on, and checked 2 packages whose TestMain calls Main: example.invalid/c/pure, example.invalid/c/withmain\n"
	if !strings.Contains(r.logged, wantChecked) {
		t.Errorf("RequireMain under ListAsHost logged:\n%s\nwant it to hold %q", r.logged, wantChecked)
	}
}

// TestRequireMainWithNoListAsHostListsAsBeforeAndFailsACgoOnlyDependency: with no ListAsHost, RequireMain
// lists as it always has, on darwin, linux and windows with cgo off, so the package that imports one
// built only with cgo fails with go's error, which names the package it cannot build, on each system,
// and nothing is logged as checked. The planted red is RequireMain listing with cgo on, which passes
// withmain.
//
// What it costs when this fails: every current caller's check changes under it, and a TestMain that
// only another system builds goes unchecked.
func TestRequireMainWithNoListAsHostListsAsBeforeAndFailsACgoOnlyDependency(t *testing.T) {
	// serial: t.Chdir into the module.
	dir := t.TempDir()
	writeTree(t, dir, cgoTree())
	t.Chdir(dir)
	r := record(t, func(tb testing.TB) {
		tb.Helper()
		RequireMain(tb)
	})
	if r.skipped != "" {
		t.Errorf("RequireMain skipped with %q, and it never skips", r.skipped)
	}
	for _, pkg := range []string{"withmain", "nomain"} {
		w := "testkit: RequireMain: example.invalid/c/" + pkg + " on darwin, linux, windows: "
		if !strings.Contains(r.failed, w) {
			t.Errorf("RequireMain with no ListAsHost failed with:\n%s\nwant it to hold %q", r.failed, w)
		}
	}
	if !strings.Contains(r.failed, "build constraints exclude all Go files in ") || !strings.Contains(r.failed, "cdep") {
		t.Errorf("RequireMain with no ListAsHost failed with:\n%s\nwant go's error that cdep builds no file with cgo off", r.failed)
	}
	if strings.Contains(r.logged, "listed as the host") {
		t.Errorf("RequireMain with no ListAsHost logged %q, want no host listing", r.logged)
	}
}
