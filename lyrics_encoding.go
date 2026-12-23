package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// decodeLyrics converts the raw bytes of a lyrics file to a UTF-8 string.
// The input must be UTF-8, or UTF-16 with a BOM.
func decodeLyrics(data []byte) (string, error) {
	var text string
	var err error
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		text, err = decodeUTF16Lyrics(data[2:], binary.LittleEndian)
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		text, err = decodeUTF16Lyrics(data[2:], binary.BigEndian)
	case utf8.Valid(data):
		text = string(data)
	default:
		err = errors.New("not valid UTF-8, please convert the file to UTF-8")
	}
	if err != nil {
		return "", err
	}
	// A SYLT frame uses NUL to end each text, so a NUL in the lyrics would corrupt it.
	if strings.ContainsRune(text, 0) {
		return "", errors.New("contains NUL characters, please convert the file to UTF-8 text")
	}
	return text, nil
}

func decodeUTF16Lyrics(data []byte, order binary.ByteOrder) (string, error) {
	if len(data)%2 != 0 {
		return "", errors.New("not valid UTF-16: odd number of bytes")
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[2*i:])
	}

	runes := utf16.Decode(units)
	// Decode silently replaces unpaired surrogates with U+FFFD, so compare a round trip to detect them.
	if !slices.Equal(utf16.Encode(runes), units) {
		return "", errors.New("not valid UTF-16: unpaired surrogate")
	}
	return string(runes), nil
}
