// Package workflows holds CI's test workflow to what its scope job skips. A pull request's run skips
// every job but scope when the pull request changes only the changelog (CHANGELOG.md and .changes/)
// and images (.svg, .png, .jpg, .jpeg, .gif, .webp) outside any testdata/, and its verdict passes
// that skip. So scope's diff step decides which jobs prove a change, and a
// path it does not read as code is a change no job tests.
//
// On Linux and macOS the tests take that step's script from .github/workflows/test.yml as it is, and
// run it as Actions runs a bash step, with -e and pipefail, in a git repository made for each row,
// against a commit that makes that row's change. A change to the changelog alone skips the jobs, a
// name git would quote among them, and so does one of images alone, the marks among them. These run
// them: an image in a testdata/ folder, at the root or in a package; a file in docs/mark/ that is
// not an image; a doc's text beside the marks; a Go file whose name holds an image's; a code file renamed into .changes/, which git's
// rename detection would print by its new name alone; a list of names of 1 MiB, which a grep -q
// reading from a pipe would cut short, its writer then ending on SIGPIPE, a failure pipefail gives
// the pipeline; a code file whose name git would quote; and a diff that fails. go test ./... runs
// them on CI.
//
// Not held here, and held by review: what the jobs do when they run, and the verdict's reading of
// scope's outputs.
//
// It has no code of its own; its tests read the module's tree and run its test workflow's step.
package workflows
