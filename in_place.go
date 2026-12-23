package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// updateInPlace adds the lyrics to the MP3 file itself. It writes the complete new version to a second file, then copies it into the MP3 file. The MP3 stays the same file, so the system keeps everything that belongs to it, such as its permissions and links.
func updateInPlace(path string, entries []LyricEntry, opts options) error {
	path, err := inPlaceTarget(path)
	if err != nil {
		return err
	}

	// Ctrl-C must not leave a half-written MP3 file, so it takes effect after the update.
	signals := make(chan os.Signal, 1)
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) {
			signal.Notify(signals, s)
		}
	}
	err = replaceContent(path, entries, opts)
	signal.Stop(signals)
	select {
	case <-signals:
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		fmt.Fprintln(os.Stderr, "Interrupted")
		os.Exit(130)
	default:
	}
	return err
}

// inPlaceTarget checks the MP3 file and returns its path. For a symlink that is the file behind it, so that every run on the same file uses the same second file.
func inPlaceTarget(path string) (string, error) {
	// On Windows, EvalSymlinks fails if a parent folder cannot be listed, so it is only used where it is needed.
	link, err := os.Lstat(path)
	if err == nil && link.Mode()&fs.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&specialFile != 0 {
		return "", fmt.Errorf("cannot update %s in place: not a regular file", path)
	}
	if !looksLikeMP3(path) {
		return "", fmt.Errorf("cannot update %s in place: it does not look like an MP3 file", path)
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

func replaceContent(path string, entries []LyricEntry, opts options) error {
	song, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("failed to open MP3 file: %v", err)
	}
	defer func() { _ = song.Close() }()

	// The name is fixed, so this file also keeps other runs away from the same MP3 file.
	newPath := path + ".go-sylt.tmp"
	newFile, err := os.OpenFile(newPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, fs.ErrExist) {
		return unfinishedError(path, newPath)
	}
	if err != nil {
		return err
	}
	damaged := false
	defer func() {
		_ = newFile.Close()
		if !damaged {
			_ = os.Remove(newPath)
		}
	}()

	before, err := song.Stat()
	if err != nil {
		return err
	}
	newTag, audio, err := addLyrics(song, entries, opts)
	if err != nil {
		return err
	}
	if err := writeComplete(newFile, newTag, audio); err != nil {
		return fmt.Errorf("failed to write %s: %v", newPath, err)
	}
	if err := checkUnchanged(path, before); err != nil {
		return err
	}
	if damaged, err = overwrite(song, newFile, before.Size()); damaged {
		return fmt.Errorf("failed to update %s, which can be damaged now. Replace it with %s, which is the complete new version: %v", path, newPath, err)
	} else if err != nil {
		return fmt.Errorf("failed to update MP3 file: %v", err)
	}
	return nil
}

// writeComplete writes the new version and syncs it. The "ID3" at the start comes last, so that a file from an interrupted run shows whether it is complete.
func writeComplete(f *os.File, tag []byte, audio io.Reader) error {
	if err := writeMP3(f, append(make([]byte, 3), tag[3:]...), audio); err != nil {
		return err
	}
	if err := syncFile(f); err != nil {
		return err
	}
	if _, err := f.WriteAt(tag[:3], 0); err != nil {
		return err
	}
	return syncFile(f)
}

// unfinishedError explains the second file of another run, which is either still active or was interrupted.
func unfinishedError(path, newPath string) error {
	complete := false
	if f, err := os.Open(newPath); err == nil {
		head := make([]byte, 3)
		_, err = io.ReadFull(f, head)
		complete = err == nil && string(head) == "ID3"
		_ = f.Close()
	}
	advice := fmt.Sprintf("%s is unchanged: delete the .tmp file and try again", path)
	if complete {
		advice = fmt.Sprintf("%s can be damaged: replace it with the .tmp file, which is the complete new version", path)
	}
	return fmt.Errorf("%s exists, so another run is active or was interrupted. If none is active, %s", newPath, advice)
}

// checkUnchanged returns an error if the file at path is not the one that before describes, or if it changed since then.
func checkUnchanged(path string, before fs.FileInfo) error {
	now, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(now, before) || now.Size() != before.Size() || !now.ModTime().Equal(before.ModTime()) || changeTime(now) != changeTime(before) {
		return errors.New("another program changed the MP3 file in the meantime, please try again")
	}
	return nil
}

// overwrite copies the new version into the MP3 file, which has the given size. If damaged is false after an error, the MP3 file still has its old content.
func overwrite(song, newFile *os.File, oldSize int64) (damaged bool, err error) {
	info, err := newFile.Stat()
	if err != nil {
		return false, err
	}
	newSize := info.Size()

	// The part behind the old end comes first. It needs the disk space, and it can be cut off again if the disk is full.
	if newSize > oldSize {
		err := copyRange(song, newFile, oldSize, newSize-oldSize)
		if err == nil {
			err = syncFile(song)
		}
		if err != nil {
			return song.Truncate(oldSize) != nil, err
		}
	}

	err = copyRange(song, newFile, 0, min(oldSize, newSize))
	if err == nil && newSize < oldSize {
		err = song.Truncate(newSize)
	}
	if err == nil {
		err = syncFile(song)
	}
	return err != nil, err
}

func copyRange(dst, src *os.File, offset, size int64) error {
	_, err := io.Copy(io.NewOffsetWriter(dst, offset), io.NewSectionReader(src, offset, size))
	return err
}

// syncFile waits until the content is on the disk. Some network and FUSE file systems cannot do that, which is no reason to fail.
func syncFile(f *os.File) error {
	err := f.Sync()
	if errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.ENOTTY) || errors.Is(err, syscall.EINVAL) {
		return nil
	}
	return err
}
