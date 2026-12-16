//go:build !linux && !darwin

package testkit

import (
	"errors"
	"fmt"
	"os"
)

// errKillAt is RerunKillAt's refusal off Linux and macOS.
var errKillAt = fmt.Errorf("testkit: RerunKillAt kills a child's tree on Linux and macOS alone; its kill at the marker is SIGKILL to the child's group while the child is unreaped, which this system does not give: %w", errors.ErrUnsupported)

// killGroup, killedBy and exitedUnreaped are never reached here: RerunKillAt refuses first.
func killGroup(int) error            { return errKillAt }
func killedBy(*os.ProcessState) bool { return false }
func exitedUnreaped(int) error       { return errKillAt }
