package homevars_test

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/internal/signalguard"
)

// TestMain runs the package's tests in an environment of their own, with no network for a go they
// start, as testkit.RequireMain asks of every package of the module.
func TestMain(m *testing.M) {
	if err := signalguard.Check(); err != nil {
		panic(err)
	}
	code, err := testkit.Main(m, testkit.GoOffline())
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}
