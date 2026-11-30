package testkit

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// claim is one hold Claim took, for the test it names; each is its own, so a release removes it alone.
type claim struct{ test string }

// claims is every hold a live test of this binary took by Claim, by cleaned path, in the order taken.
var claims = struct { //nolint:gochecknoglobals // what each live test of the binary holds, which Claim reads across parallel tests under its lock
	sync.Mutex
	held map[string][]*claim
}{held: map[string][]*claim{}}

// Claim claims each cleaned path in dirs for t until t ends (through t.Cleanup).
// It fails t with t.Errorf, naming the path and the other test, when a live test
// that is not t, an ancestor of t or a subtest of t already holds one of them.
// It sees the tests of this test binary only. It is safe to call from parallel tests.
func Claim(t testing.TB, dirs ...string) {
	t.Helper()
	name := t.Name()
	claims.Lock()
	defer claims.Unlock()
	for _, d := range dirs {
		p := filepath.Clean(d)
		if i := slices.IndexFunc(claims.held[p], func(c *claim) bool { return !related(c.test, name) }); i >= 0 {
			t.Errorf("Claim: %s is held by %s, a live test that is not %s, an ancestor or a subtest of it", p, claims.held[p][i].test, name)
			continue
		}
		c := &claim{test: name}
		claims.held[p] = append(claims.held[p], c)
		t.Cleanup(func() { release(p, c) })
	}
}

// related is whether the tests named a and b are one test, or one is an ancestor of the other.
func related(a, b string) bool {
	return a == b || strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}

// release removes the hold c on the path p.
func release(p string, c *claim) {
	claims.Lock()
	defer claims.Unlock()
	if claims.held[p] = slices.DeleteFunc(claims.held[p], func(h *claim) bool { return h == c }); len(claims.held[p]) == 0 {
		delete(claims.held, p)
	}
}
