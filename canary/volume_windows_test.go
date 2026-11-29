package canary

import (
	"errors"
	"io/fs"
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
// which there is at least one. Each volume's flags say its listing gives no id, so the moved file's
// row of TestFilesReadsNoExpectedFileThatIsNotTheOneTheWalkSaw wants it read there, and the runner's
// own volume's flags say its listing gives the id, so on CI that row wants it refused. Each volume's
// kind and flags, and whether its listing gave the id, are logged. On CI an unset CANARY_VOLUMES
// fails the test.
//
// What it costs when this fails: Expect fails every expected file on a FAT or exFAT stick or a Dev
// Drive, with nothing swapped, so it cannot be used there; or a link swapped in there passes; or the
// row that refuses a file moved over an expected one stops refusing it on CI, or fails where no check
// tells it.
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
		logVolume(t, onVolume(t, vol))
		if listingGivesID(t, onVolume(t, vol)) {
			t.Errorf("%s: its flags say its listing gives each file's id, so a file moved over an expected one there is refused, and no row here shows a listing with none", vol)
		}
		if noIDRows(t, vol, func(t *testing.T) string { t.Helper(); return onVolume(t, vol) }) {
			linked++
		}
	}
	if linked == 0 {
		t.Error("no volume took a link, so no row refused one")
	}
	if !listingGivesID(t, t.TempDir()) {
		t.Error("the runner's own volume lists no file id, so on CI no row refuses a file moved over an expected one")
	}
}

// TestFilesTellsTheFileAtTheNameWhereTheVolumeKeepsNoObjectIDs: on the runner's own volume, called one
// that keeps no object ids through the test seam, as FAT32's flags say, an untouched expected file
// gives no hit, a regular file moved over it is read as the file there, and a link swapped in is
// refused: the file at the name, read with no link followed, decides.
//
// What it costs when this fails: on a volume whose listing gives no id, a link swapped in passes, or
// every expected file fails; and the Windows hosts that have no such volume never see it.
func TestFilesTellsTheFileAtTheNameWhereTheVolumeKeepsNoObjectIDs(t *testing.T) { //nolint:paralleltest // serial: it sets the package's volume seam, which every Files on Windows reads
	volumeSeam = func(*os.File) (string, uint32, error) { return "FAT32", 0, nil }
	t.Cleanup(func() { volumeSeam = nil })
	if !noIDRows(t, "the runner's volume", func(t *testing.T) string { t.Helper(); return t.TempDir() }) {
		t.Error("the runner's volume took no link, so no row refused one")
	}
}

// TestFilesRefusesByItsKindAFileWhoseVolumeGivesNoID: where the open gives the file index 0 or all
// ones, each of which Windows gives a file it cannot number, through the test seam, an expected file
// is refused naming the volume's kind, whether it is untouched, a regular file was moved over it or a
// link swapped in, and never as a swap: no check tells it. Each value is refused on both sides of the
// check: on the runner's own volume, where on CI the listing gives the id, and on that volume called
// FAT32 through the volume seam, where the file at the name would decide.
//
// What it costs when this fails: on a volume that gives every file index 0, or all ones, os.SameFile
// calls any two files one, so a link swapped in passes; or an untouched file fails as a swap.
func TestFilesRefusesByItsKindAFileWhoseVolumeGivesNoID(t *testing.T) { //nolint:paralleltest // serial: it sets the package's index and volume seams, which every Files on Windows reads
	dir := t.TempDir()
	put(t, dir, "kind.json", "{}")
	f, err := os.Open(filepath.Join(dir, "kind.json"))
	if err != nil {
		t.Fatal(err)
	}
	kind, _, err := volume(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { indexSeam, volumeSeam = nil, nil })
	for _, index := range []uint64{0, ^uint64(0)} {
		indexSeam = func(*os.File) (uint64, error) { return index, nil }
		for _, side := range []string{kind, "FAT32"} {
			volumeSeam = nil
			if side == "FAT32" {
				volumeSeam = func(*os.File) (string, uint32, error) { return "FAT32", 0, nil }
			}
			for _, swap := range []string{"nothing", "a file moved over it", "a link"} {
				rec, s, dir := expectSet(t)
				root, saw := swapped(t, s, dir, swap)
				hits, seen, err := s.file(root, "secrets.json", saw, []string{"token"})
				if err == nil || hits != nil || seen != nil {
					t.Errorf("index %#x on %s, %s swapped in: %+v, %q, %v; want no hits, no value seen and an error", index, side, swap, hits, seen, err)
				} else if want := "its volume, " + side + ", gives the file no id"; !strings.Contains(err.Error(), want) || errors.Is(err, errNotWalked) {
					t.Errorf("index %#x on %s, %s swapped in: %v; want %q, and no swap", index, side, swap, err, want)
				}
				holdsNoRun(t, s, rec.said())
			}
		}
	}
}

// TestSameAtNameRefusesAnotherFileAndALink: the check at the name passes the file whose stat it is
// given, and refuses another regular file and a link to that very file.
//
// What it costs when this fails: on a volume whose listing gives no id, a link swapped in between the
// open and the check, then a file put back, has another file read as the expected one.
func TestSameAtNameRefusesAnotherFileAndALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "secrets.json", "{}")
	put(t, dir, "other.json", "{}")
	if err := os.Symlink("secrets.json", filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, dir)
	info, err := root.Stat("secrets.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := sameAtName(root, "secrets.json", info); err != nil {
		t.Errorf("the file itself: %v, want nil", err)
	}
	for _, rel := range []string{"other.json", "link.json"} {
		if err := sameAtName(root, rel, info); !errors.Is(err, errNotWalked) {
			t.Errorf("%s: %v, want %v", rel, err, errNotWalked)
		}
	}
}

// noIDRows runs Expect's three rows in folders newDir makes, on a volume whose listing gives no id,
// where says what it is: untouched, a regular file moved over the expected one and a link swapped for
// it. It is whether the volume took the link.
func noIDRows(t *testing.T, where string, newDir func(*testing.T) string) bool {
	t.Helper()
	rec, s, _ := expectSet(t)
	dir := newDir(t)
	put(t, dir, "secrets.json", s.Get("token"))
	if hits := s.Expect("token", "secrets.json").Files(dir); hits != nil {
		t.Errorf("%s: an untouched expected file: %+v, want no hits", where, hits)
	}
	if said := rec.said(); said != "" {
		t.Errorf("%s: an untouched expected file said %q, want nothing", where, said)
	}
	root, saw := swapped(t, s, newDir(t), "a file moved over it")
	if hits, seen, err := s.file(root, "secrets.json", saw, []string{"token"}); len(hits) != 0 || !slices.Equal(seen, []string{"token"}) || err != nil {
		t.Errorf("%s: a regular file moved over the expected file: %+v, %q, %v; want the token seen there", where, hits, seen, err)
	}
	root, saw = swapped(t, s, newDir(t), "a link")
	if root == nil {
		return false
	}
	if hits, seen, err := s.file(root, "secrets.json", saw, []string{"token"}); err == nil || hits != nil || seen != nil {
		t.Errorf("%s: the expected file swapped for a link: %+v, %q, %v; want no hits, no value seen and an error", where, hits, seen, err)
	}
	holdsNoRun(t, s, rec.said())
	return true
}

// swapped is dir opened as a root, with secrets.json in it, and the entry Files' walk lists for it;
// after the listing, swap is put in its place: nothing, a file holding the token moved over it, or a
// link to other.json, which holds the token. The root is nil where the volume takes no link.
func swapped(t *testing.T, s *Set, dir, swap string) (*os.Root, fs.DirEntry) {
	t.Helper()
	tok, secrets := s.Get("token"), filepath.Join(dir, "secrets.json")
	put(t, dir, "secrets.json", "{}")
	put(t, dir, "other.json", tok)
	root := openRoot(t, dir)
	saw := listed(t, root, "secrets.json")
	switch swap {
	case "a file moved over it":
		put(t, dir, "moved.json", tok)
		if err := os.Rename(filepath.Join(dir, "moved.json"), secrets); err != nil {
			t.Fatal(err)
		}
	case "a link":
		if err := os.Remove(secrets); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("other.json", secrets); err != nil {
			t.Logf("%s takes no link, so none can be swapped in there: %v", dir, err)
			return nil, nil
		}
	}
	return root, saw
}

// fileSupportsOpenByFileID is the volume flag FILE_SUPPORTS_OPEN_BY_FILE_ID. os lists a folder with
// each file's id only on a volume that has it and keeps object ids.
const fileSupportsOpenByFileID = 0x01000000

// listingGivesID is whether os lists dir with each file's id, as it does on a volume that keeps object
// ids and opens a file by its id: elsewhere a regular file moved over an expected one is read as the
// file there.
func listingGivesID(t *testing.T, dir string) bool {
	t.Helper()
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	_, flags, err := volume(f)
	if err != nil {
		t.Fatal(err)
	}
	return flags&fileSupportsObjectIDs != 0 && flags&fileSupportsOpenByFileID != 0 && flags == 1<<31
}

// logVolume logs the kind and flags of the volume dir is on, and whether its listing gave the id of a
// file there, by os.SameFile of the listed entry and the file's stat.
func logVolume(t *testing.T, dir string) {
	t.Helper()
	put(t, dir, "probe.json", "{}")
	root := openRoot(t, dir)
	f, err := root.Open("probe.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	kind, flags, err := volume(f)
	if err != nil {
		t.Fatal(err)
	}
	index, err := fileIndex(f)
	if err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	saw, err := listed(t, root, "probe.json").Info()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %s, flags %#x, object ids %t, the open's index %#x, the listing gave the id %t", dir, kind, flags, flags&fileSupportsObjectIDs != 0, index, os.SameFile(saw, info))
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
