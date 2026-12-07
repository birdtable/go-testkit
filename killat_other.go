//go:build !linux && !darwin

package testkit

import (
	"errors"
	"fmt"
	"os"
	"os/exec" //nolint:depguard // the child Rerun starts, which RerunKillAt starts nowhere here
)

// errKillAt is RerunKillAt's refusal off Linux and macOS.
var errKillAt = fmt.Errorf("testkit: RerunKillAt kills a child's tree on Linux and macOS alone; on Windows go-testkit holds a child by a handle of its own, in no job object, so there is no tree to kill at once: %w", errors.ErrUnsupported)

// ownTree, killGroup, killedBy and exitedUnreaped are never reached here: RerunKillAt refuses first.
func ownTree(*exec.Cmd)              {}
func killGroup(int) error            { return errKillAt }
func killedBy(*os.ProcessState) bool { return false }
func exitedUnreaped(int) error       { return errKillAt }
