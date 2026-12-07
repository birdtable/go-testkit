package testkit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// The rights and flags the handoff's files take, which syscall does not name.
const (
	readControl        = 0x20000
	fileReadAttributes = 0x80
	seFileObject       = 1
	ownerSecurityInfo  = 0x1
	daclSecurityInfo   = 0x4
	aceAllowed         = 0
	aceDenied          = 1
	// aceWrites is every right of an ACE's mask that writes a file or folder or what it holds, or
	// changes who may: write and append data (add a file and a folder), write its extended attributes
	// and its attributes, delete a child, delete, write the DACL, write the owner, MAXIMUM_ALLOWED,
	// GENERIC_ALL and GENERIC_WRITE.
	aceWrites = 0x2 | 0x4 | 0x10 | 0x40 | 0x100 | 0x10000 | 0x40000 | 0x80000 | 0x2000000 | 0x10000000 | 0x40000000
)

// openFolder opens the folder dir with FILE_FLAG_OPEN_REPARSE_POINT, so a link or a junction there is
// opened as itself, not followed, and is refused, as is anything that is not a folder. The handle
// reads the security descriptor (READ_CONTROL) and the attributes alone.
func openFolder(dir string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, readControl|fileReadAttributes,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: dir, Err: err}
	}
	f := os.NewFile(uintptr(h), dir)
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return nil, errors.Join(fmt.Errorf("%s is a link or no folder (attributes %#x)", dir, info.FileAttributes), f.Close())
	}
	return f, nil
}

// trusted is nil when f, read on its own handle, is owned by this account and its DACL lets no other
// account write it (trustedACL), and why not otherwise.
func trusted(f *os.File) error {
	self, err := selfSID()
	if err != nil {
		return err
	}
	var owner *syscall.SID
	var dacl *byte
	var sd uintptr
	get := syscall.NewLazyDLL("advapi32.dll").NewProc("GetSecurityInfo")
	if rc, _, _ := get.Call(f.Fd(), seFileObject, ownerSecurityInfo|daclSecurityInfo, uintptr(unsafe.Pointer(&owner)), 0, //nolint:gosec,errcheck // G103: the call writes each address by its address; GetSecurityInfo returns its error as rc, not by the last error
		uintptr(unsafe.Pointer(&dacl)), 0, uintptr(unsafe.Pointer(&sd))); rc != 0 { //nolint:gosec // G103: as above
		return fmt.Errorf("reading its security descriptor: %w", syscall.Errno(rc))
	}
	defer syscall.LocalFree(syscall.Handle(sd)) //nolint:errcheck // a descriptor only read
	var acl []byte
	if dacl != nil {
		size := binary.LittleEndian.Uint16(unsafe.Slice(dacl, 4)[2:]) //nolint:gosec // G103: an ACL's header, whose AclSize is its third and fourth bytes
		acl = unsafe.Slice(dacl, size)                                //nolint:gosec // G103: the ACL, AclSize bytes long
	}
	return trustedACL(acl, sidBytes(owner), self)
}

// trustedACL is nil when owner is self and the DACL acl lets no account but self write: each ACE an
// allow or a deny, and no allow of a write right (aceWrites) for any other SID. A null DACL lets every
// account in, an ACE of any other type (an object or a callback ACE) is not read, and an ACL whose
// lengths do not hold together is refused.
func trustedACL(acl, owner, self []byte) error {
	if !bytes.Equal(owner, self) {
		return errors.New("it is another account's")
	}
	if len(acl) < 8 {
		return errors.New("it has no DACL, which lets every account write it")
	}
	size, count := int(binary.LittleEndian.Uint16(acl[2:])), int(binary.LittleEndian.Uint16(acl[4:]))
	if size > len(acl) {
		return errors.New("its DACL is shorter than it says")
	}
	off := 8
	for range count {
		if off+8 > size {
			return errors.New("its DACL ends inside an ACE")
		}
		typ, n, mask := acl[off], int(binary.LittleEndian.Uint16(acl[off+2:])), binary.LittleEndian.Uint32(acl[off+4:])
		if n < 8 || off+n > size {
			return errors.New("its DACL holds an ACE of a length that does not fit")
		}
		switch typ {
		case aceDenied:
		case aceAllowed:
			if sid := acl[off+8 : off+n]; mask&aceWrites != 0 && !bytes.Equal(sidOf(sid), self) {
				return fmt.Errorf("its DACL lets another account write it (mask %#x)", mask)
			}
		default:
			return fmt.Errorf("its DACL holds an ACE of type %d, which is not read", typ)
		}
		off += n
	}
	return nil
}

// sidOf is the SID that starts b, as long as its count of subauthorities makes it, or b whole when b
// is shorter.
func sidOf(b []byte) []byte {
	if len(b) < 8 || len(b) < 8+4*int(b[1]) {
		return b
	}
	return b[:8+4*int(b[1])]
}

// sidBytes is a copy of the SID s, or nil for none.
func sidBytes(s *syscall.SID) []byte {
	if s == nil {
		return nil
	}
	return bytes.Clone(unsafe.Slice((*byte)(unsafe.Pointer(s)), s.Len())) //nolint:gosec // G103: the SID, as long as GetLengthSid says
}

// selfSID is this process's account's SID.
func selfSID() ([]byte, error) {
	tok, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return nil, fmt.Errorf("reading this account: %w", err)
	}
	defer tok.Close() //nolint:errcheck // a token only read
	user, err := tok.GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("reading this account: %w", err)
	}
	return sidBytes(user.User.Sid), nil
}

// ownSA is security attributes whose descriptor makes this account the owner and gives it alone all
// of a file's access, by a protected DACL that inherits nothing; with inherit, a folder's entries
// inherit it too. free releases the descriptor.
func ownSA(inherit bool) (sa *syscall.SecurityAttributes, free func(), err error) {
	self, err := selfSID()
	if err != nil {
		return nil, nil, err
	}
	sid, err := (*syscall.SID)(unsafe.Pointer(&self[0])).String() //nolint:gosec // G103: the SID's bytes, copied
	if err != nil {
		return nil, nil, err
	}
	flags := ""
	if inherit {
		flags = "OICI"
	}
	p, err := syscall.UTF16PtrFromString("O:" + sid + "D:P(A;" + flags + ";FA;;;" + sid + ")")
	if err != nil {
		return nil, nil, err
	}
	var sd uintptr
	conv := syscall.NewLazyDLL("advapi32.dll").NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	if ok, _, err := conv.Call(uintptr(unsafe.Pointer(p)), sddlRevision1, uintptr(unsafe.Pointer(&sd)), 0); ok == 0 { //nolint:gosec // G103: the call reads the SDDL and writes the descriptor's address, each by its address
		return nil, nil, fmt.Errorf("making a descriptor of this account's alone: %w", err)
	}
	sa = &syscall.SecurityAttributes{Length: uint32(unsafe.Sizeof(syscall.SecurityAttributes{})), SecurityDescriptor: sd}
	return sa, func() { syscall.LocalFree(syscall.Handle(sd)) }, nil //nolint:errcheck,gosec // G104: the descriptor was copied at the make
}

// makeFolder makes the folder dir with ownSA's descriptor, which its entries inherit.
func makeFolder(dir string) error {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa, free, err := ownSA(true)
	if err != nil {
		return err
	}
	defer free()
	if err := syscall.CreateDirectory(p, sa); err != nil {
		return &os.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	return nil
}

// createOwn makes the file path, new, for writing, with ownSA's descriptor.
func createOwn(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	sa, free, err := ownSA(false)
	if err != nil {
		return nil, err
	}
	defer free()
	h, err := syscall.CreateFile(p, syscall.GENERIC_WRITE, 0, sa, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
