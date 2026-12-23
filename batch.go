package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// processFolder adds lyrics to every song directly in the folder and returns the number of songs that failed.
func processFolder(folder string, opts options) (failed int, err error) {
	opts.lang, err = normalizeLanguageCode(opts.lang)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(folder)
	if err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return 0, fmt.Errorf("not a folder: %s", folder)
	}
	// This reads all names before the first write, so the loop never sees new output files.
	entries, err := os.ReadDir(folder)
	if err != nil {
		return 0, err
	}

	var added, skipped int
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		// macOS puts files such as "._song.mp3", which are not songs, on external disks.
		if strings.HasPrefix(name, "._") || !strings.EqualFold(ext, ".mp3") {
			continue
		}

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
			fmt.Printf("%s: skipped, %s\n", name, reason)
			skipped++
			continue
		}

		fmt.Printf("%s: adding %s\n", name, filepath.Base(lyricsFile))
		if err := processFiles(mp3File, lyricsFile, opts); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: %v\n", name, err)
			failed++
			continue
		}
		added++
	}

	if added+skipped+failed == 0 {
		return 0, fmt.Errorf("no MP3 files in folder: %s", folder)
	}
	fmt.Printf("Added: %d, skipped: %d, failed: %d\n", added, skipped, failed)
	return failed, nil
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
