package main

import (
	"errors"
	"fmt"
)

// frameData returns the content of a frame without the header and without the bytes that the format flags add in front. The frame must come from id3Tag.frames.
func frameData(frame []byte, version byte) ([]byte, error) {
	return withoutExtra(frame[9], frame[id3HeaderSize:], version)
}

// withoutExtra is frameData for the format flags and the data after the header.
func withoutExtra(format byte, data []byte, version byte) ([]byte, error) {
	// Bits of the second flag byte. A data length indicator exists only in ID3v2.4.
	var compressed, encrypted, group, dataLength byte = 0x08, 0x04, 0x40, frameFlagDataLength
	if version == 3 {
		compressed, encrypted, group, dataLength = 0x80, 0x40, 0x20, 0
	}

	switch {
	case format&compressed != 0:
		return nil, errors.New("the frame is compressed")
	case format&encrypted != 0:
		return nil, errors.New("the frame is encrypted")
	case format&^(group|dataLength) != 0:
		return nil, fmt.Errorf("unknown frame flags: 0x%02x", format)
	}

	skip := 0
	if format&group != 0 {
		skip++
	}
	if format&dataLength != 0 {
		skip += 4
	}
	if len(data) < skip {
		return nil, errors.New("the frame is too short")
	}
	return data[skip:], nil
}
