package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
)

const (
	id3HeaderSize   = 10        // tag header, footer and frame header all have this size
	id3MaxTagSize   = 1<<28 - 1 // largest synchsafe value
	id3PaddingBytes = 1024

	maxTrailingZeros = 16 // more zeros at the end of a frame with a plain size are padding

	tagFlagUnsync       byte = 0x80
	tagFlagExtended     byte = 0x40
	tagFlagExperimental byte = 0x20
	tagFlagFooter       byte = 0x10 // ID3v2.4 only

	frameFlagUnsync     byte = 0x02 // second flag byte, ID3v2.4 only
	frameFlagDataLength byte = 0x01 // the same
)

// blankHeader is what stands in place of a frame header where the padding starts.
var blankHeader = make([]byte, id3HeaderSize)

// id3Tag is an existing tag, reduced to what the new tag keeps of it.
type id3Tag struct {
	exists  bool          // false if the file has no tag
	version byte          // 3 or 4
	flags   byte          // header flags that are still true for the new tag
	frames  []byte        // all frames in their original order, ready to be written
	unclear []unclearText // texts in frames that can be wrong
}

// parseTag reads the ID3v2 tag at the start of r. The returned audio reader continues with the first byte after the tag. Without a tag it returns an empty ID3v2.4 tag. It never seeks, so r can be a pipe. If the tag is damaged, it returns an error and also the frames that can still be read. They are only good for reading, because a new tag must not lose anything.
func parseTag(r io.Reader) (tag id3Tag, audio *bufio.Reader, err error) {
	src := bufio.NewReaderSize(r, audioProbeSize)
	header, err := src.Peek(id3HeaderSize)
	if err != nil && err != io.EOF {
		return id3Tag{}, nil, err
	}
	if !bytes.HasPrefix(header, []byte("ID3")) {
		return id3Tag{version: 4}, src, nil
	}
	if len(header) < id3HeaderSize {
		return id3Tag{}, nil, errors.New("ID3 tag is truncated")
	}

	version, flags := header[3], header[5]
	knownFlags := tagFlagUnsync | tagFlagExtended | tagFlagExperimental
	switch version {
	case 3:
	case 4:
		knownFlags |= tagFlagFooter
	default:
		return id3Tag{}, nil, fmt.Errorf("unsupported version of ID3 tag: 2.%d (supported: 2.3, 2.4)", version)
	}
	var damage error
	if flags&^knownFlags != 0 {
		damage = fmt.Errorf("unknown ID3 tag flags: 0x%02x", flags)
	}
	size, ok := decodeSynchsafe(header[6:])
	if !ok {
		return id3Tag{}, nil, errTagSize
	}
	if _, err := src.Discard(id3HeaderSize); err != nil {
		return id3Tag{}, nil, err
	}

	// The buffer grows as data arrives, so a bogus size cannot cause a huge allocation.
	var buf bytes.Buffer
	_, err = io.CopyN(&buf, src, int64(size))
	truncated := err == io.EOF
	if truncated {
		damage = fmt.Errorf("ID3 tag is truncated: expected %d bytes, got %d", size, buf.Len())
	} else if err != nil {
		return id3Tag{}, nil, err
	}
	body := buf.Bytes()

	if flags&tagFlagFooter != 0 {
		footer, err := src.Peek(id3HeaderSize)
		if err != nil && err != io.EOF {
			return id3Tag{}, nil, err
		}
		if len(footer) == id3HeaderSize && bytes.HasPrefix(footer, []byte("3DI")) {
			if _, err := src.Discard(id3HeaderSize); err != nil {
				return id3Tag{}, nil, err
			}
		}
	}

	normalize := func(body []byte) ([]byte, []unclearText, error) {
		if flags&tagFlagExtended != 0 {
			var err error
			if body, err = skipExtendedHeader(body, version); err != nil {
				return nil, nil, err
			}
		}
		return normalizeFrames(body, version, flags&tagFlagUnsync != 0, truncated)
	}
	var frames []byte
	var unclear []unclearText
	if version == 3 && flags&tagFlagUnsync != 0 {
		decoded, _ := removeUnsync(body)
		frames, _, err = normalize(decoded)
		plain, _, plainErr := normalize(body)
		switch {
		case plainErr != nil:
		case err != nil: // only the stored data has valid frames
			frames, err = plain, nil
		default:
			frames, unclear = chooseReadings(frames, []flaggedFrames{{0, len(frames), plain, false}}, version, map[bool]tagEvidence{})
		}
	} else {
		frames, unclear, err = normalize(body)
	}
	if damage == nil {
		damage = err
	}
	return id3Tag{exists: true, version: version, flags: flags & tagFlagExperimental, frames: frames, unclear: unclear}, src, damage
}

// withSYLT returns the complete new tag: header, existing frames, a SYLT frame with the given payload, and padding.
func (t id3Tag) withSYLT(payload []byte) ([]byte, error) {
	size := len(t.frames) + id3HeaderSize + len(payload) + id3PaddingBytes
	if size > id3MaxTagSize {
		return nil, fmt.Errorf("ID3 tag would be too large: %d bytes (maximum: %d)", size, id3MaxTagSize)
	}
	out := make([]byte, 0, id3HeaderSize+size)
	out = append(out, 'I', 'D', '3', t.version, 0, t.flags)
	out = binary.BigEndian.AppendUint32(out, encodeSynchsafe(size))
	out = append(out, t.frames...)
	out = appendFrame(out, t.version, []byte("SYLT"), 0, 0, payload)
	return append(out, make([]byte, id3PaddingBytes)...), nil
}

// removeLyrics removes and returns the frames with the given id, "SYLT" or "USLT", that have the same language and no descriptor, of which a tag may hold only one.
func (t *id3Tag) removeLyrics(id, lang string) (removed [][]byte) {
	var frames []byte
	gone := map[string]bool{}
	for frame, rest := nextFrame(t.frames, t.version); frame != nil; frame, rest = nextFrame(rest, t.version) {
		if isLyricsFrame(frame, t.version, id, lang) {
			removed = append(removed, frame)
			gone[string(frame)] = true
		} else {
			frames = append(frames, frame...)
		}
	}
	t.frames = frames
	t.unclear = slices.DeleteFunc(t.unclear, func(text unclearText) bool { return gone[string(text.frame)] })
	return removed
}

// isLyricsFrame reports whether frame has the given id and language and an empty descriptor. It is false if the frame cannot be read.
func isLyricsFrame(frame []byte, version byte, id, lang string) bool {
	if !bytes.HasPrefix(frame, []byte(id)) {
		return false
	}
	descriptorAt := 4 // after the encoding and the language
	if id == "SYLT" {
		descriptorAt = 6 // also after the timestamp format and the content type
	}
	data, err := frameData(frame, version)
	if err != nil || len(data) < descriptorAt {
		return false
	}

	encoding, descriptor := data[0], data[descriptorAt:]
	if encoding > encodingUTF8 || !strings.EqualFold(frameLanguage(string(data[1:4])), lang) {
		return false
	}
	if (encoding == encodingUTF16BOM || encoding == encodingUTF16BE) && bomByteOrder(descriptor) != nil {
		descriptor = descriptor[2:]
	}
	return bytes.HasPrefix(descriptor, getTextTerminator(encoding))
}

// writeMP3 writes the new tag, then streams the audio.
func writeMP3(dst io.Writer, tag []byte, audio io.Reader) error {
	if _, err := dst.Write(tag); err != nil {
		return err
	}
	_, err := io.Copy(dst, audio)
	return err
}

func skipExtendedHeader(body []byte, version byte) ([]byte, error) {
	if len(body) < 4 {
		return nil, errors.New("ID3 extended header is truncated")
	}
	// Some writers set the flag but write no extended header, so the first frame follows directly.
	if validFrameID(body) {
		return body, nil
	}
	size := uint64(binary.BigEndian.Uint32(body)) + 4 // the ID3v2.3 size excludes its own 4 bytes
	if version == 4 {
		n, ok := decodeSynchsafe(body)
		if !ok {
			return nil, errors.New("invalid ID3 extended header size")
		}
		size = uint64(n)
	}
	if size > uint64(len(body)) {
		return nil, errors.New("invalid ID3 extended header size")
	}
	return body[size:], nil
}

// normalizeFrames copies all frames of a tag body without empty frames and the padding. For ID3v2.4 it also decodes unsynchronised frames and makes all sizes synchsafe. Stray data after the padding is dropped. If any other part of body is not a frame, it returns an error and the frames before that part.
func normalizeFrames(body []byte, version byte, unsync, truncated bool) (frames []byte, unclear []unclearText, err error) {
	paddingStart := len(bytes.TrimRight(body, "\x00"))
	knownFrame := -1
	var flagged []flaggedFrames
	evidence := map[bool]tagEvidence{}
	for pos := 0; pos < paddingStart; {
		// Some readers, such as ffmpeg, still find a whole frame behind the padding, so that is not stray data.
		if bytes.HasPrefix(body[pos:], blankHeader) && !plausibleFrame(bytes.TrimLeft(body[pos:], "\x00")) {
			break
		}
		size, ok := frameSize(body, pos, paddingStart, version)
		if !ok {
			if err == nil {
				err = fmt.Errorf("invalid ID3 frame at or after byte %d of the tag", pos)
			}
			// An invalid id does not matter if the sizes lead to a frame with a valid one.
			if pos > knownFrame {
				knownFrame = followSizes(body, pos, version, truncated)
			}
			if knownFrame < 0 {
				break
			}
			size = looseFrameSize(body[pos:], version)
			room := len(body) - pos - id3HeaderSize
			if size > room && !truncated {
				break
			}
			size = min(size, room)
		}
		header := body[pos : pos+id3HeaderSize]
		pos += id3HeaderSize + size
		if size == 0 {
			// The spec forbids empty frames, and some readers stop at the first one.
			continue
		}
		data := body[pos-size : pos]
		status, format := header[8], header[9]
		if version == 4 && (unsync || format&frameFlagUnsync != 0) {
			ownFlag := format&frameFlagUnsync != 0
			// A data length indicator holds the decoded size, so it stays correct.
			format &^= frameFlagUnsync
			// TagLib# adds the group byte and the data length after the encoding.
			content, contentErr := withoutExtra(format, data, version)
			extra := data[:len(data)-len(content)]
			decoded, plain := removeUnsync(content)
			if contentErr != nil || len(extra) > 0 && !hasDataLength(extra, len(content)) && !hasDataLength(extra, len(decoded)) {
				extra, content = nil, data
				decoded, plain = removeUnsync(data)
			}
			if plain {
				evidence[ownFlag] = tagEvidence{plain: evidence[ownFlag].plain + 1}
			}
			if len(decoded) < len(content) {
				start := len(frames)
				frames = appendFrame(frames, version, header[:4], status, format, bytes.Join([][]byte{extra, decoded}, nil))
				flagged = append(flagged, flaggedFrames{start, len(frames), appendFrame(nil, version, header[:4], status, format, data), ownFlag})
				continue
			}
		}
		frames = appendFrame(frames, version, header[:4], status, format, data)
	}
	if len(flagged) > 0 {
		frames, unclear = chooseReadings(frames, flagged, version, evidence)
	}
	return frames, unclear, err
}

// looksPlain reports whether the frames have more good text as they are stored than after decoding, and whether that is also true if empty lines count, where followsSpec tells that the stored bytes can be a correctly encoded frame.
func looksPlain(plain, decoded []byte, version byte, followsSpec bool) (looks, withEmptyLines bool) {
	more := func(emptyLines bool) bool {
		return countGoodText(plain, version, followsSpec, emptyLines) > countGoodText(decoded, version, followsSpec, emptyLines)
	}
	looks = more(false)
	// In correctly encoded lyrics, a wrong reading can find a text where the correct one has an empty line.
	return looks, looks && (!followsSpec || more(true))
}

// countGoodText returns the number of SYLT entries that are in the order of time, in all frames whose entries end exactly at the end of the frame, plus the number of other frames that isPlainBigEndian accepts.
func countGoodText(frames []byte, version byte, followsSpec, emptyLines bool) int {
	count := 0
	for frame, rest := nextFrame(frames, version); frame != nil; frame, rest = nextFrame(rest, version) {
		if string(frame[:4]) != "SYLT" {
			if isPlainBigEndian(frame, version, followsSpec) {
				count++
			}
			continue
		}
		// Chords and the like count only if the frame cannot be a correctly encoded one.
		data, err := syltData(frame, version)
		if _, lyricsErr := checkLyricsHeader(data); err != nil || lyricsErr != nil && followsSpec {
			continue
		}
		var times timeOrder
		complete := visitEntries(data, func(entry LyricEntry) {
			if entry.Text != "" || emptyLines {
				times.add(entry.Ms)
			}
		})
		if complete {
			count += times.forward
		}
	}
	return count
}

// timeOrder counts the times that are not lower than the one before, and those that are.
type timeOrder struct {
	forward, backward int
	last              uint32
}

func (o *timeOrder) add(ms uint32) {
	if ms >= o.last && ms < 0x20000000 { // a wrong reading takes the start of a text after an added zero as a time
		o.forward++
	} else {
		o.backward++
	}
	o.last = ms
}

// isPlainBigEndian reports whether the texts in a frame are UTF-16 with a big-endian BOM and cannot be unsynchronised.
func isPlainBigEndian(frame []byte, version byte, followsSpec bool) bool {
	data, err := frameData(frame, version)
	// Only ASCII comes before the first BOM, so that BOM has the first 0xFF.
	bom := bytes.IndexByte(data, 0xFF) - 1
	if err != nil || bom < 1 || data[0] != encodingUTF16BOM {
		return false
	}
	text := data[bom:]
	if bytes.HasPrefix(text, []byte("\xfe\xff\x00\x00\xfe\xff")) {
		return true // an empty text and the next BOM
	}
	// A Latin letter follows. In unsynchronised text, this would be a private use character.
	if len(text) < 4 || !bytes.HasPrefix(text, []byte("\xfe\xff\x00")) || text[3] == 0 || text[3] >= 0xF8 {
		return false
	}
	// TagLib# adds 0x00 before more characters, so a single text must have an even length, and a second Latin letter must follow in frames that do not start with T.
	id := string(frame[:4])
	if id[0] == 'T' && id != "TXXX" {
		return len(text)%2 == 0
	}
	oneText := version == 4 && !followsSpec && (isTextFrame(id) || id == "USER")
	return len(text) > 4 && text[4] == 0 && (!oneText || len(text)%2 == 0)
}

// nextFrame returns the first frame of frames, or nil if there is none, and the frames after it. The frames must come from normalizeFrames.
func nextFrame(frames []byte, version byte) (frame, rest []byte) {
	if len(frames) == 0 {
		return nil, nil
	}
	size := binary.BigEndian.Uint32(frames[4:8])
	if version == 4 {
		size, _ = decodeSynchsafe(frames[4:8])
	}
	end := id3HeaderSize + int(size)
	return frames[:end], frames[end:]
}

// frameSize returns the data size of the frame at pos. Some iTunes versions write plain sizes into ID3v2.4 tags. These are used only if the synchsafe reading does not end at another frame or at the padding. A plain size that takes in a part of the padding is wrong, too.
func frameSize(body []byte, pos, paddingStart int, version byte) (int, bool) {
	if !plausibleFrame(body[pos:]) {
		return 0, false
	}
	sizeBytes := body[pos+4 : pos+8]
	candidates := []uint32{binary.BigEndian.Uint32(sizeBytes)}
	if size, ok := decodeSynchsafe(sizeBytes); ok && version == 4 {
		candidates = []uint32{size, candidates[0]}
	}
	room := len(body) - pos - id3HeaderSize
	// Padding with stray data behind it comes second, because zeros inside a frame look the same.
	for _, endsAt := range []func(next int) bool{
		func(next int) bool { return next >= paddingStart },
		func(next int) bool { return bytes.HasPrefix(body[next:], blankHeader) },
	} {
		for i, size := range candidates {
			if uint64(size) > uint64(room) {
				continue
			}
			next := pos + id3HeaderSize + int(size)
			zeros := next - len(bytes.TrimRight(body[:next], "\x00"))
			if plausibleFrame(body[next:]) || endsAt(next) && (i == 0 || zeros <= maxTrailingZeros) {
				return int(size), true
			}
		}
	}
	return 0, false
}

// followSizes returns the position of the first frame with a valid id at or after pos, or -1 if the frame sizes do not lead to one. In a truncated tag, that frame can end early.
func followSizes(body []byte, pos int, version byte, truncated bool) int {
	for len(body)-pos >= id3HeaderSize {
		if plausibleFrame(body[pos:]) || truncated && validFrameID(body[pos:]) {
			return pos
		}
		size := looseFrameSize(body[pos:], version)
		if size == 0 || size > len(body)-pos-id3HeaderSize {
			return -1
		}
		pos += id3HeaderSize + size
	}
	return -1
}

// looseFrameSize returns the data size of the frame at the start of b, no matter what follows it.
func looseFrameSize(b []byte, version byte) int {
	size, ok := decodeSynchsafe(b[4:8])
	if version == 3 || !ok {
		size = binary.BigEndian.Uint32(b[4:8])
	}
	return int(min(size, math.MaxInt32)) // a larger size would be negative on 32-bit systems
}

// plausibleFrame reports whether b starts with a frame header whose size, in its smallest reading, fits into b.
func plausibleFrame(b []byte) bool {
	if len(b) < id3HeaderSize || !validFrameID(b) {
		return false
	}
	size, ok := decodeSynchsafe(b[4:8])
	if !ok {
		size = binary.BigEndian.Uint32(b[4:8])
	}
	return uint64(size) <= uint64(len(b)-id3HeaderSize)
}

// validFrameID checks the first 4 bytes of b.
func validFrameID(b []byte) bool {
	for i, c := range b[:4] {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		// iTunes writes some 3-letter ID3v2.2 ids into newer tags, filled up with a NUL or a space.
		if i == 3 && (c == 0 || c == ' ') {
			continue
		}
		return false
	}
	return true
}

func appendFrame(dst []byte, version byte, id []byte, status, format byte, data []byte) []byte {
	size := uint32(len(data))
	if version == 4 {
		size = encodeSynchsafe(len(data))
	}
	dst = append(dst, id...)
	dst = binary.BigEndian.AppendUint32(dst, size)
	dst = append(dst, status, format)
	return append(dst, data...)
}

// removeUnsync reverses the unsynchronisation scheme, or returns b unchanged and true if it is certainly not encoded.
func removeUnsync(b []byte) (decoded []byte, plain bool) {
	var added, missing bool
	for i := 1; i < len(b); i++ {
		if b[i-1] != 0xFF {
			continue
		}
		// Every writer adds 0x00 between 0xFF and a byte of 0xE0 or more.
		if b[i] >= 0xE0 {
			return b, true
		}
		// TagLib# also adds it before 0x20 to 0xDF, but then before all of them.
		missing = missing || b[i] >= 0x20
		added = added || b[i] == 0 && i+1 < len(b) && b[i+1] >= 0x20 && b[i+1] < 0xE0
	}
	if added && missing {
		return b, true
	}
	return bytes.ReplaceAll(b, []byte{0xFF, 0x00}, []byte{0xFF}), false
}

// decodeSynchsafe reads 4 bytes with 7 bits each. It reports false if a high bit is set.
func decodeSynchsafe(b []byte) (uint32, bool) {
	v := binary.BigEndian.Uint32(b)
	return v&0x7F | v>>1&0x3F80 | v>>2&0x1FC000 | v>>3&0xFE00000, v&0x80808080 == 0
}

func encodeSynchsafe(n int) uint32 {
	v := uint32(n)
	return v&0x7F | v&0x3F80<<1 | v&0x1FC000<<2 | v&0xFE00000<<3
}
