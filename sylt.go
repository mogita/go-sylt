package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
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

// defaultLang stands for lyrics without a known language.
const defaultLang = "und"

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

// frameLanguage returns the normalized language of a lyrics frame, or "und" for an invalid one.
func frameLanguage(raw string) string {
	if lang, err := normalizeLanguageCode(raw); err == nil {
		return lang
	}
	return defaultLang
}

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

// parseLRC reads lines with one or more timestamps, without word marks such as <mm:ss.xx>, applies the [offset:ms] tag, and calls leftOut with the number of each line that it cannot read.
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

// lrcMilliseconds converts the digits of an LRC timestamp to milliseconds minus the offset, but not below 0, and ok is false if there are more than 59 seconds or the result does not fit in a uint32.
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

// markLines returns the entries with a line break before every line but the first, as in the example of the ID3 standard, because some players show entries without one as a single line.
func markLines(entries []LyricEntry) []LyricEntry {
	marked := slices.Clone(entries)
	for i := 1; i < len(marked); i++ {
		marked[i].Text = "\n" + marked[i].Text
	}
	return marked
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

// stdio is the file name for stdin or stdout.
const stdio = "-"

// inputName is how messages call an input file.
func inputName(path string) string {
	if path == stdio {
		return "stdin"
	}
	return path
}

// openInput opens an input file, whose kind completes the error message.
func openInput(kind, path string) (*os.File, error) {
	if path == stdio {
		return os.Stdin, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s not found: %s", kind, path)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %v", kind, err)
	}
	return f, nil
}

// options are the command line options for adding lyrics.
type options struct {
	lang      string
	plainText bool
	output    string // see writeSong
	folder    string // for a new file instead of output, created if it is missing
	msg       *messages
}

// processFiles writes the MP3 file with the lyrics and prints its path.
func processFiles(mp3File, lyricsFile string, opts options) error {
	entries, err := readLyricsFile(lyricsFile, opts.msg)
	if err != nil {
		return err
	}
	path, err := writeSong(mp3File, entries, opts)
	if err != nil {
		return err
	}
	opts.msg.info("added %s in language %s", plural(len(entries), "line"), opts.lang)
	if path == stdio {
		return nil
	}
	if strings.HasPrefix(path, "-") {
		path = "./" + path // so that other commands do not take it for an option
	}
	if err := opts.msg.result(path); err != nil {
		opts.msg.leaveOut("%s is complete, but its path cannot be printed: %v", path, err)
	}
	return nil
}

func readLyricsFile(path string, msg *messages) ([]LyricEntry, error) {
	name := inputName(path)
	f, err := openInput("lyrics file", path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	content, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("failed to read lyrics file: %v", err)
	}

	text, err := decodeLyrics(content)
	if err != nil && (bytes.HasPrefix(content, []byte("ID3")) || hasMP3Frame(content[:min(len(content), audioProbeSize)])) {
		return nil, fmt.Errorf("%s is an MP3 file, but the lyrics must come after the song", name)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to decode lyrics file %s: %v", name, err)
	}
	entries, err := parseLyrics(text, func(line int) {
		msg.leaveOut("line %d of %s cannot be read and is left out", line, name)
	})
	if err != nil {
		return nil, fmt.Errorf("%w in %s", err, name)
	}
	return entries, nil
}

// addLyrics reads the tag of the MP3 file at path and returns the complete new tag with the lyrics, and the audio that follows it.
func addLyrics(path string, src io.Reader, entries []LyricEntry, opts options) (newTag []byte, audio io.Reader, err error) {
	tag, body, err := parseTag(src)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read ID3 tag: %v", err)
	}
	if err := checkAudio(inputName(path), tag, body); err != nil {
		return nil, nil, err
	}

	// Build SYLT payload
	var payload []byte
	if tag.version == 3 {
		payload = buildSYLTEncoded(markLines(entries), opts.lang, encodingUTF16BOM)
	} else {
		payload = buildSYLT(markLines(entries), opts.lang)
	}
	if opts.plainText {
		tag.addUSLT(entries, opts.lang)
	}
	for _, frame := range tag.removeLyrics("SYLT", opts.lang) {
		data, _ := frameData(frame, tag.version) // removeLyrics only removes frames that can be read
		if data[5] != contentTypeLyrics {
			opts.msg.warn("a SYLT frame with other content than lyrics (type 0x%02x) is replaced, because a tag can only have one in language %s", data[5], opts.lang)
		}
	}
	for _, text := range tag.unclear {
		opts.msg.warnUnclear(text)
	}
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
	lang, err = checkLyricsHeader(frameData)
	if err != nil {
		return nil, lang, false, err
	}
	complete = visitEntries(frameData, func(entry LyricEntry) {
		if entry.Text != "" {
			entries = append(entries, entry)
		}
	})
	return entries, lang, complete, nil
}

// checkLyricsHeader returns the language of SYLT frame data, or an error if the data in front of the first entry is not that of lyrics with times in milliseconds.
func checkLyricsHeader(frameData []byte) (lang string, err error) {
	if len(frameData) < 7 {
		return "", fmt.Errorf("SYLT frame too short")
	}
	lang = string(frameData[1:4])
	if timestampFormat := frameData[4]; timestampFormat != timestampFormatMilliseconds {
		return lang, fmt.Errorf("unsupported timestamp format: 0x%02x", timestampFormat)
	}
	if contentType := frameData[5]; contentType != contentTypeLyrics {
		return lang, contentTypeError(contentType)
	}
	if start, _ := findTerminator(frameData, 6, getTextTerminator(frameData[0])); start == len(frameData) {
		return "", fmt.Errorf("invalid SYLT frame: no descriptor terminator")
	}
	return lang, nil
}

// visitEntries calls visit for each entry of a SYLT frame, also for those without a text, no matter what its content type and time format are, because the structure is always the same.
func visitEntries(frameData []byte, visit func(LyricEntry)) (complete bool) {
	if len(frameData) < 7 {
		return false
	}
	encoding := frameData[0]

	// Skip content descriptor based on encoding
	_, pos := findTerminator(frameData, 6, getTextTerminator(encoding))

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
			return false
		}
		pos = newPos

		// Read 4-byte timestamp
		if pos+4 > len(frameData) {
			return false
		}
		timestamp := binary.BigEndian.Uint32(frameData[pos : pos+4])
		pos += 4

		visit(LyricEntry{Text: text, Ms: timestamp})
	}

	return true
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
		return fmt.Errorf("the lyrics in %s cannot be read", inputName(mp3File))
	}
	return fmt.Errorf("%w in %s", errNoLyrics, inputName(mp3File))
}

// readSYLTFrames returns all SYLT frames in the MP3 file and the tag that they are from, as far as it can read a damaged tag.
func readSYLTFrames(mp3File string, msg *messages) (sylt [][]byte, tag id3Tag, err error) {
	f, err := openInput("MP3 file", mp3File)
	if err != nil {
		return nil, tag, err
	}
	defer func() { _ = f.Close() }()
	warnInterrupted(mp3File, msg)

	tag, audio, damage := parseTag(f)
	if damage == nil {
		if err := checkAudio(inputName(mp3File), tag, audio); err != nil {
			return nil, tag, err
		}
	}
	for frame, rest := nextFrame(tag.frames, tag.version); frame != nil; frame, rest = nextFrame(rest, tag.version) {
		if string(frame[:4]) == "SYLT" {
			sylt = append(sylt, frame)
		}
	}
	if len(sylt) == 0 && damage != nil {
		return nil, tag, fmt.Errorf("failed to read ID3 tag: %v", damage)
	}
	if len(sylt) == 0 {
		return nil, tag, noFrameError(mp3File, false)
	}
	if damage != nil {
		msg.leaveOut("the ID3 tag is damaged, so lyrics can be missing or wrong: %v", damage)
	}
	return sylt, tag, nil
}

// readSYLTFrame is parseSYLT for a whole frame from readSYLTFrames.
func readSYLTFrame(frame []byte, version byte) (entries []LyricEntry, lang string, complete bool, err error) {
	data, err := syltData(frame, version)
	if err != nil {
		return nil, "", false, err
	}
	return parseSYLT(data)
}

// syltData is frameData for a SYLT frame, or returns all of its data if only that has lyrics, because the format flags can be wrong.
func syltData(frame []byte, version byte) ([]byte, error) {
	data, err := frameData(frame, version)
	if _, lyricsErr := checkLyricsHeader(data); lyricsErr != nil {
		if _, rawErr := checkLyricsHeader(frame[id3HeaderSize:]); rawErr == nil {
			return frame[id3HeaderSize:], nil
		}
	}
	return data, err
}
