package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"syscall"
)

// writeOutput writes the new MP3 to a temporary file next to path, then renames it over path. If anything fails, path stays unchanged. It calls beforeRename at the last moment, when all data is written, and stops if that returns an error.
func writeOutput(path string, tag []byte, audio io.Reader, beforeRename func() error) (err error) {
	// A rename would silently replace a read-only file, so an existing file must be writable.
	mode := fs.FileMode(0666)
	var replaced fs.FileInfo
	existing, err := os.OpenFile(path, os.O_RDWR, 0)
	exists := err == nil
	if exists {
		replaced, err = existing.Stat()
		_ = existing.Close()
		if err != nil {
			return err
		}
		mode = 0600 // nobody else can open the new file before copyAccess is done
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	// os.CreateTemp always uses mode 0600, so a new output file would not get the default mode.
	tmpPath := filepath.Join(filepath.Dir(path), fmt.Sprintf(".go-sylt-%016x.tmp", rand.Uint64()))
	tmp, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil && os.Remove(tmpPath) != nil {
			// An access control list can forbid to delete the file.
			_ = writeACL(tmpPath, nil)
			_ = os.Remove(tmpPath)
		}
	}()

	if exists {
		err = copyAccess(tmp, path, replaced)
	}
	if err == nil {
		err = writeMP3(tmp, tag, audio)
	}
	if err == nil && exists {
		// Without this, a power loss soon after the rename could leave neither the old nor the new content.
		err = tmp.Sync()
		// Some network and FUSE file systems cannot sync, which is no reason to fail.
		if errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.ENOTTY) || errors.Is(err, syscall.EINVAL) {
			err = nil
		}
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = beforeRename()
	}
	if err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// copyAccess gives tmp the owner, group, access control list and permissions of the file at path. It fails if there is a list that cannot be kept.
func copyAccess(tmp *os.File, path string, replaced fs.FileInfo) error {
	mode := replaced.Mode()
	sameGroup := copyOwner(tmp, replaced)
	if !sameGroup {
		mode = limitSharedAccess(mode)
	}

	acl, err := readACL(path)
	if err == nil && acl != nil && !sameGroup {
		err = errors.New("the group of the file would change")
	}
	if err == nil {
		// A new file can have a list from its folder that the old file does not have.
		var inherited []byte
		inherited, err = readACL(tmp.Name())
		if err == nil && !bytes.Equal(inherited, acl) {
			err = writeACL(tmp.Name(), acl)
		}
	}
	// Without a list, this fails only on file systems without permissions, where the mode does not matter.
	if chmodErr := tmp.Chmod(mode); err == nil && acl != nil {
		err = chmodErr
	}
	if err != nil {
		return fmt.Errorf("cannot keep the access control list: %v", err)
	}
	return nil
}

// limitSharedAccess gives the group and all other users only the permissions that both have. If a file gets another group, nobody can then do more with it than before.
func limitSharedAccess(mode fs.FileMode) fs.FileMode {
	shared := mode >> 3 & mode & 0007
	return mode&^0077 | shared<<3 | shared
}
