package testkit

import (
	"encoding/binary"
	"syscall"
	"testing"
	"unsafe"
)

// letOthersWrite sets the DACL of path, a folder or a file, to this account's full access, as
// makeFolder and createOwn set it, and an entry that lets Everyone write it, and puts this account's
// alone back when t ends.
func letOthersWrite(t *testing.T, path string, folder bool) {
	t.Helper()
	self, err := selfSID()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := (*syscall.SID)(unsafe.Pointer(&self[0])).String() //nolint:gosec // G103: the SID's bytes, copied
	if err != nil {
		t.Fatal(err)
	}
	inherit := ""
	if folder {
		inherit = "OICI"
	}
	own := "D:P(A;" + inherit + ";FA;;;" + sid + ")"
	setDACL(t, path, own+"(A;;FW;;;WD)")
	t.Cleanup(func() { setDACL(t, path, own) })
}

// setDACL sets the DACL of path to the one sddl writes, protected.
func setDACL(t *testing.T, path, sddl string) {
	t.Helper()
	const protectedDACL = 0x80000000
	advapi := syscall.NewLazyDLL("advapi32.dll")
	p, err := syscall.UTF16PtrFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	var sd uintptr
	if ok, _, err := advapi.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW").Call(uintptr(unsafe.Pointer(p)), sddlRevision1, uintptr(unsafe.Pointer(&sd)), 0); ok == 0 { //nolint:gosec // G103: the call reads the SDDL and writes the descriptor's address, each by its address
		t.Fatalf("reading %s: %v", sddl, err)
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	var present, defaulted int32
	var dacl uintptr
	if ok, _, err := advapi.NewProc("GetSecurityDescriptorDacl").Call(sd, uintptr(unsafe.Pointer(&present)), uintptr(unsafe.Pointer(&dacl)), uintptr(unsafe.Pointer(&defaulted))); ok == 0 { //nolint:gosec // G103: the call writes each by its address
		t.Fatalf("reading the DACL of %s: %v", sddl, err)
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	if rc, _, _ := advapi.NewProc("SetNamedSecurityInfoW").Call(uintptr(unsafe.Pointer(name)), seFileObject, daclSecurityInfo|protectedDACL, 0, 0, dacl, 0); rc != 0 { //nolint:gosec // G103: the call reads the name by its address
		t.Fatalf("setting the DACL of %s to %s: %v", path, sddl, syscall.Errno(rc))
	}
}

// sidBin is the SID of authority auth and subauthorities subs, as Windows lays one out.
func sidBin(auth byte, subs ...uint32) []byte {
	b := []byte{1, byte(len(subs)), 0, 0, 0, 0, 0, auth}
	for _, s := range subs {
		b = binary.LittleEndian.AppendUint32(b, s)
	}
	return b
}

// aclBin is an ACL of revision 2 holding aces, each a type, a mask and a SID.
func aclBin(aces ...aceBin) []byte {
	body := []byte{}
	for _, a := range aces {
		body = append(body, a.typ, 0)
		body = binary.LittleEndian.AppendUint16(body, uint16(8+len(a.sid)))
		body = binary.LittleEndian.AppendUint32(body, a.mask)
		body = append(body, a.sid...)
	}
	head := []byte{2, 0}
	head = binary.LittleEndian.AppendUint16(head, uint16(8+len(body)))
	head = binary.LittleEndian.AppendUint16(head, uint16(len(aces)))
	return append(append(head, 0, 0), body...)
}

// An aceBin is one ACE aclBin lays out.
type aceBin struct {
	typ  byte
	mask uint32
	sid  []byte
}

// trustedACL lets in a DACL that lets no account but this one write, and refuses every other: another
// owner, no DACL, an allow of any write right to another account, an ACE of a type it does not read,
// and an ACL whose lengths do not hold together.
//
// What it costs when this fails: a child takes a program another account placed or can change.
func TestTrustedACLRefusesAWriteOfAnotherAccountsAndWhatItCannotRead(t *testing.T) {
	t.Parallel()
	self, everyone := sidBin(5, 21, 1, 2, 3, 1001), sidBin(1, 0)
	const fullAccess, readOnly, writeData, genericWrite, genericAll, writeDACL = 0x1f01ff, 0x120089, 0x2, 0x40000000, 0x10000000, 0x40000
	mine := aceBin{aceAllowed, fullAccess, self}
	for _, row := range []struct {
		what  string
		acl   []byte
		owner []byte
		ok    bool
	}{
		{"this account's alone", aclBin(mine), self, true},
		{"this account's, and Everyone reads", aclBin(mine, aceBin{aceAllowed, readOnly, everyone}), self, true},
		{"this account's, and Everyone is denied a write", aclBin(aceBin{aceDenied, writeData, everyone}, mine), self, true},
		{"another account's", aclBin(mine), everyone, false},
		{"no DACL", nil, self, false},
		{"Everyone writes data", aclBin(mine, aceBin{aceAllowed, writeData, everyone}), self, false},
		{"Everyone has GENERIC_WRITE", aclBin(mine, aceBin{aceAllowed, genericWrite, everyone}), self, false},
		{"Everyone has GENERIC_ALL", aclBin(mine, aceBin{aceAllowed, genericAll, everyone}), self, false},
		{"Everyone writes the DACL", aclBin(mine, aceBin{aceAllowed, writeDACL, everyone}), self, false},
		{"an object ACE", aclBin(mine, aceBin{5, readOnly, everyone}), self, false},
		{"an ACL cut short", aclBin(mine, aceBin{aceAllowed, readOnly, everyone})[:20], self, false},
	} {
		if err := trustedACL(row.acl, row.owner, self); (err == nil) != row.ok {
			t.Errorf("%s: %v, want let in %t", row.what, err, row.ok)
		}
	}
}
