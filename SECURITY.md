# Security

## Reporting a vulnerability

Please report a vulnerability privately, through GitHub's private vulnerability reporting:
[open a report](https://github.com/birdtable/go-testkit/security/advisories/new). Never open a public
issue for one.

Say what testkit should hold and does not, which package and call, and what a test or its child could
then reach: for example, a token or a person's setting that reaches a test, a contained test that
reaches a process outside its containment, or a gate step that passes where it should be red, such as
`SecretsGuard` letting a secrets scan run over no history. Give the module and its version
(`go list -m github.com/birdtable/go-testkit`, or `.../contain`, `.../taskfile` or `.../gate`), the Go
version and the system.

## Supported versions

The latest minor version of each module (`go-testkit`, `go-testkit/contain`, `go-testkit/taskfile` and
`go-testkit/gate`) gets fixes. testkit is at v0, so a fix ships in a new release, not a backport.
