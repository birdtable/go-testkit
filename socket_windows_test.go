package testkit

import (
	"path/filepath"
	"testing"
)

// shortFolderMaySkip is true on Windows: socketFolder skips where ShortDir can make no folder.
const shortFolderMaySkip = true

// socketFolder is ShortDir's folder, for a socket test whose socket's path must be within
// SocketPathMax, or a skip of t, with its reason, where no such folder can be made: on Windows
// ShortDir's root is the account's own temporary folder (TMP), and where it and its 8.3 short form are
// both too long, ShortDir would refuse. ShortDir's root is never widened to a shared folder to avoid
// the skip. Any other failure of ShortDir fails t.
func socketFolder(t *testing.T) string {
	t.Helper()
	if root, shortErr := shortRoot(); len(filepath.Clean(root)) > maxRootLen {
		t.Skipf("%s: ShortDir's root %s is %d bytes, over the %d it may have; %s", noShortFolder, root, len(filepath.Clean(root)), maxRootLen, shortDirRemedy(shortErr))
	}
	return ShortDir(t)
}
