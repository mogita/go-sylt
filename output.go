package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"syscall"
)

// writeOutput writes the new MP3 to a temporary file next to path, then renames it over path. If anything fails, path stays unchanged. It closes src, the file behind audio, before the rename, because Windows cannot replace an open file.
func writeOutput(path string, tag []byte, audio io.Reader, src io.Closer) (err error) {
	// A rename would silently replace a read-only file, so an existing file must be writable.
	mode, tmpMode := fs.FileMode(0666), fs.FileMode(0666)
	var replaced fs.FileInfo
	existing, err := os.OpenFile(path, os.O_RDWR, 0)
	exists := err == nil
	if exists {
		replaced, err = existing.Stat()
		_ = existing.Close()
		if err != nil {
			return err
		}
		mode = replaced.Mode()
		// The new file starts in another group, which must not get more access than it had.
		tmpMode = limitSharedAccess(mode)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	// os.CreateTemp always uses mode 0600, so a new output file would not get the default mode.
	tmpPath := filepath.Join(filepath.Dir(path), fmt.Sprintf(".go-sylt-%016x.tmp", rand.Uint64()))
	tmp, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, tmpMode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if exists {
		if !copyOwner(tmp, replaced) {
			mode = tmpMode
		}
		// This restores the bits that tmpMode or the umask removed. It fails only on file systems without permissions, where the mode does not matter.
		_ = tmp.Chmod(mode)
	}
	err = writeMP3(tmp, tag, audio)
	_ = src.Close()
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
	if err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// limitSharedAccess gives the group and all other users only the permissions that both have. If a file gets another group, nobody can then do more with it than before.
func limitSharedAccess(mode fs.FileMode) fs.FileMode {
	shared := mode >> 3 & mode & 0007
	return mode&^0077 | shared<<3 | shared
}
