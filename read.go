package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// lyrics are the lyrics of a song in one language.
type lyrics struct {
	lines       []LyricEntry
	timedByWord bool // the song has a time for each word or syllable
	frames      int  // number of SYLT frames, of which the last one is used
}

// findLyrics returns the lyrics of an MP3 file by language, and the languages in their original order. If lang is set, problems with other languages do not make the result incomplete.
func findLyrics(mp3File, lang string, msg *messages) (langs []string, found map[string]lyrics, err error) {
	frames, version, err := readSYLTFrames(mp3File, msg)
	if err != nil {
		return nil, nil, err
	}

	found = map[string]lyrics{}
	unreadable := false
	for i, frame := range frames {
		lines, frameLang, joined, complete, err := readLines(frame, version)
		if frameLang, _ = normalizeLanguageCode(frameLang); frameLang == "" {
			frameLang = defaultLang
		}
		wanted := lang == "" || frameLang == lang
		if err != nil {
			unreadable = msg.skipFrame(i+1, err, wanted) || unreadable
			continue
		}
		if !complete && wanted {
			msg.leaveOut("SYLT frame %d is cut off", i+1)
		}
		if len(lines) == 0 {
			msg.warn("skipped SYLT frame %d: it has no text", i+1)
			continue
		}
		if found[frameLang].frames == 0 {
			langs = append(langs, frameLang)
		}
		found[frameLang] = lyrics{lines, joined, found[frameLang].frames + 1}
	}

	if len(langs) == 0 || lang != "" && found[lang].frames == 0 && unreadable {
		return nil, nil, noFrameError(mp3File, unreadable)
	}
	return langs, found, nil
}

// readLRC returns the lyrics in one language as LRC. If lang is empty, the MP3 file must have lyrics in one language only.
func readLRC(mp3File, lang string, msg *messages) (string, error) {
	langs, found, err := findLyrics(mp3File, lang, msg)
	if err != nil {
		return "", err
	}
	switch {
	case lang == "" && len(langs) > 1:
		return "", fmt.Errorf("the lyrics are in several languages, choose one with --lang: %s", strings.Join(langs, ", "))
	case lang == "":
		lang = langs[0]
	case found[lang].frames == 0:
		return "", fmt.Errorf("%w in language %s (found: %s)", errNoLyrics, lang, strings.Join(langs, ", "))
	}

	song := found[lang]
	if song.frames > 1 {
		msg.warn("the MP3 file has %d SYLT frames in language %s, using the last one", song.frames, lang)
	}
	if song.timedByWord {
		msg.warn("the lyrics are timed by word, but LRC keeps only the start time of each line")
	}
	lrc, changed := formatLRC(song.lines)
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
