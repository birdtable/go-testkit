package gate

import (
	"os"
	"strings"
	"testing"
)

// TestTheReadmesQuickStartIsTheExample: README.md's quick start is example_test.go, byte for byte, as
// a go block, and the tests run that file's Example and hold its output.
//
// What it costs when this fails: a reader copies a quick start that no longer compiles, or that shows
// a call gate no longer has.
func TestTheReadmesQuickStartIsTheExample(t *testing.T) {
	t.Parallel()
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile("example_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if block := "```go\n" + string(example) + "```\n"; !strings.Contains(string(readme), block) {
		t.Error("README.md holds no go block equal to example_test.go; its quick start is that file, byte for byte")
	}
}
