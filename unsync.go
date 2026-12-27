package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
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

// tagEvidence counts the parts of a tag that prove that they are not encoded, and those that prove that they are.
type tagEvidence struct {
	plain, encoded int
}

// unclearText is a text of a flagged frame for which neither reading is certain.
type unclearText struct {
	id, name    string // the name is the id and the description of the frame, if that is clear
	used, other string
	frame       []byte // in the reading that is used
	description bool   // it is the description of the frame, or the file name in GEOB
}

// chooseReadings replaces the flagged frames that were never encoded with their plain reading, and returns the texts for which that is unclear, with separate evidence for frames with and without their own flag, because different programs can have written them.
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
		looks, withEmptyLines := looksPlain(part.plain, frames[part.start:part.end], version, pair.followsSpec)
		usePlain, certain := pair.choose(looks, withEmptyLines, evidence[part.ownFlag])
		if !certain {
			unclear = append(unclear, pair.unclearTexts(usePlain)...)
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

// twoReadings is a flagged frame as it is stored and after decoding.
type twoReadings struct {
	id                       string
	plainFrame, decodedFrame []byte
	plain, decoded           frameTexts
	followsSpec              bool // the stored bytes can be the result of the encoding in the specification
	plainLength              bool // the data length indicator is the size of the stored bytes
}

// better tells which reading has clearly better texts, where small defects count less if the stored bytes support the flag.
func (r twoReadings) better() (plain, decoded bool) {
	plain = r.plain.state < r.decoded.state && r.decoded.state >= textDoubtful && (r.plain.state < textDoubtful || !r.followsSpec)
	decoded = r.decoded.state < r.plain.state && (r.plain.state >= textDoubtful || r.followsSpec)
	return plain, decoded
}

// evidence tells what the frame proves for the others: it is encoded if the plain reading is impossible, and never encoded if that reading is better and has bytes that the encoding in the specification does not produce.
func (r twoReadings) evidence() (e tagEvidence) {
	switch plain, decoded := r.better(); {
	case decoded && r.plain.state == textImpossible:
		e.encoded = 1
	case plain && !r.followsSpec:
		e.plain = 1
	}
	return e
}

// choose returns whether to use the plain reading, which needs a proof to be certain if it is not what looksPlain tells.
func (r twoReadings) choose(looksPlain, withEmptyLines bool, all tagEvidence) (usePlain, certain bool) {
	own := r.evidence()
	othersPlain := all.plain > own.plain && all.encoded == 0
	othersEncoded := all.encoded > 0 && all.plain == own.plain
	switch plain, decoded := r.better(); {
	case plain && looksPlain && othersEncoded: // two programs can have written the tag
		return true, false
	case othersEncoded:
		return false, true
	case looksPlain && othersPlain:
		return true, true
	case decoded:
		return false, !looksPlain || r.plain.state == textImpossible
	case plain && r.followsSpec:
		usePlain = looksPlain || othersPlain
		return usePlain, usePlain
	case plain:
		return true, looksPlain || othersPlain || r.plainLength
	case othersPlain && !r.followsSpec:
		return true, true
	}
	return withEmptyLines, r.decoded.state == textImpossible
}

// unclearTexts returns the texts that differ, which are the description and the first difference in the other texts.
func (r twoReadings) unclearTexts(usePlain bool) (unclear []unclearText) {
	add := func(plain, decoded, name string, description bool) {
		if plain == decoded {
			return
		}
		u := unclearText{id: r.id, name: name, frame: r.decodedFrame, description: description}
		u.other, u.used = aroundDifference(plain, decoded)
		if usePlain {
			u.used, u.other, u.frame = u.other, u.used, r.plainFrame
		}
		unclear = append(unclear, u)
	}
	first := "the description of "
	if r.id == "GEOB" {
		first = "the file name of "
	}
	add(r.plain.description, r.decoded.description, first+r.id, true)

	name := r.id
	if description := []rune(r.plain.description); len(description) > 0 && r.plain.description == r.decoded.description {
		cut := ""
		if len(description) > shownText {
			description, cut = description[:shownText], "..."
		}
		name = fmt.Sprintf("%s %q", r.id, string(description)+cut)
	}
	add(r.plain.text, r.decoded.text, name, false)
	return unclear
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

	var plainLength, decodedLength, noExtra bool
	if content, err := frameData(r.plainFrame, version); err == nil {
		extra := r.plainFrame[id3HeaderSize : len(r.plainFrame)-len(content)]
		plainLength = hasDataLength(extra, len(content))
		decodedLength = hasDataLength(extra, len(content)+len(r.decodedFrame)-len(r.plainFrame))
		noExtra = !plainLength && startsContent(extra)
	}
	read := func(frame []byte) frameTexts {
		data, _ := frameData(frame, version)
		if noExtra {
			data = frame[id3HeaderSize:]
		} else if string(frame[:4]) == "SYLT" {
			data, _ = syltData(frame, version)
		}
		return readFrameTexts(string(frame[:4]), data)
	}
	r.plain, r.decoded = read(r.plainFrame), read(r.decodedFrame)
	switch {
	case decodedLength:
		r.plain.state, r.decoded.state = textImpossible, textValid
	case plainLength && !r.followsSpec:
		r.plain.state, r.decoded.state, r.plainLength = textValid, textImpossible, true
	case r.plain.image && !r.decoded.image:
		r.decoded.state = textImpossible
	case r.decoded.image && !r.plain.image:
		r.plain.state = textImpossible
	case r.decoded.state == textValid && r.decoded.backward < r.plain.backward:
		r.plain.state = max(r.plain.state, textDoubtful)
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

// startsContent reports whether the bytes that the format flags promise in front of the content are already a part of it, because a real group byte is 0x80 or more and a real data length starts like a number.
func startsContent(extra []byte) bool {
	if len(extra) == 1 {
		return extra[0] <= encodingUTF8
	}
	return len(extra) > 1 && (extra[0] != 0 || extra[1] >= ' ')
}

// hasDataLength reports whether the bytes in front of the content of a frame have a data length indicator with this size, which TagLib# writes as a plain number and in front of the group byte.
func hasDataLength(extra []byte, size int) bool {
	if len(extra) < 4 || size == 0 {
		return false
	}
	for _, indicator := range [][]byte{extra[:4], extra[len(extra)-4:]} {
		synchsafe, ok := decodeSynchsafe(indicator)
		if int(binary.BigEndian.Uint32(indicator)) == size || ok && int(synchsafe) == size {
			return true
		}
	}
	return false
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
	description string // the first text of a frame that has more than its text, which is the file name in GEOB
	text        string // the other texts, one per line
	state       textState
	image       bool // a cover starts like a known image format
	backward    int  // how many times of the lyrics are lower than the one before
}

// readFrameTexts reads the content of a frame with this id.
func readFrameTexts(id string, data []byte) frameTexts {
	if len(data) == 0 || data[0] > encodingUTF8 {
		return frameTexts{state: textImpossible}
	}
	r := textReader{encoding: data[0], rest: data[1:]}
	var result frameTexts
	described := true
	switch {
	case id == "COMM", id == "USLT":
		r.skip(3) // language
		r.first()
		r.values()
	case id == "TXXX":
		r.first()
		r.values()
	case id == "WXXX":
		r.first()
		r.url()
	case id == "APIC":
		linked := bytes.HasPrefix(r.rest, []byte("-->\x00"))
		r.skip(bytes.IndexByte(r.rest, 0) + 2) // MIME type and picture type
		r.first()
		if linked {
			r.url()
		}
		result.image = isImage(r.rest)
	case id == "GEOB":
		r.skip(bytes.IndexByte(r.rest, 0) + 1) // MIME type
		r.first()
		r.next(true)
	case id == "SYLT":
		r.skip(5) // language, format of the times and content type
		r.first()
		result.backward = r.entries(data)
	case id == "USER":
		described = false
		r.skip(3) // language
		r.values()
	case isTextFrame(id):
		described = false
		r.values()
	default:
		return frameTexts{state: textImpossible}
	}
	if described {
		result.description, r.texts = r.texts[0], r.texts[1:]
	}
	result.text = strings.TrimRight(strings.Join(r.texts, "\n"), "\n")
	result.state = max(r.state, checkCharacters(result.description), checkCharacters(result.text))
	return result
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
		case last == 0xFE && c>>8 == 0xFF:
			state = textDoubtful // a BOM that is read one byte too early
		}
		last = c
	}
	return state
}

// imageStarts are the first bytes of PNG, GIF, BMP, WebP, TIFF, JPEG XL, JPEG 2000 and ICO images.
var imageStarts = []string{"\x89PNG", "GIF8", "BM", "RIFF", "II*\x00", "MM\x00*", "\xff\x0a", "\x00\x00\x00\x0cJXL ", "\x00\x00\x00\x0cjP  ", "\x00\x00\x01\x00"}

// isImage reports whether b starts like one of imageStarts or a JPEG, AVIF or HEIC image.
func isImage(b []byte) bool {
	if bytes.HasPrefix(b, []byte("\xff\xd8\xff")) {
		return len(b) > 3 && b[3] != 0 // an encoded JPEG has 0x00 here
	}
	if len(b) >= 8 && string(b[4:8]) == "ftyp" {
		return true
	}
	return slices.ContainsFunc(imageStarts, func(start string) bool { return bytes.HasPrefix(b, []byte(start)) })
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

// first reads the description or the file name in front of the other texts, which gives them its byte order even if it is empty.
func (r *textReader) first() {
	r.order = bomByteOrder(r.rest)
	r.next(true)
}

// next reads the next text, which must have a terminator or can end with the frame.
func (r *textReader) next(terminated bool) {
	start, end := findTerminator(r.rest, 0, getTextTerminator(r.encoding))
	r.need(!terminated || start < end, textImpossible)
	data := r.rest[:start]
	r.rest = r.rest[end:]
	if r.encoding != encodingUTF16BOM && r.encoding != encodingUTF16BE {
		text, _ := decodeText(data, r.encoding)
		r.need(utf8.ValidString(text), textDoubtful)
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
	if strings.ContainsRune(text, utf8.RuneError) {
		_, err := decodeUTF16Lyrics(data, order)
		r.need(err == nil, textDoubtful) // half a character, and not a real U+FFFD
	}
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
	r.need(len(r.rest)%len(getTextTerminator(r.encoding)) == 0, textStrayZero)
}

// url checks the URL at the end of the frame, which some writers store as UTF-16.
func (r *textReader) url() {
	if r.encoding == encodingUTF16BOM && bomByteOrder(r.rest) != nil {
		r.values()
		return
	}
	url := bytes.TrimRight(r.rest, "\x00")
	r.need(!bytes.ContainsFunc(url, func(c rune) bool { return c < ' ' }), textImpossible)
}

// entries reads the lines of a SYLT frame with the given data, and returns how many times are lower than the one before.
func (r *textReader) entries(data []byte) (backward int) {
	var b strings.Builder
	var times timeOrder
	lines := 0
	hasReplacement := slices.ContainsFunc([]string{"\xff\xfd", "\xfd\xff", "\uFFFD"}, func(c string) bool {
		return bytes.Contains(data, []byte(c)) // a U+FFFD that is stored like this is no damage
	})
	complete := visitEntries(data, func(entry LyricEntry) {
		times.add(entry.Ms)
		if entry.Text == "" || lines == maxTexts {
			return
		}
		lines++
		r.need(hasReplacement || !strings.ContainsRune(entry.Text, utf8.RuneError), textDoubtful)
		time := entry.lrcTime()
		if data[4] != timestampFormatMilliseconds {
			time = fmt.Sprintf("[%d]", entry.Ms) // the number of an MPEG frame
		}
		b.WriteString(time + strings.ReplaceAll(entry.Text, "\n", " ") + "\n")
	})
	if !complete {
		complete = visitEntries(bytes.TrimSuffix(data, []byte{0}), func(LyricEntry) {})
		r.need(complete, textDoubtful)
		r.need(false, textStrayZero)
	}
	r.texts = append(r.texts, b.String())
	return times.backward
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
