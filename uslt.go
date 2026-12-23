package main

import "strings"

// addUSLT adds the lyrics to the frames of t as plain text, one line per entry. It replaces the plain lyrics that have the same language and no descriptor.
func (t *id3Tag) addUSLT(entries []LyricEntry, lang string) {
	t.removeLyrics("USLT", lang)
	encoding := encodingUTF8
	if t.version == 3 {
		encoding = encodingUTF16BOM
	}
	t.frames = appendFrame(t.frames, t.version, []byte("USLT"), 0, 0, buildUSLT(entries, lang, encoding))
}

// buildUSLT creates a USLT frame payload with an empty content descriptor.
func buildUSLT(entries []LyricEntry, lang string, encoding byte) []byte {
	lines := make([]string, len(entries))
	for i, entry := range entries {
		lines[i] = entry.Text
	}
	buf := append([]byte{encoding}, lang...)
	buf = appendText(buf, "", encoding)
	buf = appendText(buf, strings.Join(lines, "\n"), encoding)
	return buf[:len(buf)-len(getTextTerminator(encoding))] // the lyrics end with the frame
}
