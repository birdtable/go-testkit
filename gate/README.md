# testkit/gate

The checks a Taskfile.yml runs before a commit, a push or a release, written in Go instead of shell, for Go repositories that use go-task.

- **One Go command in place of shell steps.** Your `tools/gate` program hands `Run` its steps by name, and your Taskfile.yml calls it with one `go run` line per step.
- **Tier budgets.** `budget` times a tier, such as pre-commit or release, and fails it past its row in `budgets.yaml`, checked by hatch.
- **API promises against the last tag.** `contract` fails when a line of `api/contract.txt` that the last `v` tag had is gone, unless a breaks file lists it.
- **A size ceiling.** `size` counts the non-test Go lines git lists and fails above the number you give it.
- **A guard for secrets scans.** `secrets-guard` fails where a scan of history would scan nothing: no repository, a repository above your tree, or no commit.
- **Three exit codes:** 0 when a step holds, 1 when it doesn't, 2 for a step or argument it doesn't know. A step that fails says why on stderr.
- **Helpers for your own steps:** `Command`, `Tool`, `Git`, `Together` and `Report` run children the same way gate's own steps do.

## Install

```sh
go get github.com/birdtable/go-testkit/gate@v0.1.0
```

gate needs Go 1.27.4 or later. Its steps run `go` and `git` from your `PATH`. `budget` also runs hatch, pinned in your repository's `tools/hatch.mod`.

## Quick start

A `tools/gate` command with its own go.mod hands `Run` the steps it wants, gate's and its own:

```go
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
```

In your own `main`, pass `os.Args[1:]`, `os.Stdout` and `os.Stderr`, use a context from `signal.NotifyContext` so an interrupt stops the step, and exit with the code `Run` returns. Your Taskfile.yml then runs a step from the repository's top:

```yaml
size:
  cmds:
    - cmd: go -C tools/gate run . -top {{.ROOT_DIR}} size 9000
```

## The steps

| step | arguments | what it does |
|---|---|---|
| `budget` | `<tier> start\|end <run>` | `start` records the time and the 1-minute load in `.task/budget/`. `end` reads that record back and fails past the tier's row in `budgets.yaml`. Configure it with `Budget`'s fields. |
| `contract` | none | Holds `api/contract.txt` to the last `v` tag's copy. A release is held to the tag before its own, and a shallow clone fails. |
| `size` | `<ceiling>` | Prints the count of non-test Go lines outside `tools/` and the paths you pass to `Size`, and fails above the ceiling. |
| `secrets-guard` | none | Fails where git reads no history of this tree's own. |

## Packages

| package | what it is |
|---|---|
| `github.com/birdtable/go-testkit/gate` | `Run`, the steps above, and the helpers your own steps run children with. Built on `os/exec`, the go tool, git and hatch. |

gate's one direct requirement is `github.com/birdtable/go-testkit` v0.14.0, which its own tests use to run in an environment that can't see your home folder, git settings or tokens. The package you import uses the standard library alone.

## Platforms

Linux and Windows on amd64 and arm64, and macOS on arm64. `Load` returns `""` on Windows, which has no load average, so a `budget` start there records no load. On a hosted CI runner (`GITHUB_ACTIONS` set), `budget` prints the time and applies no budget.

## Compared with

- **Shell in Taskfile.yml:** fine for one-line commands. go-task runs shell through its own interpreter, which behaves differently on Windows, and no vet, build or lint reads it.
- **[Mage](https://magefile.org):** pick it when you'd rather replace go-task with targets written in Go.
- **A `tools/` command of your own:** pick it when you need one or two steps and none of gate's.

## Status

v0.x and experimental: any name may change before v1. Changes are listed in [CHANGELOG.md](../CHANGELOG.md), and gate's releases are tagged `gate/v*`.

## Docs

The API is on [pkg.go.dev](https://pkg.go.dev/github.com/birdtable/go-testkit/gate). To report a security issue, see [SECURITY.md](../SECURITY.md).

## License

Apache-2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE).
