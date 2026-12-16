package config

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain runs the package's tests in the environment testkit's Main makes, as every package of
// gate does.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}

// TestHostedIsWhetherGitHubActionsIsSet: Hosted is true where GITHUB_ACTIONS holds any value but
// the empty one, and false where it is unset or empty, in the environment the process runs in.
//
// What it costs when this fails: a tier on a hosted runner is held to a budget timed on a person's
// machine and goes red for the runner's speed, or a tier on a person's machine is never held.
func TestHostedIsWhetherGitHubActionsIsSet(t *testing.T) {
	t.Parallel()
	v, set := os.LookupEnv("GITHUB_ACTIONS")
	if want := set && v != ""; Hosted() != want {
		t.Errorf("Hosted() is %t with GITHUB_ACTIONS %q (set: %t), and want %t", Hosted(), v, set, want)
	}
}
