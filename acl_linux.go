package main

import (
	"errors"
	"syscall"
)

const aclAttribute = "system.posix_acl_access"

// readACL returns the access control list of the file, or nil if it has none.
func readACL(path string) ([]byte, error) {
	acl := make([]byte, 1<<16) // the size limit of the kernel
	size, err := syscall.Getxattr(path, aclAttribute, acl)
	if errors.Is(err, syscall.ENODATA) || errors.Is(err, syscall.ENOTSUP) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return acl[:size], nil
}

// writeACL replaces the access control list of the file, or removes it if acl is nil.
func writeACL(path string, acl []byte) error {
	if acl == nil {
		return syscall.Removexattr(path, aclAttribute)
	}
	return syscall.Setxattr(path, aclAttribute, acl, 0)
}
