package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// exportLRC returns the lyrics in one language as LRC. Unless langGiven is set, the MP3 file must have lyrics in one language only.
func exportLRC(mp3File, lang string, langGiven bool, msg *messages) (string, error) {
	frames, version, err := readSYLTFrames(mp3File, msg)
	if err != nil {
		return "", err
	}

	lang = strings.ToLower(lang)
	var langs []string
	count := map[string]int{}
	newest := map[string][]LyricEntry{}
	timedByWord := map[string]bool{}
	unreadable := false
	for i, frame := range frames {
		entries, frameLang, joined, complete, err := readLines(frame, version)
		frameLang = strings.ToLower(frameLang)
		wanted := !langGiven || frameLang == "" || frameLang == lang
		if err != nil {
			unreadable = msg.skipFrame(i+1, err, wanted) || unreadable
			continue
		}
		if !complete && wanted {
			msg.leaveOut("SYLT frame %d is cut off", i+1)
		}
		if len(entries) == 0 {
			msg.warn("skipped SYLT frame %d: it has no text", i+1)
			continue
		}
		if count[frameLang] == 0 {
			langs = append(langs, frameLang)
		}
		count[frameLang]++
		newest[frameLang], timedByWord[frameLang] = entries, joined
	}

	switch {
	case len(langs) == 0 || langGiven && count[lang] == 0 && unreadable:
		return "", noFrameError(mp3File, unreadable)
	case langGiven && count[lang] == 0:
		return "", fmt.Errorf("%w in language %q (found: %s)", errNoLyrics, lang, strings.Join(langs, ", "))
	case !langGiven && len(langs) > 1:
		return "", fmt.Errorf("the MP3 file has lyrics in several languages, choose one with --lang: %s", strings.Join(langs, ", "))
	case !langGiven:
		lang = langs[0]
	}
	if count[lang] > 1 {
		msg.warn("the MP3 file has %d SYLT frames in language %s, using the last one", count[lang], lang)
	}

	if timedByWord[lang] {
		msg.warn("the lyrics are timed by word, but LRC keeps only the start time of each line")
	}

	lrc, changed := formatLRC(newest[lang])
	if changed > 0 {
		msg.warn("%d line(s) will change when they are written again, because LRC cannot store their text", changed)
	}
	return lrc, nil
}

// readLines returns the lyric lines of a SYLT frame. See cleanEntries for joined and parseSYLT for complete.
func readLines(frame []byte, version byte) (lines []LyricEntry, lang string, joined, complete bool, err error) {
	entries, lang, complete, err := readSYLTFrame(frame, version)
	if err != nil {
		return nil, lang, false, false, err
	}
	lines, joined = cleanEntries(entries)
	return lines, lang, joined, complete, nil
}

var (
	lineBreakRegex = regexp.MustCompile(`\s*[\r\n]\s*`)
	lineStartRegex = regexp.MustCompile(`^\s*[\r\n]`)
	lineEndRegex   = regexp.MustCompile(`[\r\n]\s*$`)
)

// cleanEntries puts each lyric line on one text line and leaves out lines without text. Files that time each word or syllable mark a new line with a line break before or after the text. If there is one between two texts, the texts without it are joined, and joined is true if there are any. A line break elsewhere, such as in an entry that only clears the display, says nothing about the timing.
func cleanEntries(entries []LyricEntry) (lines []LyricEntry, joined bool) {
	marked, sawText, endsLine := false, false, false
	for _, entry := range entries {
		if strings.TrimSpace(entry.Text) == "" {
			continue
		}
		marked = marked || endsLine || sawText && lineStartRegex.MatchString(entry.Text)
		sawText, endsLine = true, lineEndRegex.MatchString(entry.Text)
	}

	var merged []LyricEntry
	for i, entry := range entries {
		if !marked || i == 0 || lineStartRegex.MatchString(entry.Text) || lineEndRegex.MatchString(entries[i-1].Text) {
			merged = append(merged, entry)
			continue
		}
		line := &merged[len(merged)-1]
		if strings.TrimSpace(line.Text) == "" {
			line.Ms = entry.Ms // the line starts with an entry without text
		} else if strings.TrimSpace(entry.Text) != "" {
			joined = true
		}
		line.Text += entry.Text
	}

	for _, line := range merged {
		line.Text = strings.TrimSpace(lineBreakRegex.ReplaceAllString(line.Text, " "))
		if line.Text != "" {
			lines = append(lines, line)
		}
	}
	return lines, joined
}

// formatLRC writes one LRC line per entry. It also counts the lines that parseLRC does not read back as the same entry, such as text with a word mark like <00:12.50>.
func formatLRC(entries []LyricEntry) (lrc string, changed int) {
	var b strings.Builder
	for _, entry := range entries {
		line := fmt.Sprintf("[%02d:%02d.%03d]%s\n", entry.Ms/60000, entry.Ms/1000%60, entry.Ms%1000, strings.ToValidUTF8(entry.Text, "\uFFFD"))
		b.WriteString(line)
		if parsed := parseLRC([]string{line}, func(int) {}); !slices.Equal(parsed, []LyricEntry{entry}) {
			changed++
		}
	}
	return b.String(), changed
}

// writeLRC creates the LRC file. It never replaces an existing file, because that is probably the user's own lyrics file.
func writeLRC(path, lrc string) error {
	if !strings.EqualFold(filepath.Ext(path), ".lrc") {
		return fmt.Errorf("the lyrics can only be exported to a .lrc file: %s", path)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("the LRC file already exists: %s", path)
	}
	if err != nil {
		return fmt.Errorf("failed to create LRC file: %v", err)
	}
	_, err = f.WriteString(lrc)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("failed to write LRC file: %v", err)
	}
	return nil
}
