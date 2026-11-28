package canary

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain runs the package's tests in an environment of their own, with no network for the go that
// builds the acceptance test's program, as testkit.RequireMain asks of every package of the module.
// CANARY_VOLUMES, the folders CI's Windows job mounts volumes at, reaches volume_windows_test.go.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.GoOffline(), testkit.Keep("CANARY_VOLUMES"))
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}
