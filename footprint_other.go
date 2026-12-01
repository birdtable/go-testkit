//go:build !darwin

package testkit

import "os"

// footprintBeforeReap is -1 off macOS: Linux and Windows give no peak physical footprint, so it waits
// for nothing.
func footprintBeforeReap(*os.Process) int64 { return -1 }
