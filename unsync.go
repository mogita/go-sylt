package main

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"unicode/utf8"
)

// flaggedFrames are frames that are marked as unsynchronised, although some writers set the flag without encoding the data.
type flaggedFrames struct {
	start, end int    // position of the decoded frames
	plain      []byte // the frames as they are stored
	ownFlag    bool   // the mark is in the frame and not only in the tag
}

// tagEvidence counts the parts of a tag that are certainly not encoded, and those that are encoded.
type tagEvidence struct {
	plain, encoded int
}

// unclearText is a text of a flagged frame that is valid with and without decoding.
type unclearText struct {
	id, used, other string
	frame           []byte // in the reading that is used
}

// chooseReadings replaces the flagged frames that were never encoded with their plain reading, and returns the texts for which that is unclear. The evidence is separate for frames with and without their own flag, because different programs can have written them.
func chooseReadings(frames []byte, flagged []flaggedFrames, version byte, evidence map[bool]tagEvidence) (chosen []byte, unclear []unclearText) {
	pairs := make([]twoReadings, len(flagged))
	for i, part := range flagged {
		pairs[i] = compareReadings(part.plain, frames[part.start:part.end], version)
		own, all := pairs[i].evidence(), evidence[part.ownFlag]
		evidence[part.ownFlag] = tagEvidence{all.plain + own.plain, all.encoded + own.encoded}
	}

	pos := 0
	for i, part := range flagged {
		pair := pairs[i]
		looksPlain := countGoodText(part.plain, version) > countGoodText(frames[part.start:part.end], version)
		usePlain, certain := pair.choose(looksPlain, evidence[part.ownFlag])
		if !certain && pair.plain.text != pair.decoded.text {
			unclear = append(unclear, pair.unclearText(usePlain))
		}
		if usePlain {
			chosen = append(append(chosen, frames[pos:part.start]...), part.plain...)
			pos = part.end
		}
	}
	if pos == 0 {
		return frames, unclear
	}
	return append(chosen, frames[pos:]...), unclear
}

// unclearIn returns the unclear text of a frame, or nil if there is none.
func (t id3Tag) unclearIn(frame []byte) *unclearText {
	for i := range t.unclear {
		if bytes.Equal(t.unclear[i].frame, frame) {
			return &t.unclear[i]
		}
	}
	return nil
}

// twoReadings is a flagged frame as it is stored and after decoding.
type twoReadings struct {
	id                       string
	plainFrame, decodedFrame []byte
	plain, decoded           frameTexts
	followsSpec              bool // the stored bytes can be the result of the encoding in the specification
}

// better tells which reading has clearly better texts, where small defects count less if the stored bytes support the flag.
func (r twoReadings) better() (plain, decoded bool) {
	plain = r.plain.state < r.decoded.state && r.decoded.state >= textDoubtful && (r.plain.state < textDoubtful || !r.followsSpec)
	decoded = r.decoded.state < r.plain.state && (r.plain.state >= textDoubtful || r.followsSpec)
	return plain, decoded
}

// evidence tells what the frame proves for the others, where a frame that can be a correctly encoded one never proves the opposite.
func (r twoReadings) evidence() (e tagEvidence) {
	if plain, decoded := r.better(); decoded {
		e.encoded = 1
	} else if plain && !r.followsSpec {
		e.plain = 1
	}
	return e
}

// choose returns whether to use the plain reading, which is what looksPlain says if nothing else is certain.
func (r twoReadings) choose(looksPlain bool, all tagEvidence) (usePlain, certain bool) {
	own := r.evidence()
	othersPlain := all.plain > own.plain && all.encoded == own.encoded && !r.followsSpec
	othersEncoded := all.encoded > own.encoded && all.plain == own.plain
	switch plain, decoded := r.better(); {
	case decoded:
		return false, true
	case plain && (looksPlain || othersPlain || r.decoded.state == textImpossible):
		return true, true
	case !plain && (othersPlain || othersEncoded):
		return othersPlain, true
	}
	return looksPlain, r.decoded.state == textImpossible
}

func (r twoReadings) unclearText(usePlain bool) unclearText {
	plain, decoded := aroundDifference(r.plain.text, r.decoded.text)
	if usePlain {
		return unclearText{r.id, plain, decoded, r.plainFrame}
	}
	return unclearText{r.id, decoded, plain, r.decodedFrame}
}

// compareReadings compares the first frame that differs between two readings of the same frames.
func compareReadings(plain, decoded []byte, version byte) (r twoReadings) {
	for r.id == "" {
		r.plainFrame, plain = nextFrame(plain, version)
		r.decodedFrame, decoded = nextFrame(decoded, version)
		if r.plainFrame == nil || r.decodedFrame == nil {
			return twoReadings{}
		}
		if !bytes.Equal(r.plainFrame, r.decodedFrame) {
			r.id = string(r.plainFrame[:4])
		}
	}
	r.followsSpec = canFollowSpec(r.plainFrame[id3HeaderSize:])

	r.plain, r.decoded = readFrameTexts(r.plainFrame, version), readFrameTexts(r.decodedFrame, version)
	switch length := dataLength(r.plainFrame, version); {
	case length == len(r.decodedFrame)-id3HeaderSize:
		r.plain.state, r.decoded.state = textImpossible, textValid
	case length == len(r.plainFrame)-id3HeaderSize && !r.followsSpec:
		r.plain.state, r.decoded.state = textValid, textImpossible
	case r.plain.image && !r.decoded.image:
		r.decoded.state = textImpossible
	case r.decoded.image && !r.plain.image:
		r.plain.state = textImpossible
	case r.followsSpec && r.plain.text == r.decoded.text:
		r.decoded.state = min(r.decoded.state, r.plain.state) // the difference is only in the zeros after the text
	}
	return r
}

// canFollowSpec reports whether b can be the result of the encoding in the specification, which adds 0x00 after 0xFF only before 0x00 and before 0xE0 or more.
func canFollowSpec(b []byte) bool {
	for i := 2; i < len(b); i++ {
		if b[i-2] == 0xFF && b[i-1] == 0 && b[i] != 0 && b[i] < 0xE0 {
			return false
		}
	}
	return true
}

// dataLength returns the size that the frame content should have according to its data length indicator, including the bytes that the format flags add in front, or -1 if that is unknown.
func dataLength(frame []byte, version byte) int {
	const length = 0x01
	data, err := frameData(frame, version)
	if version != 4 || err != nil || frame[9]&length == 0 {
		return -1
	}
	added := len(frame) - id3HeaderSize - len(data)
	size, ok := decodeSynchsafe(frame[id3HeaderSize+added-4:])
	if !ok {
		return -1
	}
	return int(size) + added
}

// textState grades a reading of a frame.
type textState int

const (
	textValid     textState = iota // the texts are valid and followed by what belongs there
	textStrayZero                  // the same without the last byte, which is 0x00
	textDoubtful                   // the structure fits, but a character or the end is damaged
	textImpossible
)

// frameTexts are the texts of a frame in one reading.
type frameTexts struct {
	text  string // one text per line
	state textState
	image bool // a cover starts like a known image format
}

func readFrameTexts(frame []byte, version byte) frameTexts {
	data, err := frameData(frame, version)
	if err != nil || len(data) == 0 || data[0] > encodingUTF8 {
		return frameTexts{state: textImpossible}
	}
	r := textReader{encoding: data[0], rest: data[1:]}
	image := false
	switch id := string(frame[:4]); {
	case id == "COMM", id == "USLT":
		r.skip(3) // language
		r.next(true)
		r.next(false)
		r.end()
	case id == "USER":
		r.skip(3) // language
		r.next(false)
		r.end()
	case id == "TXXX":
		r.next(true)
		r.values()
	case id == "WXXX":
		r.next(true)
		url := bytes.TrimRight(r.rest, "\x00")
		r.need(!bytes.ContainsFunc(url, func(c rune) bool { return c < ' ' }), textImpossible)
	case id == "APIC":
		r.skip(bytes.IndexByte(r.rest, 0) + 2) // MIME type and picture type
		r.next(true)
		image = isImage(r.rest)
	case id == "GEOB":
		r.skip(bytes.IndexByte(r.rest, 0) + 1) // MIME type
		r.next(true)
		r.next(true)
	case id == "SYLT":
		r.skip(5) // language, format of the times and content type
		r.next(true)
		r.entries(data)
	case isTextFrame(id):
		r.values()
	default:
		return frameTexts{state: textImpossible}
	}
	text := strings.TrimRight(strings.Join(r.texts, "\n"), "\n")
	return frameTexts{text, max(r.state, checkCharacters(text)), image}
}

// isTextFrame reports whether a frame with this id has only texts, which includes a few ids that do not start with T, most of them from iTunes.
func isTextFrame(id string) bool {
	return id[0] == 'T' && id != "TXXX" || slices.Contains([]string{"IPLS", "GRP1", "MVNM", "MVIN", "XSOA", "XSOP", "XSOT"}, id)
}

// checkCharacters looks for characters that a wrong reading leaves behind.
func checkCharacters(text string) textState {
	state, last := textValid, rune(0)
	for _, c := range text {
		switch {
		case c == 0xFF00 || c == 0xFFFE || c == 0xFFFF:
			return textImpossible // these characters do not exist
		case c == utf8.RuneError, last == 0xFE && c > 0xFF00:
			state = textDoubtful // half a character, or a BOM that is read one byte too early
		}
		last = c
	}
	return state
}

// isImage reports whether b starts like a JPEG, PNG, GIF, BMP, WebP, TIFF, AVIF or HEIC image.
func isImage(b []byte) bool {
	if bytes.HasPrefix(b, []byte("\xff\xd8\xff")) {
		return len(b) > 3 && b[3] != 0 // an encoded JPEG has 0x00 here
	}
	if len(b) >= 8 && string(b[4:8]) == "ftyp" {
		return true
	}
	return slices.ContainsFunc([]string{"\x89PNG", "GIF8", "BM", "RIFF", "II*\x00", "MM\x00*"}, func(start string) bool { return bytes.HasPrefix(b, []byte(start)) })
}

// maxTexts is far more than a real frame has, and keeps a crafted one from using much memory.
const maxTexts = 10000

// textReader reads the texts of a frame one after the other.
type textReader struct {
	encoding byte
	order    binary.ByteOrder // of the last text that was not empty
	rest     []byte
	texts    []string
	state    textState
}

// need lowers the grade of the reading if ok is false.
func (r *textReader) need(ok bool, otherwise textState) {
	if !ok {
		r.state = max(r.state, otherwise)
	}
}

func (r *textReader) skip(n int) {
	r.need(n <= len(r.rest), textImpossible)
	r.rest = r.rest[min(n, len(r.rest)):]
}

// next reads the next text, which must have a terminator or can end with the frame.
func (r *textReader) next(terminated bool) {
	start, end := findTerminator(r.rest, 0, getTextTerminator(r.encoding))
	r.need(!terminated || start < end, textImpossible)
	data := r.rest[:start]
	r.rest = r.rest[end:]
	if r.encoding != encodingUTF16BOM && r.encoding != encodingUTF16BE {
		text, _ := decodeText(data, r.encoding)
		r.texts = append(r.texts, text)
		return
	}

	var order binary.ByteOrder = binary.BigEndian
	if r.encoding == encodingUTF16BOM && len(data) > 0 {
		if order = bomByteOrder(data); order != nil {
			data = data[2:]
		} else {
			order = r.order // some writers put a BOM only on the first text
		}
		if order == nil {
			r.state, order = textImpossible, binary.LittleEndian
		}
		if len(data) > 0 {
			r.order = order
		}
	}
	if last := len(data) - 1; len(data)%2 != 0 {
		r.need(data[last] == 0, textDoubtful)
		r.need(false, textStrayZero)
		data = data[:last]
	}
	text, _ := decodeUTF16(data, order)
	r.texts = append(r.texts, text)
}

// values reads all texts up to the end of the frame.
func (r *textReader) values() {
	zeros := len(r.rest) - len(bytes.TrimRight(r.rest, "\x00"))
	for first := true; first || len(r.rest) > zeros; first = false {
		if len(r.texts) == maxTexts {
			r.state = textImpossible
			return
		}
		r.next(false)
	}
	r.end()
}

// end checks that only zeros follow.
func (r *textReader) end() {
	r.need(len(bytes.Trim(r.rest, "\x00")) == 0, textImpossible)
	r.need(len(r.rest)%len(getTextTerminator(r.encoding)) == 0, textStrayZero)
}

// anyEntries is parseSYLT for every content type and time format, because they all have the same structure.
func anyEntries(data []byte) (entries []LyricEntry, complete bool) {
	if len(data) < 7 {
		return nil, false
	}
	data = slices.Clone(data)
	data[4], data[5] = timestampFormatMilliseconds, contentTypeLyrics
	entries, _, complete, err := parseSYLT(data)
	return entries, err == nil && complete
}

// entries reads the lines of a SYLT frame with the given data.
func (r *textReader) entries(data []byte) {
	if r.state == textImpossible {
		return
	}
	entries, complete := anyEntries(data)
	if !complete {
		_, complete = anyEntries(bytes.TrimSuffix(data, []byte{0}))
		r.need(complete, textDoubtful)
		r.need(false, textStrayZero)
	}
	var b strings.Builder
	for _, entry := range entries[:min(len(entries), maxTexts)] {
		b.WriteString(entry.lrcTime() + entry.Text + "\n")
	}
	r.texts = append(r.texts, b.String())
}

const (
	shownBefore = 20 // characters before the first difference
	shownText   = 40
)

// aroundDifference returns the line of both texts with the first difference, or a part of it.
func aroundDifference(a, b string) (partA, partB string) {
	x, y := []rune(a), []rune(b)
	same := 0
	for same < min(len(x), len(y)) && x[same] == y[same] {
		same++
	}
	from := same
	for from > 0 && x[from-1] != '\n' && same-from < shownBefore {
		from--
	}
	part := func(text []rune) string {
		end := min(len(text), from+shownText)
		for i := same + 1; i < end; i++ {
			if text[i] == '\n' {
				end = i
			}
		}
		shown := string(text[from:end])
		if from > 0 && text[from-1] != '\n' {
			shown = "..." + shown
		}
		if end < len(text) && text[end] != '\n' {
			shown += "..."
		}
		return shown
	}
	return part(x), part(y)
}
