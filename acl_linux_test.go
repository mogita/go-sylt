package main

import (
	"syscall"
	"testing"
)

// The user 12345 can read and write the file, but its group cannot. The mask, which is shown as the group permissions, is rw.
const testACL = "\x02\x00\x00\x00" +
	"\x01\x00\x06\x00\xff\xff\xff\xff" + // owner
	"\x02\x00\x06\x00\x39\x30\x00\x00" + // user 12345
	"\x04\x00\x00\x00\xff\xff\xff\xff" + // group
	"\x10\x00\x06\x00\xff\xff\xff\xff" + // mask
	"\x20\x00\x00\x00\xff\xff\xff\xff" // others

func setTestACL(t *testing.T, path, attribute string) {
	t.Helper()
	if err := syscall.Setxattr(path, attribute, []byte(testACL), 0); err != nil {
		t.Skipf("access control lists are not available: %v", err)
	}
}

func setFileACL(t *testing.T, path string) {
	t.Helper()
	setTestACL(t, path, aclAttribute)
}

func setFolderACL(t *testing.T, path string) {
	t.Helper()
	setTestACL(t, path, "system.posix_acl_default")
}
