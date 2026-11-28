//go:build !windows

package canary

import (
	"io/fs"
	"os"
)

// walked is nil when f, open as rel beneath root with info its stat, is the file the walk saw as d, by
// os.SameFile of d.Info(), the stat taken as it was listed.
func walked(_ *os.Root, _ string, d fs.DirEntry, _ *os.File, info fs.FileInfo) error {
	saw, err := d.Info()
	if err != nil {
		return err
	}
	if !os.SameFile(saw, info) {
		return errNotWalked
	}
	return nil
}
