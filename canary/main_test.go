package canary

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain runs the package's tests in an environment of their own, with no network for the go that
// builds the acceptance test's program, as testkit.RequireMain asks of every package of the module.
// CANARY_VOLUMES, the folders CI's Windows job mounts volumes at, reaches volume_windows_test.go, and
// so does GITHUB_ACTIONS, by which it knows it runs on CI.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.GoOffline(), testkit.Keep("CANARY_VOLUMES", "GITHUB_ACTIONS"))
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}
