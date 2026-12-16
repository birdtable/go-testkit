package gate_test

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/birdtable/go-testkit/gate"
)

// A tools/gate command hands Run gate's steps and its own by name, and exits with the code Run gives.
// Here stderr is stdout too, so the output shows every line.
func Example() {
	steps := map[string]gate.Step{
		"contract":      gate.Contract(),
		"size":          gate.Size("ui/testdata"),
		"secrets-guard": gate.SecretsGuard(),
		// A step of your own: red past three arguments.
		"short": func(_ context.Context, args []string, stdout, stderr io.Writer) error {
			if len(args) > 3 {
				fmt.Fprintf(stderr, "short: %d arguments, 3 at most\n", len(args))
				return gate.ErrRed
			}
			fmt.Fprintln(stdout, "short: holds")
			return nil
		},
	}
	ctx := context.Background()
	out := os.Stdout // the stream an Example's Output is held against
	for _, args := range [][]string{{"short", "a", "b"}, {"short", "a", "b", "c", "d"}, {"layers"}} {
		fmt.Fprintln(out, gate.Run(ctx, steps, args, out, out))
	}
	// Output:
	// short: holds
	// 0
	// short: 4 arguments, 3 at most
	// 1
	// gate: no step "layers"
	// 2
}
