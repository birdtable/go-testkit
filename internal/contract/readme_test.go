package contract_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// Each of the README's quick starts is one of internal/example/quickstart's test files, byte for byte,
// as a go block: the tiers compile and run those files, so the code a reader copies is code that
// builds and passes.
//
// What it costs when this fails: a reader copies a quick start that no longer compiles, or that
// shows a call testkit no longer has.
func TestTheReadmesQuickStartsAreTheQuickstartPackagesTests(t *testing.T) {
	t.Parallel()
	readme := string(read(t, filepath.Join(root, "README.md")))
	for _, name := range []string{"quickstart_test.go", "canary_test.go", "sizecap_test.go", "fake_test.go"} {
		file := filepath.Join(root, "internal", "example", "quickstart", name)
		if block := "```go\n" + string(read(t, file)) + "```\n"; !strings.Contains(readme, block) {
			t.Errorf("README.md holds no go block equal to %s; each quick start is its file, byte for byte", file)
		}
	}
}
