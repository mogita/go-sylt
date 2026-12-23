package main

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// The standard library has no functions for access control lists, so these are the system calls behind acl_get_file and acl_set_file. The list is a struct kauth_filesec, see sys/kauth.h.
const (
	aclMaxSize    = 44 + 128*24
	aclCountAt    = 36
	aclNoEntries  = 1<<32 - 1   // KAUTH_FILESEC_NOACL
	aclRemove     = 1           // _FILESEC_REMOVE_ACL
	aclKeepOwner  = 1<<32 - 101 // KAUTH_UID_NONE and KAUTH_GID_NONE
	aclKeepMode   = 1<<32 - 1
	aclHeaderSize = 44
)

// readACL returns the access control list of the file, or nil if it has none.
func readACL(path string) ([]byte, error) {
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return nil, err
	}
	var stat syscall.Stat_t
	acl := make([]byte, aclMaxSize)
	size := uintptr(len(acl))
	_, _, errno := syscall.Syscall6(syscall.SYS_STAT64_EXTENDED, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&stat)), uintptr(unsafe.Pointer(&acl[0])), uintptr(unsafe.Pointer(&size)), 0, 0)
	if errno != 0 {
		return nil, errno
	}
	if size < aclHeaderSize || binary.LittleEndian.Uint32(acl[aclCountAt:]) == aclNoEntries {
		return nil, nil
	}
	return acl[:size], nil
}

// writeACL replaces the access control list of the file, or removes it if acl is nil.
func writeACL(path string, acl []byte) error {
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return err
	}
	var errno syscall.Errno
	if acl == nil {
		_, _, errno = syscall.Syscall6(syscall.SYS_CHMOD_EXTENDED, uintptr(unsafe.Pointer(name)), aclKeepOwner, aclKeepOwner, aclKeepMode, aclRemove, 0)
	} else {
		_, _, errno = syscall.Syscall6(syscall.SYS_CHMOD_EXTENDED, uintptr(unsafe.Pointer(name)), aclKeepOwner, aclKeepOwner, aclKeepMode, uintptr(unsafe.Pointer(&acl[0])), 0)
	}
	if errno != 0 {
		return errno
	}
	return nil
}
