package contract_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// The README's quick start is internal/example/quickstart's quickstart_test.go, byte for byte, as a
// go block, and the README links that package's other three examples: the tiers compile and run all
// four files, so the code a reader copies or follows a link to is code that builds and passes.
//
// What it costs when this fails: a reader copies a quick start that no longer compiles, or that
// shows a call testkit no longer has, or finds no way to an example.
func TestTheReadmeHoldsTheQuickStartAndLinksTheOtherExamples(t *testing.T) {
	t.Parallel()
	readme := string(read(t, filepath.Join(root, "README.md")))
	file := filepath.Join(root, "internal", "example", "quickstart", "quickstart_test.go")
	if block := "```go\n" + string(read(t, file)) + "```\n"; !strings.Contains(readme, block) {
		t.Errorf("README.md holds no go block equal to %s; the quick start is that file, byte for byte", file)
	}
	for _, name := range []string{"canary_test.go", "sizecap_test.go", "fake_test.go"} {
		link := "](internal/example/quickstart/" + name + ")"
		if !strings.Contains(readme, link) {
			t.Errorf("README.md has no link to internal/example/quickstart/%s; it links each example it does not show", name)
		}
		read(t, filepath.Join(root, "internal", "example", "quickstart", name))
	}
}
