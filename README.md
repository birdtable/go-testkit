<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/mark/go-testkit-banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/mark/go-testkit-banner-light.svg">
    <img src="docs/mark/go-testkit-banner-light.svg" width="327" alt="go-testkit">
  </picture>
</p>

# go-testkit

Go tests that can't see your home folder, your git settings or the tokens in your shell, on Linux, macOS and Windows.

[![Latest Release](https://img.shields.io/github/v/release/birdtable/go-testkit?filter=v*)](https://github.com/birdtable/go-testkit/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/birdtable/go-testkit.svg)](https://pkg.go.dev/github.com/birdtable/go-testkit)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

## Features

- One call in `TestMain` gives every test, and every program it starts, a clean environment: its own home, temp folder and git config, and only the variables you let through.
- Give one child program folders of its own by what they hold (settings, state, cache and so on) with `ChildEnv`, whatever variables name them on the system. Two calls play two machines.
- Plant fake secrets and fail the test if one shows up in a file, a SQLite file, a zip, a log or a returned error, raw or encoded as hex, base64, URL escapes or UTF-16. The failure never prints the value.
- Hold your tests, and every process they start, to loopback with `NoNetwork`. The system enforces it (the macOS sandbox, a Linux network namespace), and it's checked before any test runs.
- Stand-in programs instead of shell scripts: they behave the same on every system and never outlive the test.
- Start a program you built, or one installed on disk, as a process tree that ends with the test, at its timeout or before the test's deadline: nothing it started is left running.
- Split a package's slow tests among several processes with `Shards`, when they change the environment or the working folder and so can't run in parallel. It still reads as one `go test` run, with one timeout.
- Prove a parser's size cap at its exact edge, in bounded memory, for any format.
- Catch leaked goroutines, leaked open files, and a blocked dial your code swallowed.
- The root module uses the standard library only.

## Install

```sh
go get github.com/birdtable/go-testkit
```

You need Go 1.27.4 or later.

## Quick start

Call `Main` from your package's `TestMain`, and every test runs where your home, git settings and
tokens can't reach it:

```go
package quickstart_test

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain runs the package's tests in an environment of their own,
// and fails the run if a test leaks a goroutine.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err)
	}
	os.Exit(testkit.NoLeaks(code))
}

// Each test sees a home, a temp folder and git settings of the run's
// own, and none of the tokens or settings of whoever ran it.
func TestTheEnvironmentIsTheRunsOwn(t *testing.T) {
	t.Parallel()
	testkit.Isolated(t)
}
```

Need a variable through? Pass `testkit.Keep("MY_VAR")` to `Main`. To be sure no package forgets
`Main`, add one test at the module's root that calls `testkit.RequireMain(t)`.

Check that a secret stays out of your logs and errors, with `canary`:

```go
package quickstart_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit/canary"
)

// signIn stands in for your code, which must keep the token out of its log and its errors.
func signIn(dir, token string) error {
	line := fmt.Sprintf("signing in with a token of %d bytes\n", len(token))
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(line), 0o600); err != nil {
		return fmt.Errorf("writing the log: %w", err)
	}
	return errors.New("sign-in failed")
}

// The token reaches no file under the app's folder, and not the error it returns.
func TestTheTokenStaysOutOfTheLogAndTheError(t *testing.T) {
	t.Parallel()
	secrets := canary.New(t, "token")
	dir := t.TempDir()
	err := signIn(dir, secrets.Get("token"))
	secrets.Files(dir)
	secrets.Value("signIn's error", err)
}
```

Prove a parser's size cap, with `sizecap`:

```go
package quickstart_test

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/birdtable/go-testkit/sizecap"
)

// A parse capped at 64 KiB takes exactly 64 KiB, and rejects a byte more with its own error.
func TestTheParseTakesItsCapAndRejectsAByteMore(t *testing.T) {
	t.Parallel()
	const maxSize = 64 << 10
	errTooBig := errors.New("input over 64 KiB")
	parse := func(r io.Reader) error { // your parser
		b, err := io.ReadAll(io.LimitReader(r, maxSize+1))
		if err != nil {
			return fmt.Errorf("reading the input: %w", err)
		}
		if len(b) > maxSize {
			return errTooBig
		}
		return nil
	}
	sizecap.Prove(t, maxSize, errTooBig, parse)
}
```

Put a stand-in where your code expects a real program, with `fake`:

```go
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
```

Keep the network out with `testkit.Main(m, testkit.NoNetwork())`. A dial to anything but loopback
then fails with an error that names the address, and an `httptest` server still works.

## Packages

| Package | What it does |
|---|---|
| [`testkit`](https://pkg.go.dev/github.com/birdtable/go-testkit) | Runs a package's tests in an environment of their own, with checks for leaked goroutines (`NoLeaks`), open files (`NoOpenFiles`) and dials (`Dials`, `NoNetwork`), a bounded rerun of the test binary (`Rerun`, and `RerunKillAt`, which kills it and its children at a line it prints, to test what a crash leaves behind), a split of the tests among child processes (`Shards`), and plants and probes for what a system won't allow (`Link`, `HardLink`, `Modes`, `Socket`). |
| [`canary`](https://pkg.go.dev/github.com/birdtable/go-testkit/canary) | Plants fake secrets and fails the test if one reaches a file, a zip, a stream or a returned value. |
| [`sizecap`](https://pkg.go.dev/github.com/birdtable/go-testkit/sizecap) | Proves a parser takes exactly its cap and rejects one byte more. |
| [`fake`](https://pkg.go.dev/github.com/birdtable/go-testkit/fake) | Builds a stand-in program that prints, writes, runs and exits as told. |
| [`census`](https://pkg.go.dev/github.com/birdtable/go-testkit/census) | Experimental. Every identifier of the standard library that differs by system, and why. |
| [`cmd/apigate`](https://pkg.go.dev/github.com/birdtable/go-testkit/cmd/apigate) | Checks a module's API: breaking changes, stability marks, and that systems differ only as declared. |
| [`cmd/census`](https://pkg.go.dev/github.com/birdtable/go-testkit/cmd/census) | Experimental. Prints the census for the go on your `PATH`. |
| [`contain`](contain) | A module of its own. Reruns the test binary in a containment, so a test that sends signals or mounts reaches nothing outside it. |
| [`taskfile`](taskfile) | A module of its own. Checks that a Taskfile.yml calls Go and keeps no logic in shell. |
| [`gate`](gate) | A module of its own. The steps a Taskfile.yml calls in place of shell: a tier's time budget, the promise index against the last tag, the code's size and the guard in front of a secrets scan. |

`contain`, `taskfile` and `gate` are separate modules, so a test binary that only isolates links none
of what they need. The root module requires no other module. What each of the other three requires, and
what for:

- `contain`: `github.com/birdtable/go-testkit` v0.5.0, whose `Main` it is an option of, and
  [libcap's `cap`](https://pkg.go.dev/kernel.org/pub/linux/libs/security/libcap/cap), on Linux, to drop
  the tests' capabilities and set a capability on every thread.
- `taskfile`: `github.com/birdtable/go-testkit` v0.5.0, for its own tests' `Main`;
  [yaml](https://pkg.go.dev/go.yaml.in/yaml/v3) to read Taskfile.yml; and
  [`mvdan.cc/sh`](https://pkg.go.dev/mvdan.cc/sh/v3) to parse its commands' shell.
- `gate`: `github.com/birdtable/go-testkit` v0.14.0, for its own tests' `Main`. Its code imports the
  standard library only.

A few names say less than they do:

- `Isolated(t)` doesn't isolate anything. It checks that `Main` already did.
- `NoLeaks(code)` takes and returns your exit code: call it last in `TestMain`, as in `os.Exit(testkit.NoLeaks(code))`.
- `Dials(t)` makes no dial. It holds `http.DefaultTransport` to loopback for one test, and fails the test for any other dial, even one your code ignored.
- `Socket` plants a socket file with nothing listening, for code that must reject a file that isn't regular.
- `fake.Main` is the `main` of your own stand-in, built with `fake.From`, not a `TestMain`.

## Platforms

Every release is tested on Linux (amd64 and arm64), macOS (arm64) and Windows (amd64 and arm64).
Intel macOS is built and vetted but not tested.

- When a system can't do something, the test is skipped with a named reason, never failed. On Windows
  without Developer Mode, `Link` skips; `Modes` always skips there.
- `NoNetwork` works on macOS and Linux. Elsewhere `Main` stops with an error that says why, unless you
  name the system, as in `NoNetwork("windows")`, to run there with the network open.
- `RerunKillAt` works on Linux and macOS. Elsewhere it starts nothing and returns an error that matches
  `errors.ErrUnsupported`.
- `OutsideJobs` works on Windows on a GitHub-hosted runner. Elsewhere it starts nothing and fails the
  test, with an error that says why.
- `Shards` works on every system. A run with coverage, a profile, `-bench` or `-fuzz`, or under `contain.ContainMounts`, stays in one process.
- `contain` works on Linux and Windows. See [contain/README.md](contain/README.md).

## Compared with

- **The helper-process pattern** (`TestHelperProcess` rerunning `os.Args[0]`): needs no library, but
  each test writes its own stand-in, and a shell-script stand-in won't run the same on Windows. `fake`
  is one stand-in that does what its steps say, everywhere.
- [**`goleak`**](https://github.com/uber-go/goleak): fails on any goroutine still running when tests
  end. `NoLeaks` fails only on goroutines blocked forever, so a worker you meant to keep doesn't trip it.
- [**`testscript`**](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript): runs command
  transcripts in a fresh folder with a reset environment. Pick it when your tests read best as scripts
  of commands.

## Status

go-testkit is v0, so the API may still change between minor versions. Every change is listed in the
[CHANGELOG](CHANGELOG.md) and on the [releases page](https://github.com/birdtable/go-testkit/releases).

## Docs

- [API reference](https://pkg.go.dev/github.com/birdtable/go-testkit): each call's doc says what differs by system
- [contain/README.md](contain/README.md)
- [Contributing](CONTRIBUTING.md)
- [Reporting a security problem](SECURITY.md): please don't open a public issue.

## License

[Apache-2.0](LICENSE). See also [NOTICE](NOTICE).
