package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// SYLT frame byte constants per the ID3v2.4 SYLT spec.
const (
	encodingISO88591 byte = 0x00 // ISO-8859-1 (Latin-1)
	encodingUTF16BOM byte = 0x01 // UTF-16 with BOM
	encodingUTF16BE  byte = 0x02 // UTF-16 big-endian, no BOM
	encodingUTF8     byte = 0x03 // UTF-8

	timestampFormatMilliseconds byte = 0x02 // absolute milliseconds

	contentTypeLyrics byte = 0x01

	nullByte byte = 0x00
)

type LyricEntry struct {
	Text string
	Ms   uint32
}

// validateLanguageCode checks if the language code is a valid 3-letter ISO 639-2 code
func validateLanguageCode(lang string) error {
	if len(lang) != 3 {
		return fmt.Errorf("language code must be exactly 3 characters, got %d", len(lang))
	}
	// Basic validation - only lowercase letters
	for _, r := range lang {
		if r < 'a' || r > 'z' {
			return fmt.Errorf("language code must contain only lowercase letters")
		}
	}
	return nil
}

// normalizeLanguageCode lowercases the input and validates it as a 3-letter
// ISO 639-2 code. Returns the normalized code on success.
func normalizeLanguageCode(lang string) (string, error) {
	lower := strings.ToLower(lang)
	if err := validateLanguageCode(lower); err != nil {
		return "", err
	}
	return lower, nil
}

var lineEndRegexp = regexp.MustCompile(`\r\n?|\n`)

// parseLyrics reads LRC, SRT or WebVTT, sorts the entries by time as the ID3v2 spec asks of SYLT, and calls leftOut with the number of each line that it cannot read.
func parseLyrics(content string, leftOut func(line int)) ([]LyricEntry, error) {
	lines, numbers := splitLines(content)
	unreadable := false
	report := func(line int) {
		unreadable = true
		leftOut(numbers[line-1])
	}

	var entries []LyricEntry
	if srt, vtt := cueFormat(lines); srt || vtt {
		entries = parseCues(lines, vtt, report)
	} else {
		entries = parseLRC(lines, report)
	}
	if len(entries) == 0 && unreadable {
		return nil, errors.New("no text with a valid time")
	}
	if len(entries) == 0 {
		return nil, errNoLyrics
	}

	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Ms < entries[j].Ms })
	return entries, nil
}

// joinedFileRegex finds a second file that was joined without a line break, by its BOM and an LRC tag or time, a cue number, a cue time or a WebVTT header.
var joinedFileRegex = regexp.MustCompile(`([^\x{FEFF}])\x{FEFF}+(\s*(?:\[\s*[\w#]+\s*:|\d+\s*$|(?:\d+\s+)?\d+:\d|WEBVTT(?:\s|$)))`)

// splitLines returns the lines, with an empty line before a joined file, and the number that each of them has in the content.
func splitLines(content string) (lines []string, numbers []int) {
	for i, line := range lineEndRegexp.Split(strings.TrimPrefix(content, "\ufeff"), -1) {
		for _, part := range strings.Split(joinedFileRegex.ReplaceAllString(line, "$1\n\n$2"), "\n") {
			lines, numbers = append(lines, part), append(numbers, i+1)
		}
	}
	return lines, numbers
}

const lrcTimestamp = `(\d+):(\d{1,2})(?:[.:](\d{1,3}))?`

var (
	lrcLeadingRegex = regexp.MustCompile(`^[\s\p{Z}\p{Cf}]*\[` + lrcTimestamp + `\]`)
	// Square brackets without a fraction, as in "at [12:30]", are lyric text.
	lrcMarksRegex  = regexp.MustCompile(`\s*(?:(?:\[\d+:\d{1,2}[.:]\d{1,3}\]|<` + lrcTimestamp + `>)\s*)+`)
	lrcOffsetRegex = regexp.MustCompile(`(?i)\[\s*offset\s*:([^\]]*)\]`)
	lrcVocalsRegex = regexp.MustCompile(`(?i)(?:^|\]\s*)\[\s*bg\s*:\s*[^\s\]]`)
	// Tag values may contain one level of brackets, as in [ti:Song [Live]].
	lrcMetadataRegex = regexp.MustCompile(`^(?:\[\s*[A-Za-z#]\w*\s*:(?:[^\[\]]|\[[^\[\]]*\])*\]\s*)+$`)
)

// parseLRC parses LRC format. Lines may contain one or more leading
// timestamps such as [mm:ss], [mm:ss.xx] or [mm:ss:xx]; each timestamp
// produces an entry pointing at the same text. Word marks such as
// [mm:ss.xx] or <mm:ss.xx> are removed from the text. The [offset:ms] tag is
// applied, and leftOut gets the numbers of the lines that cannot be parsed.
func parseLRC(lines []string, leftOut func(line int)) []LyricEntry {
	// The offset applies to the whole file, so it must be known before any timestamp is converted.
	var offset int64
	for i, line := range lines {
		line = visible(line)
		m := lrcOffsetRegex.FindStringSubmatch(line)
		if m == nil || strings.TrimSpace(m[1]) == "" || !lrcMetadataRegex.MatchString(line) {
			continue
		}
		value, err := strconv.ParseInt(strings.ReplaceAll(m[1], " ", ""), 10, 32)
		if err != nil {
			leftOut(i + 1)
			continue
		}
		offset = value
	}

	var entries []LyricEntry
	for i, line := range lines {
		line = strings.TrimSpace(line)
		seen := visible(line)
		// Unlike other tags, background vocals such as [bg:<00:01.20>oh] are lyrics.
		if seen == "" || lrcMetadataRegex.MatchString(seen) && !lrcVocalsRegex.MatchString(lrcMarksRegex.ReplaceAllString(seen, "")) {
			continue
		}

		var starts []uint32
		complete, hasFraction := true, false
		for {
			m := lrcLeadingRegex.FindStringSubmatch(line)
			// After a timestamp with a fraction, one without it is lyric text, as in "[00:12.00][3:16] John".
			if m == nil || hasFraction && m[3] == "" {
				break
			}
			hasFraction = hasFraction || m[3] != ""
			ms, ok := lrcMilliseconds(m[1], m[2], m[3], offset)
			if ok {
				starts = append(starts, ms)
			}
			complete = complete && ok
			line = strings.TrimSpace(line[len(m[0]):])
		}

		text := strings.TrimSpace(lrcMarksRegex.ReplaceAllStringFunc(line, func(marks string) string {
			if strings.ContainsAny(marks, " \t") {
				return " "
			}
			return ""
		}))
		if visible(text) == "" && (len(starts) > 0 || !complete) {
			continue
		}
		if len(starts) == 0 || !complete {
			leftOut(i + 1)
		}

		for _, ms := range starts {
			entries = append(entries, LyricEntry{Text: text, Ms: ms})
		}
	}

	return entries
}

// lrcMilliseconds converts the digits of an LRC timestamp to milliseconds.
// A positive offset makes lyrics appear sooner. The result is clamped at 0;
// ok is false if it does not fit in a uint32 or has more than 59 seconds.
func lrcMilliseconds(minutes, seconds, fraction string, offset int64) (ms uint32, ok bool) {
	m, err := strconv.ParseInt(minutes, 10, 32)
	if err != nil {
		return 0, false
	}
	s, _ := strconv.ParseInt(seconds, 10, 64)
	if s > 59 {
		return 0, false
	}
	f, _ := strconv.ParseInt((fraction + "000")[:3], 10, 64)

	total := max((m*60+s)*1000+f-offset, 0)
	if total > 1<<32-1 {
		return 0, false
	}
	return uint32(total), true
}

// buildSYLT creates a SYLT frame payload with UTF-8 text, which only ID3v2.4 defines.
func buildSYLT(entries []LyricEntry, lang string) []byte {
	return buildSYLTEncoded(entries, lang, encodingUTF8)
}

// buildSYLTEncoded creates a SYLT frame payload with millisecond timestamps
// and the lyrics content type. The encoding is encodingUTF8 or
// encodingUTF16BOM. parseSYLTFrame reads the other ID3v2 encodings too.
func buildSYLTEncoded(entries []LyricEntry, lang string, encoding byte) []byte {
	buf := make([]byte, 0, 128)
	buf = append(buf, encoding)                    // text encoding
	buf = append(buf, []byte(lang)...)             // language (3 bytes)
	buf = append(buf, timestampFormatMilliseconds) // timestamp format
	buf = append(buf, contentTypeLyrics)           // content type
	buf = appendText(buf, "", encoding)            // empty content descriptor

	for _, entry := range entries {
		buf = appendText(buf, entry.Text, encoding)
		ts := make([]byte, 4)
		binary.BigEndian.PutUint32(ts, entry.Ms)
		buf = append(buf, ts...)
	}
	return buf
}

// appendText appends text and its terminator in the given encoding.
func appendText(buf []byte, text string, encoding byte) []byte {
	if encoding == encodingUTF16BOM {
		buf = append(buf, 0xFF, 0xFE) // little endian BOM
		for _, unit := range utf16.Encode([]rune(text)) {
			buf = binary.LittleEndian.AppendUint16(buf, unit)
		}
	} else {
		buf = append(buf, text...)
	}
	return append(buf, getTextTerminator(encoding)...)
}

// getOutputPath creates output filename with " - sylt" suffix
func getOutputPath(inputPath string) string {
	dir := filepath.Dir(inputPath)
	base := filepath.Base(inputPath)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	return filepath.Join(dir, name+" - sylt"+ext)
}

// options are the command line options for adding lyrics.
type options struct {
	lang    string
	uslt    bool
	output  string // empty means the default path
	inPlace bool
	msg     *messages
}

// processFiles writes the MP3 file with the lyrics and prints its path.
func processFiles(mp3File, lyricsFile string, opts options) error {
	// Check if files exist
	if _, err := os.Stat(mp3File); os.IsNotExist(err) {
		return fmt.Errorf("MP3 file not found: %s", mp3File)
	}
	if _, err := os.Stat(lyricsFile); os.IsNotExist(err) {
		return fmt.Errorf("lyrics file not found: %s", lyricsFile)
	}

	// Read lyrics file
	content, err := os.ReadFile(lyricsFile)
	if err != nil {
		return fmt.Errorf("failed to read lyrics file: %v", err)
	}

	text, err := decodeLyrics(content)
	if err != nil {
		return fmt.Errorf("failed to decode lyrics file %s: %v", lyricsFile, err)
	}

	// Parse lyrics
	entries, err := parseLyrics(text, func(line int) {
		opts.msg.leaveOut("line %d of %s cannot be read and is left out", line, lyricsFile)
	})
	if err != nil {
		return fmt.Errorf("%w in %s", err, lyricsFile)
	}

	if opts.inPlace {
		if err := updateInPlace(mp3File, entries, opts); err != nil {
			return err
		}
		return finishFile(mp3File, entries, opts)
	}

	// Generate output path
	outputPath, err := chooseOutputPath(mp3File, opts)
	if err != nil {
		return err
	}

	src, err := os.Open(mp3File)
	if err != nil {
		return fmt.Errorf("failed to open MP3 file: %v", err)
	}
	defer func() { _ = src.Close() }()

	// Build the whole tag before touching the output path
	newTag, audio, err := addLyrics(mp3File, src, entries, opts)
	if err != nil {
		return err
	}
	if err := writeOutput(outputPath, newTag, audio); err != nil {
		return fmt.Errorf("failed to write output MP3 file: %v", err)
	}
	return finishFile(outputPath, entries, opts)
}

// finishFile reports a written file.
func finishFile(path string, entries []LyricEntry, opts options) error {
	opts.msg.info("added %d lines in language %s", len(entries), opts.lang)
	return opts.msg.result(path)
}

// chooseOutputPath returns the path for a new MP3 file. A path from -o must not exist yet.
func chooseOutputPath(mp3File string, opts options) (string, error) {
	if opts.output == "" {
		return getOutputPath(mp3File), nil
	}
	if _, err := os.Lstat(opts.output); err == nil {
		return "", fmt.Errorf("the output file already exists: %s (use --in-place to update an MP3 file)", opts.output)
	}
	dir := filepath.Dir(opts.output)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("output folder not found: %s", dir)
	}
	return opts.output, nil
}

// addLyrics reads the tag of the MP3 file at path and returns the complete new tag with the lyrics, and the audio that follows it.
func addLyrics(path string, src io.Reader, entries []LyricEntry, opts options) (newTag []byte, audio io.Reader, err error) {
	tag, body, err := parseTag(src)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read ID3 tag: %v", err)
	}
	if err := checkAudio(path, tag, body); err != nil {
		return nil, nil, err
	}

	// Build SYLT payload
	var payload []byte
	if tag.version == 3 {
		payload = buildSYLTEncoded(entries, opts.lang, encodingUTF16BOM)
	} else {
		payload = buildSYLT(entries, opts.lang)
	}
	if opts.uslt {
		tag.addUSLT(entries, opts.lang)
	}
	tag.removeLyrics("SYLT", opts.lang)
	newTag, err = tag.withSYLT(payload)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build ID3 tag: %v", err)
	}
	return newTag, body, nil
}

// contentTypeError is the content type of a SYLT frame that contains something else than lyrics, such as chords.
type contentTypeError byte

func (e contentTypeError) Error() string {
	return fmt.Sprintf("unsupported content type: 0x%02x", byte(e))
}

// parseSYLTFrame parses SYLT frame data and returns entries and language code
func parseSYLTFrame(frameData []byte) ([]LyricEntry, string, error) {
	entries, lang, _, err := parseSYLT(frameData)
	return entries, lang, err
}

// parseSYLT is parseSYLTFrame and also reports whether the last entry ends exactly at the end of the data. If it does not, the data is damaged, or has a wrong size.
func parseSYLT(frameData []byte) (entries []LyricEntry, lang string, complete bool, err error) {
	if len(frameData) < 7 {
		return nil, "", false, fmt.Errorf("SYLT frame too short")
	}

	// Parse header
	encoding := frameData[0]
	lang = string(frameData[1:4])
	timestampFormat := frameData[4]
	if timestampFormat != timestampFormatMilliseconds {
		return nil, lang, false, fmt.Errorf("unsupported timestamp format: 0x%02x", timestampFormat)
	}

	contentType := frameData[5]
	if contentType != contentTypeLyrics {
		return nil, lang, false, contentTypeError(contentType)
	}

	// Skip content descriptor based on encoding
	pos := 6
	terminator := getTextTerminator(encoding)
	start, pos := findTerminator(frameData, pos, terminator)
	if start == len(frameData) {
		return nil, "", false, fmt.Errorf("invalid SYLT frame: no descriptor terminator")
	}

	// Parse synchronized text entries
	for pos < len(frameData) {
		// Some writers put a BOM only on the descriptor, so its byte order applies to text without one.
		textEncoding := encoding
		if encoding == encodingUTF16BOM && bomByteOrder(frameData[6:]) == binary.BigEndian && bomByteOrder(frameData[pos:]) == nil {
			textEncoding = encodingUTF16BE
		}

		// Read text based on encoding
		text, newPos, err := readEncodedText(frameData, pos, textEncoding)
		if err != nil {
			return entries, lang, false, nil
		}
		pos = newPos

		// Read 4-byte timestamp
		if pos+4 > len(frameData) {
			return entries, lang, false, nil
		}
		timestamp := binary.BigEndian.Uint32(frameData[pos : pos+4])
		pos += 4

		if text != "" {
			entries = append(entries, LyricEntry{Text: text, Ms: timestamp})
		}
	}

	return entries, lang, true, nil
}

// getTextTerminator returns the terminator bytes for the given encoding
func getTextTerminator(encoding byte) []byte {
	switch encoding {
	case encodingISO88591:
		return []byte{nullByte}
	case encodingUTF16BOM:
		return []byte{nullByte, nullByte}
	case encodingUTF16BE:
		return []byte{nullByte, nullByte}
	case encodingUTF8:
		return []byte{nullByte}
	default:
		return []byte{nullByte} // fallback to single byte
	}
}

// findTerminator returns the start and end offsets of the first terminator at
// or after pos. Both are len(data) if there is none.
func findTerminator(data []byte, pos int, terminator []byte) (start, end int) {
	// For UTF-16, we need to advance by 2 bytes at a time to maintain alignment
	step := len(terminator)
	for ; pos+step <= len(data); pos += step {
		if string(data[pos:pos+step]) == string(terminator) {
			return pos, pos + step
		}
	}
	return len(data), len(data)
}

// readEncodedText reads text based on the specified encoding
func readEncodedText(data []byte, pos int, encoding byte) (string, int, error) {
	if pos >= len(data) {
		return "", pos, fmt.Errorf("no text found")
	}

	textEnd, next := findTerminator(data, pos, getTextTerminator(encoding))
	text, err := decodeText(data[pos:textEnd], encoding)
	if err != nil {
		return "", textEnd, err
	}
	return text, next, nil
}

// decodeText decodes text bytes according to the specified encoding
func decodeText(data []byte, encoding byte) (string, error) {
	switch encoding {
	case encodingISO88591: // ISO-8859-1 (Latin1)
		// Convert Latin1 to UTF-8
		runes := make([]rune, len(data))
		for i, b := range data {
			runes[i] = rune(b)
		}
		return string(runes), nil
	case encodingUTF16BOM: // UTF-16 with BOM
		// Check for BOM and decode accordingly
		if order := bomByteOrder(data); order != nil {
			return decodeUTF16(data[2:], order)
		}
		// No BOM, assume little endian (common default)
		return decodeUTF16(data, binary.LittleEndian)
	case encodingUTF16BE: // UTF-16BE without BOM
		return decodeUTF16(data, binary.BigEndian)
	case encodingUTF8: // UTF-8
		return string(data), nil
	default:
		return "", fmt.Errorf("unsupported encoding: 0x%02x", encoding)
	}
}

// bomByteOrder returns the byte order given by a leading UTF-16 BOM, or nil if there is none
func bomByteOrder(data []byte) binary.ByteOrder {
	if len(data) < 2 {
		return nil
	}
	switch binary.BigEndian.Uint16(data) {
	case 0xFEFF:
		return binary.BigEndian
	case 0xFFFE:
		return binary.LittleEndian
	}
	return nil
}

// decodeUTF16 decodes UTF-16 bytes without a BOM in the given byte order
func decodeUTF16(data []byte, order binary.ByteOrder) (string, error) {
	if len(data)%2 != 0 {
		return "", fmt.Errorf("invalid UTF-16 data length")
	}

	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[2*i:])
	}
	return string(utf16.Decode(units)), nil
}

// readSYLT shows the SYLT frames of an MP3 file. It returns an error if none of them can be read.
func readSYLT(mp3File string, msg *messages) error {
	// Check if file exists
	if _, err := os.Stat(mp3File); os.IsNotExist(err) {
		return fmt.Errorf("MP3 file not found: %s", mp3File)
	}

	frames, version, err := readSYLTFrames(mp3File, msg)
	if err != nil {
		return err
	}

	var shown []string
	unreadable := false
	for i, frame := range frames {
		entries, lang, complete, err := readSYLTFrame(frame, version)
		if err != nil {
			unreadable = msg.skipFrame(i+1, err, true) || unreadable
			continue
		}
		if !complete {
			msg.leaveOut("SYLT frame %d is cut off", i+1)
		}
		shown = append(shown, displaySYLT(entries, lang))
	}
	if len(shown) == 0 {
		return noFrameError(mp3File, unreadable)
	}
	return msg.result(strings.Join(shown, "\n\n"))
}

// skipFrame reports a SYLT frame that cannot be read, and returns true if the result misses its lyrics.
func (m *messages) skipFrame(number int, err error, wanted bool) bool {
	const format = "skipped SYLT frame %d: %v"
	var other contentTypeError
	if errors.As(err, &other) || !wanted {
		m.warn(format, number, err)
		return false
	}
	m.leaveOut(format, number, err)
	return true
}

// noFrameError is the error for an MP3 file without any lyrics that can be used.
func noFrameError(mp3File string, unreadable bool) error {
	if unreadable {
		return fmt.Errorf("the lyrics in %s cannot be read", mp3File)
	}
	return fmt.Errorf("%w in %s", errNoLyrics, mp3File)
}

// readSYLTFrames returns all SYLT frames in the MP3 file and the version of the tag, as far as it can read a damaged tag.
func readSYLTFrames(mp3File string, msg *messages) (sylt [][]byte, version byte, err error) {
	f, err := os.Open(mp3File)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to open MP3 file: %v", err)
	}
	defer func() { _ = f.Close() }()

	tag, audio, damage := parseTag(f)
	if damage == nil {
		if err := checkAudio(mp3File, tag, audio); err != nil {
			return nil, 0, err
		}
	}
	for frame, rest := nextFrame(tag.frames, tag.version); frame != nil; frame, rest = nextFrame(rest, tag.version) {
		if string(frame[:4]) == "SYLT" {
			sylt = append(sylt, frame)
		}
	}
	if len(sylt) == 0 && damage != nil {
		return nil, 0, fmt.Errorf("failed to read ID3 tag: %v", damage)
	}
	if len(sylt) == 0 {
		return nil, 0, noFrameError(mp3File, false)
	}
	if damage != nil {
		msg.leaveOut("the ID3 tag is damaged, so lyrics can be missing or wrong: %v", damage)
	}
	return sylt, tag.version, nil
}

// readSYLTFrame is parseSYLT for a whole frame from readSYLTFrames.
func readSYLTFrame(frame []byte, version byte) (entries []LyricEntry, lang string, complete bool, err error) {
	data, err := frameData(frame, version)
	if err == nil {
		entries, lang, complete, err = parseSYLT(data)
	}
	if err != nil {
		// The format flags can be wrong. The checks in parseSYLTFrame make it unlikely that other data passes as lyrics.
		if rawEntries, rawLang, rawComplete, rawErr := parseSYLT(frame[id3HeaderSize:]); rawErr == nil {
			return rawEntries, rawLang, rawComplete, nil
		}
	}
	return entries, lang, complete, err
}

// displaySYLT returns SYLT content in a readable format
func displaySYLT(entries []LyricEntry, lang string) string {
	lines := []string{"Language: " + lang}
	for _, entry := range entries {
		lines = append(lines, fmt.Sprintf("[%02d:%02d.%03d] %s", entry.Ms/60000, entry.Ms/1000%60, entry.Ms%1000, entry.Text))
	}
	return strings.Join(lines, "\n")
}
