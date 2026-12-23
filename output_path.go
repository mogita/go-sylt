package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
	if info.Mode()&specialFile != 0 || filepath.Dir(path) == "/dev" {
		return "", fmt.Errorf("cannot write to %s: not a regular file", path)
	}
	if isSameFile(info, lyricsFile) {
		return "", fmt.Errorf("cannot write to %s: it is the lyrics file", path)
	}
	if opts.inPlace {
		if !looksLikeMP3(path) {
			return "", fmt.Errorf("cannot update %s in place: it does not look like an MP3 file", path)
		}
		// The rename would replace a symlink, so it must get the file behind it. Other paths stay as they are, because on Windows EvalSymlinks fails if a parent folder cannot be listed.
		link, err := os.Lstat(path)
		if err != nil || link.Mode()&fs.ModeSymlink == 0 {
			return path, err
		}
		return filepath.EvalSymlinks(path)
	}
	if isSameFile(info, mp3File) {
		return "", fmt.Errorf("cannot write to %s: it is the input MP3 (use --in-place to update it)", path)
	}
	return path, nil
}

// looksLikeMP3 reports whether the file has the extension .mp3, or starts with an ID3 tag or an MP3 frame. In place, a wrong guess would damage the only copy.
func looksLikeMP3(path string) bool {
	if strings.EqualFold(filepath.Ext(path), ".mp3") {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	head := make([]byte, 3)
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	// An MP3 frame starts with 11 set bits, 2 version bits (01 is reserved) and the layer bits 01.
	isFrame := head[0] == 0xFF && head[1]&0xE6 == 0xE2 && head[1]&0x18 != 0x08
	return isFrame || string(head) == "ID3"
}

func isSameFile(info fs.FileInfo, path string) bool {
	other, err := os.Stat(path)
	return err == nil && os.SameFile(info, other)
}
