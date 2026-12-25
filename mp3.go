package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// audioProbeSize is how much audio go-sylt reads to recognize a file.
const audioProbeSize = 64 << 10

// otherFormats are the signatures of formats that are easy to mistake for MP3, because they can have an ID3 tag or a wrong extension.
var otherFormats = []struct {
	offset          int
	signature, name string
}{
	{0, "RIFF", "WAV (RIFF)"},
	{0, "fLaC", "FLAC"},
	{0, "OggS", "Ogg"},
	{4, "ftyp", "MP4/M4A"},
	{0, "FORM", "AIFF"},
	{0, "\x30\x26\xb2\x75", "WMA"},
	{0, "\x1a\x45\xdf\xa3", "Matroska"},
	{0, "ADIF", "AAC"},
	{0, "\xff\xf0", "AAC"}, // compared with a mask
	{0, "\xff\xf8", "AAC"},
}

// checkAudio returns an error for other formats than MP3, but accepts unknown audio after a tag, because MP3 data can start with anything.
func checkAudio(path string, tag id3Tag, audio *bufio.Reader) error {
	head, err := audio.Peek(audioProbeSize)
	if err != nil && err != io.EOF {
		return fmt.Errorf("failed to read MP3 file: %w", err)
	}
	for _, format := range otherFormats {
		if len(head) < format.offset+len(format.signature) {
			continue
		}
		start := bytes.Clone(head[format.offset : format.offset+len(format.signature)])
		if format.name == "AAC" && start[0] == 0xFF {
			start[1] &= 0xFE // the last bit says whether there is a checksum
		}
		if string(start) == format.signature {
			return fmt.Errorf("not an MP3 file: %s (detected format: %s)", path, format.name)
		}
	}
	if !tag.exists && !hasMP3Frame(head) {
		return fmt.Errorf("not an MP3 file: %s", path)
	}
	return nil
}

// checkMP3 returns an error if the file at path is not an MP3 file. One with a damaged tag is accepted if the audio can be found.
func checkMP3(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	r := bufio.NewReaderSize(f, audioProbeSize)
	header, _ := r.Peek(id3HeaderSize) // a short file has no tag
	size, tagErr := tagSize(header)
	_, _ = r.Discard(size) // a damaged tag can be longer than the file
	err = checkAudio(path, id3Tag{exists: size > 0}, r)
	if err != nil && tagErr != nil {
		return tagErr // the audio can be behind the part that was searched
	}
	return err
}

var errTagSize = errors.New("invalid ID3 tag size")

// tagSize returns the size of the whole tag, or 0 if the header is not that of an ID3v2 tag, such as in a text that starts with "ID3".
func tagSize(header []byte) (size int, err error) {
	if len(header) < id3HeaderSize || !bytes.HasPrefix(header, []byte("ID3")) || header[3] < 2 || header[3] > 4 {
		return 0, nil
	}
	body, ok := decodeSynchsafe(header[6:])
	if !ok {
		return 0, errTagSize
	}
	size = id3HeaderSize + int(body)
	if header[3] == 4 && header[5]&tagFlagFooter != 0 {
		size += id3HeaderSize
	}
	return size, nil
}

// hasMP3Frame reports whether data contains two MP3 frames in a row, or starts with one frame and ends before the next.
func hasMP3Frame(data []byte) bool {
	for i := range data {
		size := mp3FrameSize(data[i:])
		if size == 0 {
			continue
		}
		next := i + size
		if next+4 <= len(data) && mp3FrameSize(data[next:]) > 0 || i == 0 && next+4 > len(data) {
			return true
		}
	}
	return false
}

// kilobits per second for MPEG 1 and for MPEG 2 and 2.5, both Layer III
var mp3Bitrates = [2][16]int{
	{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0},
	{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},
}

// mp3FrameSize returns the size of the MP3 frame at the start of data, or 0 if there is none.
func mp3FrameSize(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1]&0xE0 != 0xE0 {
		return 0
	}
	version, layer, sampleRate := data[1]>>3&3, data[1]>>1&3, int(data[2]>>2&3)
	if version == 1 || layer != 1 || sampleRate == 3 { // 1 is Layer III, the others are reserved
		return 0
	}
	rate := [3]int{44100, 48000, 32000}[sampleRate]
	samples, bitrates := 144, mp3Bitrates[0]
	if version != 3 { // MPEG 2 has half the sample rate, and MPEG 2.5 a quarter
		samples, bitrates = 72, mp3Bitrates[1]
		rate /= 2
		if version == 0 {
			rate /= 2
		}
	}
	bitrate := bitrates[data[2]>>4]
	if bitrate == 0 {
		return 0
	}
	return samples*bitrate*1000/rate + int(data[2]>>1&1)
}
