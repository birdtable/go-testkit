package canary

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

// fileSupportsObjectIDs is the volume flag FILE_SUPPORTS_OBJECT_IDS. os lists a folder with each
// file's id, or reads the id by the name, only on a volume that has it: on any other, and on one whose
// flags it cannot read, the listing carries no id.
const fileSupportsObjectIDs = 0x10000

// The test seams, read in a test binary alone: indexSeam stands in for the index a file's open gives,
// and volumeSeam for a volume's kind and flags.
var (
	indexSeam  func(f *os.File) (uint64, error)         //nolint:gochecknoglobals // a test seam, read in a test binary alone
	volumeSeam func(f *os.File) (string, uint32, error) //nolint:gochecknoglobals // a test seam, read in a test binary alone
)

// walked is nil when f, open as rel beneath root with info its stat, is the file the walk saw as d.
// Where the listing carries each file's id, as on NTFS, os.SameFile of d.Info() tells it, and a file
// it does not tell is refused. Where it carries none, it is the file at rel when the check runs, read
// with no link followed: by os.SameFile, which then reads the id at the name, on a volume that keeps
// object ids, and by sameAtName on one that keeps none. There a link swapped in is refused, and a
// regular file moved over the name since the walk is read as the file there. An open whose index is
// 0 or all ones, no id, is refused by the volume's kind, as os.SameFile calls any two such files one.
// f is on the volume of the folder that lists it, so its flags are that folder's.
func walked(root *os.Root, rel string, d fs.DirEntry, f *os.File, info fs.FileInfo) error {
	index, err := fileIndex(f)
	if err != nil {
		return err
	}
	if index == 0 || index == ^uint64(0) {
		kind, _, err := volume(f)
		if err != nil {
			return fmt.Errorf("its volume gives the file no id, and no kind: %w", err)
		}
		return fmt.Errorf("its volume, %s, gives the file no id, so no check tells it from a file swapped in", kind)
	}
	saw, err := d.Info()
	if err != nil {
		return err
	}
	if os.SameFile(saw, info) {
		return nil
	}
	_, flags, err := volume(f)
	if err != nil {
		return err
	}
	if flags&fileSupportsObjectIDs != 0 {
		return errNotWalked
	}
	return sameAtName(root, rel, info)
}

// sameAtName is nil when what rel beneath root names, read with no link followed, is the file whose
// stat is info: a link there has an id of its own, so os.SameFile refuses it.
func sameAtName(root *os.Root, rel string, info fs.FileInfo) error {
	at, err := root.Lstat(rel)
	if err != nil {
		return err
	}
	if !os.SameFile(at, info) {
		return errNotWalked
	}
	return nil
}

// fileIndex is the index in its volume of the file f is open on, 0 or all ones where it gives none.
func fileIndex(f *os.File) (uint64, error) {
	if indexSeam != nil && testing.Testing() {
		return indexSeam(f)
	}
	var i syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &i); err != nil {
		return 0, err
	}
	return uint64(i.FileIndexHigh)<<32 | uint64(i.FileIndexLow), nil
}

// volume is the kind of the volume f is on, its file system's name, and its flags, as kernel32's
// GetVolumeInformationByHandleW gives them, which the syscall package does not export.
func volume(f *os.File) (string, uint32, error) {
	if volumeSeam != nil && testing.Testing() {
		return volumeSeam(f)
	}
	var flags uint32
	var name [syscall.MAX_PATH + 1]uint16
	get := syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumeInformationByHandleW")
	if ok, _, err := get.Call(f.Fd(), 0, 0, 0, 0, uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name))); ok == 0 { //nolint:gosec // G103: the call writes the flags and the name by their addresses, and both outlive it
		return "", 0, err
	}
	return syscall.UTF16ToString(name[:]), flags, nil
}
