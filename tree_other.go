//go:build !linux && !darwin && !windows

package testkit

import (
	"os"
	"os/exec"
)

// tree is the child alone on the systems go-testkit builds and does not test (aix, illumos, solaris):
// there no wait leaves a child unreaped, so its group could not be killed while its id is still its
// own, and its end is os/exec's, the child's kill, as before v0.15.0.
type tree struct{}

func newTree(*exec.Cmd) (*tree, error)  { return &tree{}, nil } //nolint:forbidigo // cli.process.1: the child Start or Rerun starts, handed here, which starts nothing
func (*tree) started(*os.Process) error { return nil }
func (*tree) kill(p *os.Process) error  { return p.Kill() } //nolint:wrapcheck // Kill's own error, as Running.Kill gave it before
func (*tree) exited(bool) error         { return nil }
func (*tree) close() error              { return nil }
