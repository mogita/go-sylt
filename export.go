package main

import (
	"encoding/binary"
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
func exportLRC(mp3File, lang string, langGiven bool) (string, error) {
	frames, version, err := readSYLTFrames(mp3File)
	if err != nil {
		return "", err
	}

	var langs []string
	count := map[string]int{}
	newest := map[string][]LyricEntry{}
	timedByWord := map[string]bool{}
	for i, frame := range frames {
		entries, frameLang, joined, err := readLines(frame, version)
		if err == nil && len(entries) == 0 {
			err = errors.New("no lyrics")
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: skipped SYLT frame %d: %v\n", i+1, err)
			continue
		}
		frameLang = strings.ToLower(frameLang)
		if count[frameLang] == 0 {
			langs = append(langs, frameLang)
		}
		count[frameLang]++
		newest[frameLang], timedByWord[frameLang] = entries, joined
	}

	lang = strings.ToLower(lang)
	switch {
	case len(langs) == 0:
		return "", errors.New("no SYLT frame in the MP3 file can be read")
	case langGiven && count[lang] == 0:
		return "", fmt.Errorf("the MP3 file has no lyrics in language %q (found: %s)", lang, strings.Join(langs, ", "))
	case !langGiven && len(langs) > 1:
		return "", fmt.Errorf("the MP3 file has lyrics in several languages, choose one with --lang: %s", strings.Join(langs, ", "))
	case !langGiven:
		lang = langs[0]
	}
	if count[lang] > 1 {
		fmt.Fprintf(os.Stderr, "Warning: the MP3 file has %d SYLT frames in language %s, exporting the last one\n", count[lang], lang)
	}

	if timedByWord[lang] {
		fmt.Fprintln(os.Stderr, "Warning: the lyrics are timed by word, but the export keeps only the start time of each line")
	}

	lrc, changed := formatLRC(newest[lang])
	if changed > 0 {
		fmt.Fprintf(os.Stderr, "Warning: %d line(s) will change when imported again, because LRC cannot store their text\n", changed)
	}
	return lrc, nil
}

// readSYLTFrames returns all SYLT frames in the MP3 file and the version of the tag. It uses the tag parser of the write path, because the library behind readSYLT does not decode unsynchronised tags.
func readSYLTFrames(mp3File string) (sylt [][]byte, version byte, err error) {
	if err := checkMP3Input(mp3File); err != nil {
		return nil, 0, err
	}
	f, err := os.Open(mp3File)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to open MP3 file: %v", err)
	}
	defer func() { _ = f.Close() }()

	tag, _, err := parseTag(f)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read ID3 tag: %v", err)
	}

	for frames := tag.frames; len(frames) > 0; {
		size := binary.BigEndian.Uint32(frames[4:8])
		if tag.version == 4 {
			size, _ = decodeSynchsafe(frames[4:8])
		}
		end := id3HeaderSize + int(size)
		if string(frames[:4]) == "SYLT" {
			sylt = append(sylt, frames[:end])
		}
		frames = frames[end:]
	}
	if len(sylt) == 0 {
		return nil, 0, errors.New("no SYLT frames found in MP3 file")
	}
	return sylt, tag.version, nil
}

// readLines returns the lyric lines of a SYLT frame. See cleanEntries for joined.
func readLines(frame []byte, version byte) (lines []LyricEntry, lang string, joined bool, err error) {
	data, err := frameData(frame, version)
	if err != nil {
		return nil, "", false, err
	}
	entries, lang, err := parseSYLTFrame(data)
	if err != nil {
		return nil, "", false, err
	}
	lines, joined = cleanEntries(entries)
	return lines, lang, joined, nil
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
		if parsed, _ := parseLRCLines(line, func(int) {}); !slices.Equal(parsed, []LyricEntry{entry}) {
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
