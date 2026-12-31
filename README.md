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

- One call in `TestMain` gives every test, and every program it starts, a clean home, temp folder and git config.
- Fake secrets that fail the test if one shows up in a file, a zip, a log or an error, raw or encoded.
- No network but loopback, held by the system itself on macOS and Linux.
- Stand-in programs in place of shell scripts, the same on every system.
- Programs a test starts with `Build` or `Program` end with it, and so does everything they started.
- Leaked goroutines, files left open and hidden network dials fail the tests.
- A parser's size cap, proved at its exact edge.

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

For more, see the tests for [`canary`](internal/example/quickstart/canary_test.go), [`sizecap`](internal/example/quickstart/sizecap_test.go) and [`fake`](internal/example/quickstart/fake_test.go).

Keep the network out with `testkit.Main(m, testkit.NoNetwork())`. A dial to anything but loopback
then fails with an error that names the address, and an `httptest` server still works.

## Packages

| Package | What it does |
|---|---|
| [`testkit`](https://pkg.go.dev/github.com/birdtable/go-testkit) | Runs a package's tests in an environment of their own, with checks for leaked goroutines (`NoLeaks`), open files (`NoOpenFiles`) and dials (`Dials`, `NoNetwork`), a bounded rerun of the test binary (`Rerun`, and `RerunKillAt`, which kills it and its children at a line it prints, to test what a crash leaves behind), a child program's own folders (`ChildEnv`), a split of the tests among child processes (`Shards`), and plants and probes for what a system won't allow (`Link`, `HardLink`, `Modes`, `Socket`). |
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
