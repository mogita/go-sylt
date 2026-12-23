package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	id3v2 "github.com/bogem/id3v2/v2"
)

// encodeUTF16 returns s as UTF-16 bytes with a leading BOM.
func encodeUTF16(order binary.AppendByteOrder, s string) []byte {
	var data []byte
	for _, unit := range utf16.Encode([]rune("\uFEFF" + s)) {
		data = order.AppendUint16(data, unit)
	}
	return data
}

func TestDecodeLyrics(t *testing.T) {
	const text = "[00:01.00]Hi 你好 😀\n"

	tests := []struct {
		name    string
		data    []byte
		want    string
		wantErr string
	}{
		{name: "UTF-8", data: []byte(text), want: text},
		{name: "UTF-8 BOM is kept", data: []byte("\uFEFF" + text), want: "\uFEFF" + text},
		{name: "empty", data: nil, want: ""},
		{name: "UTF-16LE", data: encodeUTF16(binary.LittleEndian, text), want: text},
		{name: "UTF-16BE", data: encodeUTF16(binary.BigEndian, text), want: text},
		{name: "UTF-16 with a literal U+FFFD", data: encodeUTF16(binary.LittleEndian, "a\uFFFD"), want: "a\uFFFD"},
		{name: "UTF-16 BOM only", data: []byte{0xFF, 0xFE}, want: ""},
		{name: "GBK", data: []byte("[00:01.00]\xc4\xe3\xba\xc3\n"), wantErr: "not valid UTF-8"},
		{name: "Latin-1", data: []byte("[00:01.00]caf\xe9\n"), wantErr: "not valid UTF-8"},
		{name: "UTF-16LE odd length", data: []byte{0xFF, 0xFE, 'a', 0x00, 'b'}, wantErr: "odd number of bytes"},
		{name: "UTF-16BE odd length", data: []byte{0xFE, 0xFF, 0x00, 'a', 0x00}, wantErr: "odd number of bytes"},
		{name: "high surrogate at the end", data: []byte{0xFF, 0xFE, 0x3D, 0xD8}, wantErr: "unpaired surrogate"},
		{name: "high surrogate before a letter", data: []byte{0xFE, 0xFF, 0xD8, 0x3D, 0x00, 'a'}, wantErr: "unpaired surrogate"},
		{name: "NUL in UTF-8", data: []byte("[00:01.00]Hel\x00lo\n"), wantErr: "contains NUL characters"},
		{name: "NUL at the end of UTF-16LE", data: encodeUTF16(binary.LittleEndian, "[00:50.00]End\x00"), wantErr: "contains NUL characters"},
		{name: "NUL at the end of UTF-16BE", data: encodeUTF16(binary.BigEndian, "[00:50.00]End\x00"), wantErr: "contains NUL characters"},
		{name: "UTF-16LE without BOM", data: encodeUTF16(binary.LittleEndian, "[00:01.00]Hi")[2:], wantErr: "contains NUL characters"},
		{name: "low surrogate first", data: []byte{0xFE, 0xFF, 0xDE, 0x00, 0xD8, 0x3D}, wantErr: "unpaired surrogate"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeLyrics(tt.data)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("decodeLyrics() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("decodeLyrics() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("decodeLyrics() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestProcessFiles_UTF16Lyrics(t *testing.T) {
	tests := []struct {
		name  string
		file  string
		order binary.AppendByteOrder
		text  string
	}{
		{"LRC", "song.lrc", binary.LittleEndian, "[00:01.00]你好 😀\n"},
		{"SRT", "song.srt", binary.BigEndian, "1\n00:00:01,000 --> 00:00:02,000\n你好 😀\n"},
		{"VTT", "song.vtt", binary.LittleEndian, "WEBVTT\n\n00:01.000 --> 00:02.000\n你好 😀\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tempDir := t.TempDir()
			mp3Path := filepath.Join(tempDir, "song.mp3")
			writeMinimalMP3(t, mp3Path)
			lyricsPath := filepath.Join(tempDir, tt.file)
			if err := os.WriteFile(lyricsPath, encodeUTF16(tt.order, tt.text), 0644); err != nil {
				t.Fatalf("failed to write lyrics: %v", err)
			}

			if err := processFiles(mp3Path, lyricsPath, options{lang: "zho"}); err != nil {
				t.Fatalf("processFiles failed: %v", err)
			}

			tag, err := id3v2.Open(getOutputPath(mp3Path), id3v2.Options{Parse: true})
			if err != nil {
				t.Fatalf("failed to open output: %v", err)
			}
			defer func() { _ = tag.Close() }()
			frame, ok := tag.GetLastFrame("SYLT").(id3v2.UnknownFrame)
			if !ok {
				t.Fatal("output has no SYLT frame")
			}
			entries, _, err := parseSYLTFrame(frame.Body)
			if err != nil {
				t.Fatalf("parseSYLTFrame failed: %v", err)
			}
			if want := []LyricEntry{{Text: "你好 😀", Ms: 1000}}; !reflect.DeepEqual(entries, want) {
				t.Errorf("entries = %+v, want %+v", entries, want)
			}
		})
	}
}

func TestProcessFiles_BadEncodingLeavesOutputAlone(t *testing.T) {
	tempDir := t.TempDir()
	mp3Path := filepath.Join(tempDir, "song.mp3")
	writeMinimalMP3(t, mp3Path)
	lyricsPath := filepath.Join(tempDir, "song.lrc")
	if err := os.WriteFile(lyricsPath, []byte("[00:01.00]\xc4\xe3\xba\xc3\n"), 0644); err != nil {
		t.Fatalf("failed to write lyrics: %v", err)
	}
	outputPath := getOutputPath(mp3Path)

	err := processFiles(mp3Path, lyricsPath, options{lang: "zho"})
	if err == nil || !strings.Contains(err.Error(), "not valid UTF-8") {
		t.Errorf("processFiles() error = %v, want it to contain %q", err, "not valid UTF-8")
	}
	if _, err := os.Stat(outputPath); !os.IsNotExist(err) {
		t.Errorf("output file was created, stat error = %v", err)
	}

	existing := []byte("existing output")
	if err := os.WriteFile(outputPath, existing, 0644); err != nil {
		t.Fatalf("failed to write existing output: %v", err)
	}
	if err := processFiles(mp3Path, lyricsPath, options{lang: "zho"}); err == nil {
		t.Error("processFiles() succeeded with an existing output file, want an error")
	}
	got, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read existing output: %v", err)
	}
	if !bytes.Equal(got, existing) {
		t.Errorf("existing output file was changed to %q", got)
	}
}
