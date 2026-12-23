package main

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// Flags in the second flag byte of a frame header that add bytes in front of the frame data. With any other flag, the data cannot be compared.
const (
	frameFlagGroupV23   byte = 0x20 // adds 1 byte
	frameFlagGroupV24   byte = 0x40 // adds 1 byte
	frameFlagDataLength byte = 0x01 // adds 4 bytes, ID3v2.4 only
)

// addUSLT adds the lyrics to the frames of t as plain text, one line per entry. It removes the USLT frames that have the same language and no descriptor.
func (t *id3Tag) addUSLT(entries []LyricEntry, lang string) {
	var frames []byte
	for rest := t.frames; len(rest) > 0; {
		size := binary.BigEndian.Uint32(rest[4:])
		if t.version == 4 {
			size, _ = decodeSynchsafe(rest[4:])
		}
		end := id3HeaderSize + int(size)
		if !isPlainLyrics(rest[:end], t.version, lang) {
			frames = append(frames, rest[:end]...)
		}
		rest = rest[end:]
	}

	encoding := encodingUTF8
	if t.version == 3 {
		encoding = encodingUTF16BOM
	}
	t.frames = appendFrame(frames, t.version, []byte("USLT"), 0, 0, buildUSLT(entries, lang, encoding))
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

// isPlainLyrics reports whether frame is a USLT frame with the given language and an empty descriptor. It is false if the frame cannot be read.
func isPlainLyrics(frame []byte, version byte, lang string) bool {
	if !bytes.HasPrefix(frame, []byte("USLT")) {
		return false
	}
	format, data := frame[9], frame[id3HeaderSize:]
	group, dataLength := frameFlagGroupV24, frameFlagDataLength
	if version == 3 {
		group, dataLength = frameFlagGroupV23, 0
	}
	if format&^(group|dataLength) != 0 {
		return false
	}
	skip := 0
	if format&group != 0 {
		skip++
	}
	if format&dataLength != 0 {
		skip += 4
	}
	if len(data) < skip+4 {
		return false
	}
	data = data[skip:]

	encoding, descriptor := data[0], data[4:]
	if encoding > encodingUTF8 || !strings.EqualFold(string(data[1:4]), lang) {
		return false
	}
	if (encoding == encodingUTF16BOM || encoding == encodingUTF16BE) && bomByteOrder(descriptor) != nil {
		descriptor = descriptor[2:]
	}
	return bytes.HasPrefix(descriptor, getTextTerminator(encoding))
}
