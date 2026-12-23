package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	id3HeaderSize   = 10        // tag header, footer and frame header all have this size
	id3MaxTagSize   = 1<<28 - 1 // largest synchsafe value
	id3PaddingBytes = 1024

	tagFlagUnsync       byte = 0x80
	tagFlagExtended     byte = 0x40
	tagFlagExperimental byte = 0x20
	tagFlagFooter       byte = 0x10 // ID3v2.4 only

	frameFlagUnsync byte = 0x02 // second flag byte, ID3v2.4 only
)

// blankHeader is what stands in place of a frame header where the padding starts.
var blankHeader = make([]byte, id3HeaderSize)

// id3Tag is an existing tag, reduced to what the new tag keeps of it.
type id3Tag struct {
	version byte   // 3 or 4
	flags   byte   // header flags that are still true for the new tag
	frames  []byte // all frames in their original order, ready to be written
}

// parseTag reads the ID3v2 tag at the start of r. The returned audio reader continues with the first byte after the tag. Without a tag it returns an empty ID3v2.4 tag. It never seeks, so r can be a pipe. If the tag is damaged, it returns an error and also the frames that can still be read. They are only good for reading, because a new tag must not lose anything.
func parseTag(r io.Reader) (tag id3Tag, audio io.Reader, err error) {
	src := bufio.NewReader(r)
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
		return id3Tag{}, nil, errors.New("invalid ID3 tag size")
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

	unsync := flags&tagFlagUnsync != 0
	if unsync && version == 3 {
		body = removeUnsync(body)
	}
	if flags&tagFlagExtended != 0 {
		if body, err = skipExtendedHeader(body, version); err != nil {
			return id3Tag{}, nil, err
		}
	}
	frames, err := normalizeFrames(body, version, unsync, truncated)
	if damage == nil {
		damage = err
	}
	return id3Tag{version: version, flags: flags & tagFlagExperimental, frames: frames}, src, damage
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

// removeLyrics removes the frames with the given id, "SYLT" or "USLT", that have the same language and no descriptor. A tag may hold only one such frame.
func (t *id3Tag) removeLyrics(id, lang string) {
	var frames []byte
	for rest := t.frames; len(rest) > 0; {
		size := binary.BigEndian.Uint32(rest[4:])
		if t.version == 4 {
			size, _ = decodeSynchsafe(rest[4:])
		}
		end := id3HeaderSize + int(size)
		if !isLyricsFrame(rest[:end], t.version, id, lang) {
			frames = append(frames, rest[:end]...)
		}
		rest = rest[end:]
	}
	t.frames = frames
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
	if encoding > encodingUTF8 || !strings.EqualFold(string(data[1:4]), lang) {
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
func normalizeFrames(body []byte, version byte, unsync, truncated bool) (frames []byte, err error) {
	paddingStart := len(bytes.TrimRight(body, "\x00"))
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
			if size, ok = looseFrameSize(body[pos:], version, truncated); !ok {
				break
			}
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
			// A data length indicator holds the decoded size, so it stays correct.
			data = removeUnsync(data)
			format &^= frameFlagUnsync
		}
		frames = appendFrame(frames, version, header[:4], status, format, data)
	}
	return frames, err
}

// frameSize returns the data size of the frame at pos. Some iTunes versions write plain sizes into ID3v2.4 tags. These are used only if the synchsafe reading does not end at another frame or at the padding.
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
		func(next int) bool { return next >= paddingStart || plausibleFrame(body[next:]) },
		func(next int) bool { return bytes.HasPrefix(body[next:], blankHeader) },
	} {
		for _, size := range candidates {
			if uint64(size) <= uint64(room) && endsAt(pos+id3HeaderSize+int(size)) {
				return int(size), true
			}
		}
	}
	return 0, false
}

// looseFrameSize returns the data size of the frame at the start of b, no matter what follows it. In a truncated tag, the frame can end early.
func looseFrameSize(b []byte, version byte, truncated bool) (int, bool) {
	if len(b) < id3HeaderSize {
		return 0, false
	}
	size, ok := decodeSynchsafe(b[4:8])
	if version == 3 || !ok {
		size = binary.BigEndian.Uint32(b[4:8])
	}
	room := len(b) - id3HeaderSize
	if uint64(size) > uint64(room) {
		return room, truncated && validFrameID(b)
	}
	// Another frame at the right place makes up for a damaged id.
	return int(size), validFrameID(b) || plausibleFrame(b[id3HeaderSize+int(size):])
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

// removeUnsync reverses the unsynchronisation scheme.
func removeUnsync(b []byte) []byte {
	// Some writers set the flag without encoding the data. Encoded data never has 0xFF before a byte of 0xE0 or more.
	for i := 1; i < len(b); i++ {
		if b[i-1] == 0xFF && b[i] >= 0xE0 {
			return b
		}
	}
	return bytes.ReplaceAll(b, []byte{0xFF, 0x00}, []byte{0xFF})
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
