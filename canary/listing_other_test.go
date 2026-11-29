//go:build !windows

package canary

import "testing"

// listingGivesID is whether the walk's listing of dir tells a regular file moved over an expected one:
// on Linux and macOS it carries the stat taken as each file was listed, on every volume.
func listingGivesID(*testing.T, string) bool { return true }
