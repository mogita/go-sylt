package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// processFolder adds lyrics to every song directly in the folder.
func processFolder(folder string, opts options) error {
	msg := opts.msg
	info, err := os.Stat(folder)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("not a folder: %s", folder)
	}
	// This reads all names before the first write, so the loop never sees new output files.
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}

	var added, skipped, failed int
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		// macOS puts files such as "._song.mp3", which are not songs, on external disks.
		if strings.HasPrefix(name, "._") || !strings.EqualFold(ext, ".mp3") {
			continue
		}

		song := *msg
		song.song = name
		opts.msg = &song
		mp3File := filepath.Join(folder, name)
		lyricsFile := findLyrics(mp3File)
		var reason string
		switch {
		case notFile(mp3File):
			reason = "not a file"
		case strings.HasSuffix(strings.TrimSuffix(name, ext), " - sylt"):
			reason = "existing output"
		case lyricsFile == "":
			reason = "no lyrics"
		}
		if reason != "" {
			song.info("skipped, %s", reason)
			skipped++
			continue
		}

		err := processFiles(mp3File, lyricsFile, opts)
		msg.incomplete = msg.incomplete || song.incomplete
		if errors.Is(err, errNoLyrics) {
			song.info("skipped, %v", err)
			skipped++
			continue
		}
		if err != nil {
			song.fail(err)
			failed++
			continue
		}
		added++
	}

	msg.info("added: %d, skipped: %d, failed: %d", added, skipped, failed)
	switch {
	case added == 0 && failed > 0:
		return fmt.Errorf("no song in %s could be processed", folder)
	case added == 0:
		return fmt.Errorf("%w for the songs in %s", errNoLyrics, folder)
	case failed > 0:
		msg.incomplete = true
	}
	return nil
}

// findLyrics returns the lyrics file with the same name as the song, or "" if there is none. It asks the file system for each name, because macOS can store the same name in two Unicode forms.
func findLyrics(mp3File string) string {
	base := strings.TrimSuffix(mp3File, filepath.Ext(mp3File))
	for _, ext := range []string{".lrc", ".LRC", ".srt", ".SRT", ".vtt", ".VTT"} {
		if !notFile(base + ext) {
			return base + ext
		}
	}
	return ""
}

// notFile reports whether path is missing, or is a folder or another special file. It is false for any other error, so that processFiles reports the cause.
func notFile(path string) bool {
	info, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist) || err == nil && info.Mode()&specialFile != 0
}
