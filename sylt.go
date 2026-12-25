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

// parseLyrics detects format and parses lyrics file, sorted by timestamp as the ID3v2 spec asks of SYLT.
func parseLyrics(content string, filename string) ([]LyricEntry, error) {
	ext := strings.ToLower(filepath.Ext(filename))

	var entries []LyricEntry
	var err error
	switch ext {
	case ".lrc":
		entries, err = parseLRC(content)
	case ".srt":
		entries, err = parseSRT(content)
	case ".vtt":
		entries, err = parseVTT(content)
	default:
		return nil, fmt.Errorf("unsupported file format: %s (supported: .lrc, .srt, .vtt)", ext)
	}
	if err != nil {
		return nil, err
	}

	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Ms < entries[j].Ms })
	return entries, nil
}

// parseLRC parses LRC format. Lines may contain one or more leading
// timestamps such as [mm:ss], [mm:ss.xx] or [mm:ss:xx]; each timestamp
// produces an entry pointing at the same text. Word marks such as
// [mm:ss.xx] or <mm:ss.xx> are removed from the text. The [offset:ms] tag is
// applied, and lines that cannot be parsed are reported on stderr.
func parseLRC(content string) ([]LyricEntry, error) {
	return parseLRCLines(content, warnLRCLine)
}

// parseLRCLines is parseLRC with its own handling of lines that cannot be parsed.
func parseLRCLines(content string, warn func(number int)) ([]LyricEntry, error) {
	const timestamp = `(\d+):(\d{1,2})(?:[.:](\d{1,3}))?`
	leadingRegex := regexp.MustCompile(`^\[` + timestamp + `\]`)
	// Square brackets without a fraction, as in "at [12:30]", are lyric text.
	marksRegex := regexp.MustCompile(`\s*(?:(?:\[\d+:\d{1,2}[.:]\d{1,3}\]|<` + timestamp + `>)\s*)+`)
	offsetRegex := regexp.MustCompile(`(?i)\[\s*offset\s*:([^\]]*)\]`)
	// Tag values may contain one level of brackets, as in [ti:Song [Live]].
	metadataRegex := regexp.MustCompile(`^(?:\[\s*[A-Za-z#]\w*\s*:(?:[^\[\]]|\[[^\[\]]*\])*\]\s*)+$`)

	lines := regexp.MustCompile(`\r\n?|\n`).Split(strings.TrimPrefix(content, "\ufeff"), -1)

	// The offset applies to the whole file, so it must be known before any timestamp is converted.
	var offset int64
	for i, line := range lines {
		m := offsetRegex.FindStringSubmatch(line)
		if m == nil || strings.TrimSpace(m[1]) == "" || !metadataRegex.MatchString(strings.TrimSpace(line)) {
			continue
		}
		value, err := strconv.ParseInt(strings.ReplaceAll(m[1], " ", ""), 10, 32)
		if err != nil {
			warn(i + 1)
			continue
		}
		offset = value
	}

	var entries []LyricEntry
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || metadataRegex.MatchString(line) {
			continue
		}

		var starts []uint32
		valid, hasFraction := true, false
		for {
			m := leadingRegex.FindStringSubmatch(line)
			// After a timestamp with a fraction, one without it is lyric text, as in "[00:12.00][3:16] John".
			if m == nil || hasFraction && m[3] == "" {
				break
			}
			hasFraction = hasFraction || m[3] != ""
			ms, ok := lrcMilliseconds(m[1], m[2], m[3], offset)
			valid = valid && ok
			starts = append(starts, ms)
			line = strings.TrimSpace(line[len(m[0]):])
		}

		text := strings.TrimSpace(marksRegex.ReplaceAllStringFunc(line, func(marks string) string {
			if strings.ContainsAny(marks, " \t") {
				return " "
			}
			return ""
		}))
		if len(starts) > 0 && text == "" {
			continue
		}
		if len(starts) == 0 || !valid {
			warn(i + 1)
			continue
		}

		for _, ms := range starts {
			entries = append(entries, LyricEntry{Text: text, Ms: ms})
		}
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("no valid LRC entries found")
	}
	return entries, nil
}

// lrcMilliseconds converts the digits of an LRC timestamp to milliseconds.
// A positive offset makes lyrics appear sooner. The result is clamped at 0;
// ok is false if it does not fit in a uint32.
func lrcMilliseconds(minutes, seconds, fraction string, offset int64) (ms uint32, ok bool) {
	m, err := strconv.ParseInt(minutes, 10, 32)
	if err != nil {
		return 0, false
	}
	s, _ := strconv.ParseInt(seconds, 10, 64)
	f, _ := strconv.ParseInt((fraction + "000")[:3], 10, 64)

	total := max((m*60+s)*1000+f-offset, 0)
	if total > 1<<32-1 {
		return 0, false
	}
	return uint32(total), true
}

func warnLRCLine(number int) {
	fmt.Fprintf(os.Stderr, "Warning: failed to parse LRC line %d\n", number)
}

// parseSRT parses SRT subtitle format
func parseSRT(content string) ([]LyricEntry, error) {
	var entries []LyricEntry

	// Split content into blocks separated by double newlines
	blocks := regexp.MustCompile(`\n\s*\n`).Split(content, -1)
	timeRegex := regexp.MustCompile(`(\d{1,2}):(\d{2}):(\d{2})[,.](\d{3})\s*-->\s*\d{1,2}:\d{2}:\d{2}[,.]\d{3}`)

	for _, block := range blocks {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) < 3 {
			continue
		}

		// Find the timestamp line
		var timeMatch []string
		var textLines []string
		for i, line := range lines {
			if timeMatch = timeRegex.FindStringSubmatch(line); timeMatch != nil {
				// Collect text lines after timestamp
				textLines = lines[i+1:]
				break
			}
		}

		if timeMatch == nil || len(textLines) == 0 {
			continue
		}

		hours, _ := strconv.Atoi(timeMatch[1])
		minutes, _ := strconv.Atoi(timeMatch[2])
		seconds, _ := strconv.Atoi(timeMatch[3])
		milliseconds, _ := strconv.Atoi(timeMatch[4])

		text := cleanSRTText(textLines)
		if text == "" {
			continue
		}

		totalMs := uint32((hours*3600+minutes*60+seconds)*1000 + milliseconds)
		entries = append(entries, LyricEntry{Text: text, Ms: totalMs})
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("no valid SRT entries found")
	}
	return entries, nil
}

// parseVTT parses WebVTT format. Timestamps may be either mm:ss.mmm or
// hh:mm:ss.mmm and any amount of whitespace is permitted around the
// '-->' separator. The optional WEBVTT header line is skipped if present.
func parseVTT(content string) ([]LyricEntry, error) {
	var entries []LyricEntry
	lines := strings.Split(content, "\n")

	start := 0
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "WEBVTT") {
			start = i + 1
			break
		}
	}

	// Capture groups: 1=h? (optional), 2=mm, 3=ss, 4=mmm. End side ignored.
	// Per the WebVTT spec, minutes and seconds are exactly 2 digits and
	// milliseconds are exactly 3 digits; hours (when present) may be any
	// length.
	vttRegex := regexp.MustCompile(`(?:(\d+):)?(\d{2}):(\d{2})\.(\d{3})\s*-->\s*(?:\d+:)?\d{2}:\d{2}\.\d{3}`)

	for i := start; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		matches := vttRegex.FindStringSubmatch(line)
		if len(matches) != 5 {
			continue
		}

		hours := 0
		if matches[1] != "" {
			hours, _ = strconv.Atoi(matches[1])
		}
		minutes, _ := strconv.Atoi(matches[2])
		seconds, _ := strconv.Atoi(matches[3])
		milliseconds, _ := strconv.Atoi(matches[4])

		text := ""
		j := i + 1
		for ; j < len(lines); j++ {
			nextLine := strings.TrimSpace(lines[j])
			if nextLine == "" {
				break
			}
			if text != "" {
				text += " "
			}
			text += nextLine
		}
		i = j // skip past consumed text lines so they aren't re-scanned

		text = cleanVTTText(text)
		if text == "" {
			continue
		}

		totalMs := uint32((hours*3600+minutes*60+seconds)*1000 + milliseconds)
		entries = append(entries, LyricEntry{Text: text, Ms: totalMs})
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("no valid VTT entries found")
	}
	return entries, nil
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
}

// processFiles handles the main logic
func processFiles(mp3File, lyricsFile string, opts options) error {
	// Check if files exist
	if _, err := os.Stat(mp3File); os.IsNotExist(err) {
		return fmt.Errorf("MP3 file not found: %s", mp3File)
	}
	if err := checkMP3Input(mp3File); err != nil {
		return err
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
	entries, err := parseLyrics(text, lyricsFile)
	if err != nil {
		return fmt.Errorf("failed to parse lyrics: %v", err)
	}

	if opts.inPlace {
		return updateInPlace(mp3File, entries, opts)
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
	newTag, audio, err := addLyrics(src, entries, opts)
	if err != nil {
		return err
	}
	if err := writeOutput(outputPath, newTag, audio); err != nil {
		return fmt.Errorf("failed to write output MP3 file: %v", err)
	}

	return nil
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

// addLyrics reads the tag of the MP3 file and returns the complete new tag with the lyrics, and the audio that follows it.
func addLyrics(src io.Reader, entries []LyricEntry, opts options) (newTag []byte, audio io.Reader, err error) {
	tag, audio, err := parseTag(src)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read ID3 tag: %v", err)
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
	return newTag, audio, nil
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
		return nil, "", false, fmt.Errorf("unsupported timestamp format: 0x%02x", timestampFormat)
	}

	contentType := frameData[5]
	if contentType != contentTypeLyrics {
		return nil, "", false, fmt.Errorf("unsupported content type: 0x%02x", contentType)
	}

	// Skip content descriptor based on encoding
	pos := 6
	terminator := getTextTerminator(encoding)
	pos = skipDescriptor(frameData, pos, terminator)
	if pos >= len(frameData) {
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

// skipDescriptor skips the content descriptor field
func skipDescriptor(data []byte, pos int, terminator []byte) int {
	_, end := findTerminator(data, pos, terminator)
	return end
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
func readSYLT(mp3File string) error {
	// Check if file exists
	if _, err := os.Stat(mp3File); os.IsNotExist(err) {
		return fmt.Errorf("MP3 file not found: %s", mp3File)
	}

	frames, version, _, err := readSYLTFrames(mp3File)
	if err != nil {
		return err
	}

	// Process each SYLT frame
	shown := 0
	for i, frame := range frames {
		entries, lang, _, err := readSYLTFrame(frame, version)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: skipped SYLT frame %d: %v\n", i+1, err)
			continue
		}

		if shown > 0 {
			fmt.Println() // Add blank line between multiple frames
		}
		displaySYLT(entries, lang)
		shown++
	}
	if shown == 0 {
		return fmt.Errorf("no SYLT frame in the MP3 file can be read")
	}

	return nil
}

// readSYLTFrames returns all SYLT frames in the MP3 file, the version of the tag, and whether the tag is damaged. It reads a damaged tag as far as possible.
func readSYLTFrames(mp3File string) (sylt [][]byte, version byte, damaged bool, err error) {
	if err := checkMP3Input(mp3File); err != nil {
		return nil, 0, false, err
	}
	f, err := os.Open(mp3File)
	if err != nil {
		return nil, 0, false, fmt.Errorf("failed to open MP3 file: %v", err)
	}
	defer func() { _ = f.Close() }()

	tag, _, damage := parseTag(f)
	for frame, rest := nextFrame(tag.frames, tag.version); frame != nil; frame, rest = nextFrame(rest, tag.version) {
		if string(frame[:4]) == "SYLT" {
			sylt = append(sylt, frame)
		}
	}
	if len(sylt) == 0 && damage != nil {
		return nil, 0, true, fmt.Errorf("failed to read ID3 tag: %v", damage)
	}
	if len(sylt) == 0 {
		return nil, 0, false, errors.New("no SYLT frames found in MP3 file")
	}
	if damage != nil {
		fmt.Fprintf(os.Stderr, "Warning: the ID3 tag is damaged, so lyrics can be missing or wrong: %v\n", damage)
	}
	return sylt, tag.version, damage != nil, nil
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

// displaySYLT displays SYLT content in a readable format
func displaySYLT(entries []LyricEntry, lang string) {
	fmt.Printf("Language: %s\n", lang)
	for _, entry := range entries {
		minutes := entry.Ms / 60000
		seconds := (entry.Ms % 60000) / 1000
		milliseconds := entry.Ms % 1000
		fmt.Printf("[%02d:%02d.%03d] %s\n", minutes, seconds, milliseconds, entry.Text)
	}
}
