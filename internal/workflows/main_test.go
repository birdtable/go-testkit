package workflows

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain runs the package's tests in an environment of their own, with no network for a go they
// start, as testkit.RequireMain asks of every package of the module. The tests start git and bash,
// to run the test workflow's scope step in a repository of their own.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.GoOffline())
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}
