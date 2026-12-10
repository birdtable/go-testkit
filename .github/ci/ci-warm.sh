# Task ci-warm's shell, kept out of Taskfile.yml, whose lint refuses it.
set -eo pipefail
go mod download
(cd contain && go mod download)
(cd taskfile && go mod download)
tools="task actionlint apidiff changie gitleaks go-licenses"
systems="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64 aix/ppc64 illumos/amd64 solaris/amd64 linux/mips64le"
if [ "$1" = ci-lint ]; then
  tools=task
  arch=$(go env GOARCH)
  systems="linux/$arch darwin/$arch windows/$arch aix/ppc64 illumos/amd64 solaris/amd64"
fi
for t in $tools; do
  go tool -modfile="tools/$t.mod" -n "$t" > /dev/null
done
if [ "$1" != ci-rest ]; then
  CGO_ENABLED=0 go tool -modfile=tools/golangci-lint.mod -n golangci-lint > /dev/null
fi
for p in $systems; do
  CGO_ENABLED=0 GOOS=${p%/*} GOARCH=${p#*/} go build std
done
