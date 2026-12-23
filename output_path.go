package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// chooseOutputPath returns the path that the result is written to. A path from -o or --in-place is checked first, because the rename in writeOutput replaces whatever is there.
func chooseOutputPath(mp3File, lyricsFile string, opts options) (string, error) {
	path := opts.output
	if opts.inPlace {
		path = mp3File
	} else if path == "" {
		return getOutputPath(mp3File), nil
	}

	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		dir := filepath.Dir(path)
		if parent, err := os.Stat(dir); err != nil || !parent.IsDir() {
			return "", fmt.Errorf("output folder not found: %s", dir)
		}
		return path, nil
	}
	if err != nil {
		return "", err
	}
	// /dev/stdout can lead to a regular file, but the rename would replace the link in /dev.
	if !info.Mode().IsRegular() || filepath.Dir(path) == "/dev" {
		return "", fmt.Errorf("cannot write to %s: not a regular file", path)
	}
	if isSameFile(info, lyricsFile) {
		return "", fmt.Errorf("cannot write to %s: it is the lyrics file", path)
	}
	if opts.inPlace {
		// The rename would replace a symlink, so it must get the file behind it.
		return filepath.EvalSymlinks(path)
	}
	if isSameFile(info, mp3File) {
		return "", fmt.Errorf("cannot write to %s: it is the input MP3 (use --in-place to update it)", path)
	}
	return path, nil
}

func isSameFile(info fs.FileInfo, path string) bool {
	other, err := os.Stat(path)
	return err == nil && os.SameFile(info, other)
}
