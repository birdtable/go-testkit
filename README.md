<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/mark/go-testkit-banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/mark/go-testkit-banner-light.svg">
    <img src="docs/mark/go-testkit-banner-light.svg" width="327" alt="go-testkit">
  </picture>
</p>

# go-testkit

Go tests that run in an environment of their own.

<p>
  <a href="https://github.com/birdtable/go-testkit/releases"><img src="https://img.shields.io/github/v/release/birdtable/go-testkit?filter=v*" alt="Latest Release"></a>
  <a href="https://pkg.go.dev/github.com/birdtable/go-testkit"><img src="https://pkg.go.dev/badge/github.com/birdtable/go-testkit.svg" alt="Go Reference"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/birdtable/go-testkit.svg" alt="License"></a>
</p>

Your tests should not see your home folder, your git settings or the token in your shell, and they
should behave the same on Linux, macOS and Windows. go-testkit gives a test process and its children
a clean, allow-listed environment, and adds the helpers that tests of programs keep needing:
stand-in programs, a bounded rerun of the test binary, probes for what the system refuses, and
containment.

## Install

```bash
go get github.com/birdtable/go-testkit
```

The root module needs nothing beyond the standard library.

## Quick start

Call `Main` from your package's `TestMain`. Every test then runs where the person's home, git
settings and tokens cannot reach it.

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
// own, and none of the tokens or settings of the person who ran it.
func TestTheEnvironmentIsTheRunsOwn(t *testing.T) {
	t.Parallel()
	testkit.Isolated(t)
}
```

Need a variable through? Pass `testkit.Keep("MY_VAR")` to `Main`. Want no go a test starts to
fetch anything? Pass `testkit.GoOffline()`.

To be sure no package is left out, add one test at the module's root that calls
`testkit.RequireMain(t)`. It fails each package with tests whose `TestMain` does not call `Main`, on
Linux, macOS and Windows alike. A package that cannot call it opts out with a
`//testkit:unisolated <reason>` line in one of its test files.
A module whose package imports one built only with cgo passes `testkit.ListAsHost()` to `Main`, and
`RequireMain` then lists as the host does, with cgo on.

## What's inside

| Package | What it does |
|---|---|
| [`testkit`](https://pkg.go.dev/github.com/birdtable/go-testkit) | Runs a package's tests in an environment of their own, with checks (`NoLeaks`, `NoOpenFiles`, `Isolated`, `Dials`, `Claim` for a folder two live tests share), the test binary on PATH (`SelfOnPath`), a bounded rerun (`Rerun`, and `RerunPeak` and `RerunPeaks` with the child's peak resident size and, on macOS, its peak footprint, `RerunWaitDelay` for how long it reads a child's output once the child ends, and `RerunKillAt`, which kills the child and its process group at a marker line on Linux and macOS, for a test of what a crash leaves), probes (`Link`, `Modes`, `OtherAccount`), plants (`Socket`: a file that is not regular, inside a folder, on every system) and `Scale` for waits under `-race` and load. |
| [`fake`](https://pkg.go.dev/github.com/birdtable/go-testkit/fake) | Builds a stand-in program that prints, writes, runs and exits as told, the same on every system, in place of a shell script. |
| [`canary`](https://pkg.go.dev/github.com/birdtable/go-testkit/canary) | Plants fake secrets and fails the test if one reaches a file, a SQLite file, an entry of a zip archive, a log or a returned value, raw or encoded, never printing the value. |
| [`sizecap`](https://pkg.go.dev/github.com/birdtable/go-testkit/sizecap) | Proves a parser's size cap at its edge: an input of exactly the cap is taken, one byte more is refused with the caller's error, in bounded memory, for any format. |
| [`census`](https://pkg.go.dev/github.com/birdtable/go-testkit/census) | Experimental. Every identifier of the standard library that differs by system, and why, read from the files the go tool builds for each first-class port. |
| [`contain`](contain) | A module of its own: reruns the test binary inside a containment, so a test that signals or mounts reaches nothing outside it. |
| [`taskfile`](taskfile) | A module of its own: checks in a test that a repository's Taskfile.yml calls Go and keeps no logic in shell. |
| [`cmd/apigate`](https://pkg.go.dev/github.com/birdtable/go-testkit/cmd/apigate) | The API gate of one module: the systems differ only as declared, breaking changes are listed, and the stability marks hold. |
| [`cmd/census`](https://pkg.go.dev/github.com/birdtable/go-testkit/cmd/census) | Experimental. Prints the census of the standard library for the go on PATH: `go run github.com/birdtable/go-testkit/cmd/census`. |

`contain` and `taskfile` are separate modules, so a test binary that only isolates links none of
what they need:

```bash
go get github.com/birdtable/go-testkit/contain    # tests that signal or mount
go get github.com/birdtable/go-testkit/taskfile   # the test that checks Taskfile.yml
```

### Built on

The root module, `testkit`, `fake`, `canary`, `sizecap`, `census`, `cmd/apigate` and `cmd/census`, imports the standard library only. The other
two modules require what they are built on:

- [`kernel.org/pub/linux/libs/security/libcap/cap`](https://pkg.go.dev/kernel.org/pub/linux/libs/security/libcap/cap),
  in `contain`: the capability calls on Linux.
- [`github.com/birdtable/go-testkit`](https://pkg.go.dev/github.com/birdtable/go-testkit), in `contain`:
  the `Main` that `contain` is given to; and in both, the `Main` and `RequireMain` their own tests run
  under.
- [`go.yaml.in/yaml/v3`](https://pkg.go.dev/go.yaml.in/yaml/v3), in `taskfile`: reads Taskfile.yml.
- [`mvdan.cc/sh/v3`](https://pkg.go.dev/mvdan.cc/sh/v3), in `taskfile`: parses each command's shell,
  as go-task's interpreter does.

## A stand-in program

`fake` puts a small built program where your code expects a real one:

```go
tool := fake.Program(t, t.TempDir(), "tool", fake.PrintArgs(), fake.Exit(3))
```

Run `tool` as you would the real thing. It prints its arguments and exits 3, and no shell reads it.
A product adds steps of its own through `fake.Custom` and `fake.From`.

A stand-in never outlives its test. It ends when the test process that placed it ends, a killed one
among them, and at the latest at the test's deadline or 10 minutes after it starts, which
`fake.Within` sets. Either end gives code 125 and a stderr line that starts `fake: ended:`, so a test
tells it from the step's own exit. Where the test process cannot be watched (Linux before 5.3, or
another pid namespace), the limit alone ends it.

## No network

`testkit.NoNetwork()` holds the test process, and every process it starts, to loopback:

```go
code, err := testkit.Main(m, testkit.NoNetwork())
```

A dial to any other address fails with an error that names it, and an `httptest` server works.
Main sets the guard before any test runs, and proves it: a connect to `192.0.2.1:9` must be refused
by the guard, and one to a listener on `127.0.0.1` must succeed. `NoNetwork` is an option of `Main`
alone: `Isolate` runs no `Before`, so given one it returns an error and isolates nothing, and `Build`
and `BuildAt` refuse it too. All three refuse a `Before`, a containment's among them, as only `Main`
runs one, and `Build` and `BuildAt` refuse a `RerunEnv`, as only a `Rerun` calls one. On macOS the guard is the system
sandbox, set on the test process with `sandbox_init`. On Linux the test binary reruns in a user and
network namespace of its own, with only loopback up, and every start of the test binary inside it,
a fuzz worker or a helper child started by `os/exec`, stays inside. The guard is tested on macOS arm64 and Linux
amd64 and arm64. On macOS amd64 it is not tested: it is built and vetted by CI on every pull request.

Where the guard cannot be set, no test runs, and Main's error says why. `NoNetwork("windows")` names
a system where you accept running the tests with the network open. There Main prints one line to
stderr saying so, and runs them. The refusals:

| Refusal | Where | Main's error says | Test |
|---|---|---|---|
| A name in `NoNetwork(...)` that is no GOOS | every system | `"macos", which is no GOOS` | `TestNoNetworkRefusesANameThatIsNoGOOS` |
| `NoNetwork` given to `Isolate`, which runs no `Before` | every system | Isolate's error: `Isolate was given NoNetwork, an option of Main` | `TestIsolateGivenNoNetworkReturnsAnErrorAndChangesNothing`, `TestAMainOnlyOptionGivenToIsolateBuildOrBuildAtIsRefusedNamingIt` |
| `NoNetwork` or a `Before` given to `Isolate`, `Build` or `BuildAt`, or a `RerunEnv` to `Build` or `BuildAt`, alone or inside `Options` | every system | not Main's: Isolate's error, the Binary's `Run` on Stderr, or BuildAt's failure of the test, `<function> was given <option>, an option of Main` and `give it to Main` | `TestAMainOnlyOptionGivenToIsolateBuildOrBuildAtIsRefusedNamingIt` |
| The system has no guard | Windows, and all but macOS and Linux | `Windows gives an unprivileged process no way to refuse outbound connections and keep loopback` | `TestNoNetworkFailsMainNamingTheSystemWhereTheGuardCannotBeSet` |
| The process already runs in a sandbox | macOS (`sandbox-exec`, an agent's sandboxed shell) | `sandbox_init refused the profile`, and that the process already runs inside a sandbox | `TestNoNetworkFailsMainNamingTheSystemWhereTheGuardCannotBeSet` |
| The host refuses an unprivileged user namespace | Linux | `the system refused the namespace` | `TestNoNetworkFailsMainNamingTheSystemWhereTheGuardCannotBeSet` |
| As uid 0, `contain.Contain` comes before `NoNetwork` in `Main`'s options | Linux | `the system refused the namespace`, and `put NoNetwork before contain.Contain` | `TestAsUID0ARefusedNamespaceSaysToPutNoNetworkFirst`, `TestTheContainMarkerNoNetworkReadsIsContainsOwn` |
| As uid 0 outside `contain`, the system refuses a new user namespace, as a container's default seccomp profile does | Linux | `the system refused the namespace`, and `a container's seccomp profile` | `TestAsUID0ARefusedNamespaceSaysToPutNoNetworkFirst` |
| Loopback does not come up in the new namespace | Linux (Ubuntu's `kernel.apparmor_restrict_unprivileged_userns=1`) | `loopback could not be brought up in the new network namespace` | `TestALoopbackThatWillNotComeUpRefusesTheGuard` |
| An interface that is up and not loopback is in the tests' new namespace | Linux | `an interface that is not loopback is up in the guard's network namespace`, and its name | `TestAnInterfaceUpBesideTheGuardsLoopbackRefusesNamingIt` |
| The tests cannot read which network namespace they run in | Linux | `the network namespace the tests run in cannot be read`, and the link with its error | `TestAnUnreadableNetworkNamespaceLinkRefusesTheGuard` |
| The new namespace is the run's own | Linux | `the new network namespace is the one the run started in` | `TestAGuardLeftInTheRunsNetworkNamespaceRefuses` |
| The probe's connect was made, or failed some other way | every guarded system | `the probe's connection to 192.0.2.1:9 was made`, or `failed, but not with the guard's` | `TestTheProbeFailsAGuardThatHoldsNothing` |
| Setting the guard failed with an error, whatever its step said of done | every guarded system | the step's error, and Main's code is 1 or more | `TestAGuardStepThatErrsWithDoneFalseEndsTheRun` |
| The probe cannot reach loopback | every guarded system | `the probe could not reach its listener on loopback` | none: no guard of testkit's closes loopback |

With the `contain` module, put `NoNetwork` first: `testkit.Main(m, testkit.NoNetwork(), contain.Contain())`.
On Linux the tests run in a nested user namespace with your uid and gid. If you are not uid 0 they
hold no capability there. As uid 0 they hold every capability of that user namespace and none over
the network namespace, so the guard still holds.

On Linux the rerun's `GODEBUG` ends with `netdns=go`, after any settings you gave it. So the test
binary, and a Go program it starts with that environment, look names up with Go's own resolver, which
fails under the guard.

What it does not promise: a red test where the code under test swallows the error; `Dials`, below,
gives one for the dials it holds. Also outside the
guard is a daemon reached over a Unix socket, such as Docker's, or on macOS over a mach service, such
as nsurlsessiond for a background URL session: the daemon connects for itself. On Linux a
program a test starts that is not Go may look a name up through the C library, whose resolver can
reach nscd or systemd-resolved over a Unix socket and so carry the name out. Its connections still
fail. On macOS the sandbox counts every address of the host as localhost, so a connect to one of the
host's own addresses is allowed: a service the host runs on `0.0.0.0` is reachable through any of its
addresses, as it is through loopback. No packet of it leaves the machine.

### A dial the code swallows

`testkit.Dials(t)` makes a refused dial fail the test, whatever the code under test did with the
error, and Main's run with it:

```go
d := testkit.Dials(t)
client := &http.Client{Transport: &http.Transport{DialContext: d.DialContext}}
```

A dial through `d.DialContext`, or through `http.DefaultTransport`, reaches loopback and is counted
by `d.Loopback()`. `localhost` is dialed as `127.0.0.1`, then `::1`, and never looked up. A dial to
any other address is refused before it is made, and the test fails at its end naming the address.
Dials holds the transport `http.DefaultTransport` points to, in place, for the test's time, with no
proxy, so `http.DefaultClient`, `http.Get` and a client or RoundTripper that took the transport
before the test, at init or in `TestMain`, are held too; at the test's end the transport dials and
proxies through its own functions again. The transport chooses its protocols, HTTP/2 or HTTP/1.1,
once, at the first call that needs them, its first request, `Clone`, `CloseIdleConnections` and
`NewClientConn` (even where its dial then fails) among them, from what it and the process hold
then: its TLS config, dial functions and protocol settings, and the process's `GODEBUG`,
`http2client` and the like. `Dials` leaves that choice to the transport, and closes its idle
connections only once it has chosen, so a connection pooled before the test is dialed again through
the guard (`TestAConnectionPooledBeforeDialsIsDialedAgainThroughTheGuard`). On the stock
`http.DefaultTransport`, a TLS config put in whole after `Dials`, `t.Setenv("GODEBUG", ...)` or
`RegisterProtocol("https", ...)` goes as it would with no `Dials`, in that test and later ones
(`TestAStockTransportChoosesAtItsFirstRequestUnderDialsAsWithNone`). A package that builds its
client at init from `http.DefaultTransport.Clone()` has the transport choose then, before any test
runs. What still differs:

1. A transport with none of `ForceAttemptHTTP2`, `Protocols`, `TLSNextProto`, `TLSClientConfig`,
   `DialContext` and `Dial` set, `&http.Transport{}` with timeouts alone, would read the guard's
   `DialContext` as a dial of its own and choose HTTP/1.1, so the run's first `Dials` closes its idle
   connections, and so has it choose, before the write. A TLS config or `GODEBUG` set after that isn't
   chosen for: such a transport given a TLS config after `Dials` speaks HTTP/2, where with no `Dials`
   it would speak HTTP/1.1 (`TestAFreshTransportChoosesAtTheRunsFirstDials`). Put the TLS config on it
   before the run's first `Dials`.
2. A transport that dials TLS through a function of its own, `DialTLSContext` or `DialTLS`, is
   copied at each `Dials` (below). `Clone`, which makes the copy, has the transport itself choose
   at the run's first `Dials`: put back at a test's end, it speaks as it chose then, and a change
   set on it after reaches only a later `Dials`' copy. The copy holds the fields the transport held
   at that `Dials`, its TLS config, `ForceAttemptHTTP2` and `Protocols` among them, and a change
   to the transport after it doesn't reach the copy. But the copy doesn't hold the choice: it
   chooses for itself at its first request in the test, from those fields and the `GODEBUG` of
   that moment. Where the transport chose HTTP/2, the choice wrote "h2" into its TLS config, which
   the copy carries, so `t.Setenv("GODEBUG", "http2client=0")` after `Dials`, or `ForceAttemptHTTP2`
   set false on the copy through the variable, fails the copy's requests to an HTTP/2 server
   ("malformed HTTP response", or EOF) where with no `Dials` the transport would speak HTTP/1.1
   (`TestACopiedTransportChoosesAtItsFirstRequestInTheTest`). Set `GODEBUG` and the fields before
   the transport's first request and the run's first `Dials`: that holds. A transport that already
   chose HTTP/2 by a request of its own, then has `GODEBUG` or a field like these set, fails under
   `Dials` even when that comes before the run's first `Dials`, where with no `Dials` it keeps
   HTTP/2.
3. A transport on which each of the fields 1 names that was set is set back to its zero value after
   the run's first `Dials`, before its first request, chooses HTTP/1.1, where with no `Dials` it
   would choose HTTP/2, as the guard's `DialContext` stays.
4. On a Go whose `net/http` names the transport's once otherwise, `Dials` does for every transport
   what it does in 1, so the stock transport chooses at the run's first `Dials` too, and a TLS config
   put in whole after it leaves the run on HTTP/1.1. `TestDialsFindsTheTransportsOnce` fails on that
   Go.

A test may instead use a client of its own (`httptest.Server.Client()`), but `Dials` doesn't see
that client: nothing it dials is counted or refused.
Where `http.DefaultTransport` is not an `*http.Transport`,
or dials TLS through a function of its own, Dials puts a copy that dials through the guard in the
variable for the test's time instead, and puts back the one it found. `Dials` and `Isolated` work
in either order. Main returns 1 and
an error naming each refused dial, so a dial a goroutine makes after its test ended, through
`d.DialContext` or a transport or client that holds it, still fails the run. It needs no
`NoNetwork`, and works on every system.

| Refused | Says | Test |
|---|---|---|
| A dial to an address that is not loopback, a name other than `localhost` among them, through `DialContext` or `http.DefaultTransport` | the test fails at its end, `Dials refused 1 dials`, and the dial | `TestADialOffTheMachineIsRefusedAndFailsTheTestNamingIt`, `TestTheDefaultTransportIsHeldAndALaterTestGetsItBack` |
| The same through a client or RoundTripper that took `http.DefaultTransport` before `Dials` | the test fails at its end, `Dials refused 1 dials`, and the dial | `TestAClientThatTookTheDefaultTransportBeforeDialsIsHeld` |
| A proxy of `http.DefaultTransport`'s own, or a dial of its own, a TLS dial among them, while `Dials` holds it | no proxy, and the guard's dial; at the test's end, its own again | `TestTheTransportDialsAndProxiesThroughItsOwnAgainAfterTheTest`, `TestATransportDialsCannotHoldInPlaceIsCopiedForTheTest` |
| A network other than tcp and udp, a Unix socket's among them, or a port that is not a number | the dial's error, `it lets through tcp and udp to loopback alone` | `TestDialsLetsThroughLoopbackAloneWithoutALookup` |
| Any refused dial in Main's run, a dial after its test ended through `DialContext` among them | Main's error, `Dials refused 2 dials`, and each dial | `TestADialRefusedByDialsFailsMainsRun` |
| A second `Dials` while one holds the transport | the test fails, `another Dials holds http.DefaultTransport` | `TestASecondDialsWhileOneHoldsTheTransportFailsTheTest` |
| `Dials` in a parallel test, as the transport is the process's | `t.Setenv`'s panic | `TestDialsInAParallelTestPanics` |

What it cannot see: a raw syscall (`syscall.Connect`) or cgo's own connect, which go past Go's `net`
package; a child process, whose dials are its own; a dial the code makes with a dialer it builds
without `DialContext`: `net.Dial`, a `net.Dialer` of its own, or an `http.Transport` of its own, a
clone of `http.DefaultTransport` among them, and so an `http.Client` whose `Transport` is one,
`http.DefaultClient` with a `Transport` of its own among them; a `DialContext` or `DialTLSContext`
the code writes to the held transport after `Dials`, which takes those dials past `Dials`, neither
counted nor refused; a protocol registered on the
transport with `RegisterProtocol`, HTTP/3 or x/net/http2 among them, whose round tripper dials by
itself, as no registration can be seen (and a later registration isn't always silent: where the
transport's choice took HTTP/2, it registered `https`, so `RegisterProtocol("https", ...)` after
the choice panics); a request on a connection the transport opened before the
test and had in use as `Dials` took it, which needs no dial; where
`Dials` puts a copy in the variable, a client or RoundTripper that took the transport before the
test; and a dial through `http.DefaultTransport`, `http.DefaultClient` or `http.Get` after the test
ended, as `Dials` lets go of the transport at the test's end, so a goroutine leaked past the test
dials through the transport's own dial, unheld (`TestADefaultClientDialAfterTheTestEndedGoesPastDials`).

To hold the transport in place, the first `Dials` of the run writes its `DialContext` and `Proxy`
once, each to a function that asks which `Dials` holds it; a later test's start and end are then an
atomic store, so a goroutine leaked past a test races no write under `-race`. A goroutine that uses
the transport at that first write, one started before the test or leaked by an earlier one, races
it, and so, where `Dials` puts a copy in the variable, does one that reads the variable as the copy
goes in or comes out.
A connection the transport opened before `Dials` held it and still had in use then, or one that a
goroutine started before the test opened in the moment the run's first `Dials` took the transport,
before its write, can go back to the transport's pool, and
a later request in the test rides it with no dial, so `Dials` neither counts nor refuses it.
`NoNetwork` refuses all of these at the system on macOS and Linux, but counts none of them.

## Systems

Each release is tested by CI at its tagged commit, on GitHub's runners macos-latest (macOS arm64),
ubuntu-latest (Linux amd64), ubuntu-24.04-arm (Linux arm64), windows-latest (Windows amd64) and
windows-11-arm (Windows arm64). Windows arm64 is tested without the race detector, as Go has none on
windows/arm64; the others run with it. macOS on amd64 is built and vetted, not tested. AIX, illumos
and Solaris are built, vetted and linted, not tested.

Where a system cannot do something, go-testkit skips the test with a named reason, and never fails
it. The main ones:

- **Windows:** `Link` skips with `NoLinks` where Developer Mode is off, and `SelfOnPath` fails `Main` there, `Modes` skips with `NoModes`,
  and `Running.Terminate` returns an error that wraps `errors.ErrUnsupported`.
- **AIX, illumos and Solaris:** `HoldRead` skips with `NoHold`.
- **`contain`** works on Linux and Windows. On macOS and any other system, and where a host refuses
  user namespaces, `contain.Contained` skips with the reason. `ContainMounts` keeps the mount
  capability on Linux alone: elsewhere it is `Contain`, and `contain.ContainedMounts` skips with
  `NoContainment`. [contain/README.md](contain/README.md) has the details.

Each call's doc on [pkg.go.dev](https://pkg.go.dev/github.com/birdtable/go-testkit) says what
differs by system.

## Stability

v0: the API may change between minor versions.

## Contributing

Issues and pull requests are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) says how to run the tests.

## Security

Please report a vulnerability privately. [SECURITY.md](SECURITY.md) says how.

## License

[Apache-2.0](LICENSE)
