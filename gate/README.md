# testkit/gate

The Go a repository's Taskfile.yml calls in place of shell, for the steps of its tiers that had pipes,
awk, loops or a scratch folder: a tier's time budget, the promise index against the last tag, the
size of the code under a ceiling, and the guard in front of a secrets scan. Each birdtable library had
its own copy of these, in shell or in a Go command of its own; this module is the one copy, proved once.

`github.com/birdtable/go-testkit/gate` is a module of its own beside `github.com/birdtable/go-testkit`,
so that the root keeps to the standard library and a test binary that only isolates links none of it.
gate imports the standard library only. A repository takes it in a thin command of its own,
`tools/gate`, with its own go.mod, whose main hands `gate.Run` the steps by name, gate's and its own,
with a context that ends at an interrupt, and exits with the code `Run` gives:

```go
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/birdtable/go-testkit/gate"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := gate.Run(ctx, map[string]gate.Step{
		"budget":        gate.Budget{}.Step(),
		"contract":      gate.Contract(),
		"size":          gate.Size("ui/testdata"),
		"secrets-guard": gate.SecretsGuard(),
		"layers":        layersStep, // the repository's own
	}, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
```

Its Taskfile.yml runs a step from the repository's top:

```yaml
size:
  cmds:
    - cmd: go -C tools/gate run . -top {{.ROOT_DIR}} size 9000
```

It is built on `os/exec`, the go tool, git, and hatch, which `Budget` runs from the repository's
`tools/hatch.mod`, and adds one copy, made and proved once, of the steps each library kept in shell or
in a command of its own, with one meaning for each exit. The repository configures the steps it hands
`Run` and their arguments (`Budget`'s fields, the paths `Size` leaves out, the ceiling its Taskfile.yml
gives `size`) and the files the steps read: `budgets.yaml`, and `api/contract.txt` with its break files.

## What a step's exit says

- 0: the step holds.
- 1: it does not, or could not finish, or a line it wrote to stdout or stderr was not written. A step
  that is red says why on stderr.
- 2: the step was given arguments it does not take, or no step, or one `Run` was not handed.

## The steps

- `budget <tier> start|end <run>` times a tier and holds it to its row of `budgets.yaml` by
  `hatch budget`, from the repository's `tools/hatch.mod`. `start` writes `.task/budget/<tier>.<run>`
  with the time and the load; `end` reads it, takes it away, and is red past the budget. The row is the
  tier's own on the kind of host `budgets.yaml`'s host line names, in Go's spelling (`darwin-arm64`)
  or uname's (`Darwin-arm64`); a release on one of `Budget.SessionHosts` takes the session row. A
  hosted runner (`GITHUB_ACTIONS` set) and any other kind of host print the time and that no budget
  applies. A tier in `Budget.Loaded` is excused by the load it started at.
- `contract` holds `api/contract.txt` to the last `v` tag's copy: a line taken back since that tag is
  red unless `api/breaks/<tag>.contract.txt` lists it. A tag on HEAD itself is not the last tag, so a
  release is held to the one before. A shallow clone is red, since the last tag may not be in it.
- `size <ceiling>` prints the count of the non-test Go lines git lists, tracked or not and not
  ignored, outside `tools/` and each path handed to `Size`, and is red above the ceiling.
- `secrets-guard` is red where a secrets scan of history would scan none: git reads no repository, the
  repository is a folder above the tree, or it has no commit.

`Command`, `Tool`, `Git`, `Together`, `Report`, `Exited`, `Child` and `NoArgs` are what a repository's
own steps run children with.

## Working here

gate's members are the root Taskfile's `gate-*` tasks, which run in this folder. Its tests run hatch
from the root's `tools/hatch.mod`. Its API gate files are in `api/`, and its tags are `gate/v*`.

Experimental: before v1 any name may change.

Licensed under Apache-2.0; see LICENSE.
