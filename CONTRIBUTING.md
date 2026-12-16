# Contributing

Issues and pull requests are welcome. For a bug, the Bug form asks for the testkit version, the Go
version, the system and the shortest test that shows it. For a feature, say what your tests need, not
only the API you want; a need can often be met another way. Security problems go to
[SECURITY.md](SECURITY.md), never to an issue.

## Running the tests

The tools are pinned in `tools/` and built by `go tool` on first use, so nothing is installed on your
machine. [Task](https://taskfile.dev) runs them:

```bash
git clone https://github.com/birdtable/go-testkit && cd go-testkit
go tool -modfile=tools/task.mod task hooks      # maintainers only, once per clone: git runs hooks/pre-push
go tool -modfile=tools/task.mod task pre-push   # what a push runs: hatch leak, and no test
go tool -modfile=tools/task.mod task ci         # what CI runs beside go test and govulncheck
go tool -modfile=tools/task.mod task release    # what a release runs: the whole suite, shuffled
```

What runs where:

- **A push** runs `hooks/pre-push` in a maintainer's clone, which is `hatch leak` (pinned in
  `tools/hatch.mod`) and nothing else: it refuses a change under `hooks/` that the maintainer has not
  allowed, reads what the push adds for home paths, emails, session links and the maintainers' private
  names, and refuses the push where that list of names is not on the machine; gitleaks reads its
  commits, and `go build` and `go vet` run on the packages it changes. It runs no test, race,
  vulnerability or lint step. As a contributor, leave `task hooks` out and push as you would to any
  repository: CI reads every pull request the same.
- **CI** (`.github/workflows/test.yml`) runs on every pull request. It calls the shared `go-lib.yml`
  of birdtable/ci, which runs go test with the race detector, shuffled, with no skip, in each of the
  four modules, on Linux and Windows (amd64 and arm64) and macOS (Windows on arm64 has no race
  detector), with go vet, golangci-lint, govulncheck for linux and the dependency, docs and workflow
  checks. Its own jobs run govulncheck for darwin and windows, a check of the code and its history against the project's own coding rules, and
  `task ci` on Linux and Windows, whose members set `GOOS` for each system themselves: gofmt, vet and
  build for every system with aix, illumos and solaris, golangci-lint, actionlint, the module graph,
  the API gate, the size ceiling, gitleaks over the history, go mod verify and tidy, the licences,
  and a parse of every `.changes/unreleased` entry, for each module. The tests are the one macOS job,
  as the hosted macOS runners are few. A pull request lands on green CI and a review.
- **A release** runs `task release`, every check above with the whole suite, on the release host.

The commit and release tiers run their members side by side and hold them to the time budget in
`budgets.yaml`, by elapsed time.
`Taskfile.yml` says what each member runs. Its commands call Go, and `task taskfile-check` holds them
to that. The few that stay in shell are listed in `taskfile-exceptions.txt` with their reasons.

The root module imports the standard library only, and `task graph` holds it there. `contain`,
`taskfile` and `gate` are modules of their own, with tags `contain/v*`, `taskfile/v*` and `gate/v*`.

## The API and its promises

- `task api`, `task contain-api`, `task taskfile-api` and `task gate-api` run the API gate on each
  module, from one host for all three systems. The gate checks that the systems differ only as
  `api/systems.txt` says, that each breaking change since the last tag is listed in
  `api/breaks/<version>.txt`, and that `api/marks.txt` names only documented, non-experimental names.
- `api/contract.txt` is the promise index: one line per promise, naming the test that holds it.
  `internal/contract` checks it in every tier.

## Commits and pull requests

- One change per pull request, with a body that says what changes and why. The template asks about
  each exported constant or default the change adds.
- Behaviour changes come with a test that fails without them, and a change note under
  `.changes/unreleased` (`go tool -modfile=tools/changie.mod changie new`).
- Keep commits small, with a subject line that says what the commit does. A fix to a pushed commit
  is a new commit.
- CI passes on the pull request: `task ci` and `go test -race ./...` run most of it before you push.
- `task hooks` makes git run the hooks in `hooks/` as the checked-out tree has them, so check out
  someone else's pull request only in a clone where `task hooks` hasn't run, or read it on GitHub.

By contributing, you agree that your contribution is licensed under [Apache-2.0](LICENSE).
