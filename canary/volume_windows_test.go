package canary

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestExpectOnAVolumeWhoseListingGivesNoFileID: on each volume CI's Windows job mounts whose folder
// listing carries no file id, FAT32, exFAT and ReFS, named in CANARY_VOLUMES, an expected file that
// is untouched gives no hit and says nothing; one a regular file was moved over since the walk is read
// as the file there; and one swapped for a link is refused, on each volume that takes a link, of
// which there is at least one. On CI an unset CANARY_VOLUMES fails the test.
//
// What it costs when this fails: Expect fails every expected file on a FAT or exFAT stick or a Dev
// Drive, with nothing swapped, so it cannot be used there; or a link swapped in there passes.
func TestExpectOnAVolumeWhoseListingGivesNoFileID(t *testing.T) {
	t.Parallel()
	volumes := os.Getenv("CANARY_VOLUMES") //nolint:forbidigo // cli.config.3: the folders CI's Windows job mounts volumes at, which only the host can give, as testkit's OtherAccountVar
	if volumes == "" {
		if os.Getenv("GITHUB_ACTIONS") == "true" { //nolint:forbidigo // cli.config.3: CI's own mark, so a lost CANARY_VOLUMES is red there
			t.Fatal("CI's Windows job mounts the volumes, and CANARY_VOLUMES names none")
		}
		return
	}
	linked := 0
	for vol := range strings.SplitSeq(volumes, ";") {
		rec, s, _ := expectSet(t)
		tok := s.Get("token")
		dir := onVolume(t, vol)
		put(t, dir, "secrets.json", tok)
		if hits := s.Expect("token", "secrets.json").Files(dir); hits != nil {
			t.Errorf("%s: an untouched expected file: %+v, want no hits", vol, hits)
		}
		if said := rec.said(); said != "" {
			t.Errorf("%s: an untouched expected file said %q, want nothing", vol, said)
		}

		dir = onVolume(t, vol)
		put(t, dir, "secrets.json", "{}")
		root := openRoot(t, dir)
		saw := listed(t, root, "secrets.json")
		put(t, dir, "moved.json", tok)
		if err := os.Rename(filepath.Join(dir, "moved.json"), filepath.Join(dir, "secrets.json")); err != nil {
			t.Fatal(err)
		}
		if hits, seen, err := s.file(root, "secrets.json", saw, []string{"token"}); hits != nil || !slices.Equal(seen, []string{"token"}) || err != nil {
			t.Errorf("%s: a regular file moved over the expected file: %+v, %q, %v; want the token seen there", vol, hits, seen, err)
		}

		dir = onVolume(t, vol)
		put(t, dir, "secrets.json", "{}")
		put(t, dir, "other.json", tok)
		root = openRoot(t, dir)
		saw = listed(t, root, "secrets.json")
		if err := os.Remove(filepath.Join(dir, "secrets.json")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("other.json", filepath.Join(dir, "secrets.json")); err != nil {
			t.Logf("%s takes no link, so none can be swapped in there: %v", vol, err)
		} else {
			linked++
			if hits, seen, err := s.file(root, "secrets.json", saw, []string{"token"}); err == nil || hits != nil || seen != nil {
				t.Errorf("%s: the expected file swapped for a link: %+v, %q, %v; want no hits, no value seen and an error", vol, hits, seen, err)
			}
		}
		holdsNoRun(t, s, rec.said())
	}
	if linked == 0 {
		t.Error("no volume took a link, so no row refused one")
	}
}

// onVolume is a new folder on the volume mounted at vol, removed when t ends.
func onVolume(t *testing.T, vol string) string {
	t.Helper()
	dir, err := os.MkdirTemp(vol, "canary-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// openRoot is dir opened as a root, closed when t ends.
func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}
