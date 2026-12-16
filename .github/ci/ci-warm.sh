# Task ci-warm's shell, kept out of Taskfile.yml, whose lint refuses it.
set -eo pipefail
go mod download
(cd contain && go mod download)
(cd taskfile && go mod download)
tools="task actionlint apidiff changie gitleaks go-licenses"
systems="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64 aix/ppc64 illumos/amd64 solaris/amd64 linux/mips64le"
case "$1" in
  ci-lint | ci-lint-root | ci-lint-more)
    tools=task
    arch=$(go env GOARCH)
    systems="linux/$arch darwin/$arch windows/$arch aix/ppc64 illumos/amd64 solaris/amd64"
    ;;
  ci-rest)
    # No member of ci-rest builds for another system: only this host's standard library is warmed.
    systems=$(go env GOOS)/$(go env GOARCH)
    ;;
  ci-cross)
    tools=task
    systems="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"
    ;;
  ci-more)
    tools=task
    systems="aix/ppc64 illumos/amd64 solaris/amd64 linux/mips64le"
    ;;
esac
for t in $tools; do
  go tool -modfile="tools/$t.mod" -n "$t" > /dev/null
done
case "$1" in
  ci-rest | ci-cross | ci-more) ;;
  *) CGO_ENABLED=0 go tool -modfile=tools/golangci-lint.mod -n golangci-lint > /dev/null ;;
esac
for p in $systems; do
  CGO_ENABLED=0 GOOS=${p%/*} GOARCH=${p#*/} go build std
done
