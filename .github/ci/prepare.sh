#!/usr/bin/env bash
# What the tests need set up on a hosted runner. go-lib.yml runs this before each job that runs them.
set -euo pipefail

# internal/contract reads each module's last tag with git describe, and fails in a shallow clone.
if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
  git fetch --quiet --unshallow --tags origin "$(git rev-parse HEAD)"
fi

# cmd/apigate's tests build apidiff from tools/apidiff.mod with the network off, as a test binary under testkit's
# GoOffline does, so that file's modules are fetched first. They are golang.org/x modules, all public.
go mod download -modfile=tools/apidiff.mod

# gate's budget tests run hatch budget from tools/hatch.mod the same way, so that file's modules are fetched first too.
# hatch and the birdtable modules it requires are public, like the rest.
go mod download -modfile=tools/hatch.mod

case ${RUNNER_OS:-} in
Linux)
  # Ubuntu's runners keep an unprivileged account from mapping itself in a new user namespace (AppArmor's
  # restrict_unprivileged_userns), which contain's Linux tests need, as a stock Linux allows. This lifts that rule on
  # the runner alone; the tests still run as the runner's own account, with no root.
  sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0
  ;;
Windows)
  pwsh -NoProfile -File .github/ci/volumes.ps1
  ;;
esac
