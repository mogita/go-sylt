package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
)

// writeOutput writes the new MP3 to a temporary file next to path, then renames it over path. If anything fails, path stays unchanged.
func writeOutput(path string, tag []byte, audio io.Reader) (err error) {
	// A rename would silently replace a read-only file, so an existing file must be writable.
	mode := fs.FileMode(0666)
	existing, err := os.OpenFile(path, os.O_RDWR, 0)
	exists := err == nil
	if exists {
		info, err := existing.Stat()
		_ = existing.Close()
		if err != nil {
			return err
		}
		mode = info.Mode()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	// os.CreateTemp always uses mode 0600, so a new output file would not get the default mode.
	tmpPath := filepath.Join(filepath.Dir(path), fmt.Sprintf(".go-sylt-%016x.tmp", rand.Uint64()))
	tmp, err := createUnfinished(tmpPath, os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			discard(tmp)
		}
	}()

	if exists {
		// This restores the bits that the umask removed. It fails only on file systems without permissions, where the mode does not matter.
		_ = tmp.Chmod(mode)
	}
	err = writeMP3(tmp, tag, audio)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return uninterrupted(func() error {
		if err := os.Rename(tmpPath, path); err != nil {
			return err
		}
		delete(unfinished.files, tmp)
		return nil
	})
}
