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
	fmt.Println(gate.Run(ctx, steps, []string{"short", "a", "b"}, os.Stdout, os.Stdout))
	fmt.Println(gate.Run(ctx, steps, []string{"short", "a", "b", "c", "d"}, os.Stdout, os.Stdout))
	fmt.Println(gate.Run(ctx, steps, []string{"layers"}, os.Stdout, os.Stdout))
	// Output:
	// short: holds
	// 0
	// short: 4 arguments, 3 at most
	// 1
	// gate: no step "layers"
	// 2
}
