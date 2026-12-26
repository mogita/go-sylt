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
	described   bool // the frame has a description, or cannot be replaced by writing
	frames      int  // number of SYLT frames in this language, of which only one is used
	unclear     *unclearText
}

// findLyrics returns the lyrics of an MP3 file by language, with the languages in their original order, and only reports other languages as missing if lang is empty.
func findLyrics(mp3File, lang string, msg *messages) (langs []string, found map[string]lyrics, err error) {
	frames, tag, err := readSYLTFrames(mp3File, msg)
	if err != nil {
		return nil, nil, err
	}

	unclear := map[string]*unclearText{}
	for i, text := range tag.unclear {
		if text.id == "SYLT" && !text.descriptionOnly {
			unclear[string(text.frame)] = &tag.unclear[i]
		}
	}
	found = map[string]lyrics{}
	unreadable := false
	for i, frame := range frames {
		lines, rawLang, joined, complete, err := readLines(frame, tag.version)
		frameLang := frameLanguage(rawLang)
		wanted := lang == "" || frameLang == lang || rawLang == "" // an unreadable frame can have any language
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

		song := found[frameLang]
		if song.frames == 0 {
			langs = append(langs, frameLang)
		}
		// Writing replaces the frame without a description, so that one comes first, then the newest.
		described := !isLyricsFrame(frame, tag.version, "SYLT", frameLang)
		if song.frames == 0 || song.described || !described {
			song.lines, song.timedByWord, song.described, song.unclear = lines, joined, described, unclear[string(frame)]
		}
		song.frames++
		found[frameLang] = song
	}

	if len(langs) == 0 || lang != "" && found[lang].frames == 0 && unreadable {
		return nil, nil, noFrameError(mp3File, unreadable)
	}
	return langs, found, nil
}

// readLRC returns the lyrics in one language as LRC, which must be the only one if lang is empty.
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
		msg.leaveOut("the MP3 file has %d SYLT frames in language %s, but only one can be printed", song.frames, lang)
	}
	if song.unclear != nil {
		msg.warnUnclear(*song.unclear)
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

// readLines returns the lyric lines of a SYLT frame, with joined from cleanEntries and complete from parseSYLT.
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

// cleanEntries returns one entry per lyric line, and joins texts that are timed by word if line breaks show where the lines start.
func cleanEntries(entries []LyricEntry) (lines []LyricEntry, joined bool) {
	// Only a line break between two texts marks a line, not one in an entry that just clears the display.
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

// formatLRC writes one LRC line per entry, and counts the lines that parseLRC reads back differently, such as text with a word mark like <00:12.50>.
func formatLRC(entries []LyricEntry) (lrc string, changed int) {
	var b strings.Builder
	for _, entry := range entries {
		line := entry.lrcTime() + strings.ToValidUTF8(entry.Text, "\uFFFD") + "\n"
		b.WriteString(line)
		if parsed := parseLRC([]string{line}, func(int) {}); !slices.Equal(parsed, []LyricEntry{entry}) {
			changed++
		}
	}
	return b.String(), changed
}

func (e LyricEntry) lrcTime() string {
	return fmt.Sprintf("[%02d:%02d.%03d]", e.Ms/60000, e.Ms/1000%60, e.Ms%1000)
}
