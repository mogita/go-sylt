package main

import (
	"fmt"
	"io"
	"os"
)

// checkMP3Input returns an error if the file starts with the signature of
// another audio format. Everything else passes, because a valid MP3 file does
// not need an ID3 tag or a frame header at offset 0.
func checkMP3Input(path string) error {
	// Reading a pipe here would take away bytes that the later copy needs.
	if info, err := os.Stat(path); err == nil && info.Mode()&os.ModeNamedPipe != 0 {
		return nil
	}

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open MP3 file: %v", err)
	}
	defer func() { _ = f.Close() }()

	head := make([]byte, 8)
	n, err := io.ReadFull(f, head)
	// On macOS, everyone who opens /dev/stdin shares one position in the file, so the next reader must find it unchanged.
	_, _ = f.Seek(int64(-n), io.SeekCurrent)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return fmt.Errorf("failed to read MP3 file: %v", err)
	}

	var format string
	switch {
	case string(head[:4]) == "RIFF":
		format = "WAV (RIFF)"
	case string(head[:4]) == "fLaC":
		format = "FLAC"
	case string(head[:4]) == "OggS":
		format = "Ogg"
	case string(head[4:]) == "ftyp":
		format = "MP4/M4A"
	default:
		return nil
	}
	return fmt.Errorf("not an MP3 file: %s (detected format: %s)", path, format)
}
