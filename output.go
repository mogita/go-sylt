package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// writeSong writes the song with the lyrics to opts.output and returns the path of the new file:
//   - empty: a new file next to the song
//   - "-": stdout
//   - a folder: a new file in that folder
//   - the song itself: the song is updated
//   - any other file: the file is replaced
func writeSong(mp3File string, entries []LyricEntry, opts options) (path string, err error) {
	output := opts.output
	toFolder := opts.folder != "" || output == "" || isFolder(output)
	if !toFolder && output != stdio && sameFile(mp3File, output) {
		return output, updateInPlace(output, entries, opts)
	}

	src, err := openInput("MP3 file", mp3File)
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()
	warnInterrupted(mp3File, opts.msg)
	newTag, audio, err := addLyrics(mp3File, src, entries, opts)
	if err != nil {
		return "", err
	}

	if output == stdio {
		return stdio, writeMP3(opts.msg.stdout, newTag, audio)
	}
	if !toFolder {
		target := output
		if resolved, err := filepath.EvalSymlinks(output); err == nil {
			target = resolved // the link itself stays
		}
		return output, writeOutput(target, newTag, audio)
	}

	folder := output
	switch {
	case opts.folder != "":
		folder = opts.folder
		if err := os.MkdirAll(folder, 0777); err != nil {
			return "", err
		}
	case folder == "":
		folder = filepath.Dir(mp3File)
	}
	// The empty file keeps the name free from other runs until the complete one replaces it.
	reserved, err := reserveName(folder, mp3File)
	if err != nil {
		return "", err
	}
	if err := writeOutput(reserved.Name(), newTag, audio); err != nil {
		discard(reserved)
		return "", err
	}
	return reserved.Name(), uninterrupted(func() error {
		delete(unfinished.files, reserved)
		return nil
	})
}

func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// automaticName returns the name for a new version of a song: "song - sylt.mp3", then "song - sylt-1.mp3" and so on.
func automaticName(mp3File string, number int) string {
	name, ext := filepath.Base(mp3File), ".mp3"
	if end := filepath.Ext(name); strings.EqualFold(end, ext) {
		name, ext = strings.TrimSuffix(name, end), end
	}
	name += " - sylt"
	if number > 0 {
		name += fmt.Sprintf("-%d", number)
	}
	return name + ext
}

var automaticNameRegex = regexp.MustCompile(` - sylt(?:-\d+)?$`)

// hasAutomaticName reports whether the file is the result of an earlier run.
func hasAutomaticName(mp3File string) bool {
	return automaticNameRegex.MatchString(strings.TrimSuffix(mp3File, filepath.Ext(mp3File)))
}

// reserveName creates an empty file with the first free automatic name.
func reserveName(folder, mp3File string) (*os.File, error) {
	for number := 0; ; number++ {
		path := filepath.Join(folder, automaticName(mp3File, number))
		f, err := createUnfinished(path, os.O_WRONLY, 0666)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return f, f.Close() // Windows cannot replace an open file
	}
}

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
