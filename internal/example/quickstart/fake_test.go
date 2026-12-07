package quickstart_test

import (
	"errors"
	"os/exec"
	"testing"

	"github.com/birdtable/go-testkit/fake"
)

// A stand-in for a program your code runs: it prints its arguments and exits 3, on every system.
func TestAStandInDoesWhatItsStepsSay(t *testing.T) {
	t.Parallel()
	tool := fake.Program(t, t.TempDir(), "tool", fake.PrintArgs(), fake.Exit(3))

	cmd := exec.CommandContext(t.Context(), tool, "deploy", "--dry-run") //nolint:gosec // G204: the stand-in this test placed
	out, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("tool ended with %v, want exit status 3", err)
	}
	if string(out) != "deploy\n--dry-run\n" {
		t.Errorf("tool printed %q, want its arguments, one to a line", out)
	}
}
