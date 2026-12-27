package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	id3v2 "github.com/bogem/id3v2/v2"
)

const (
	testAudio = "\xff\xfb\x90\x00audio\x00\xff\x00\xff\xe0"
	testLRC   = "[00:01.00]Hello"

	// The payload is 17 bytes, so its size is the same in ID3v2.3 and ID3v2.4.
	testSYLTFrame = "SYLT\x00\x00\x00\x11\x00\x00" + "\x03eng\x02\x01\x00" + "Hello\x00\x00\x00\x03\xe8"

	// ID3v2.3 does not define UTF-8, so its text is UTF-16 with a BOM.
	testSYLTFrameV23 = "SYLT\x00\x00\x00\x1c\x00\x00" + "\x01eng\x02\x01\xff\xfe\x00\x00" + "\xff\xfeH\x00e\x00l\x00l\x00o\x00\x00\x00" + "\x00\x00\x03\xe8"
)

// makeTag builds a tag from raw frames. The size covers everything in body.
func makeTag(version, flags byte, body string) string {
	n := len(body)
	size := []byte{byte(n >> 21 & 0x7F), byte(n >> 14 & 0x7F), byte(n >> 7 & 0x7F), byte(n & 0x7F)}
	return "ID3" + string([]byte{version, 0, flags}) + string(size) + body
}

// writeTestInput creates song.mp3 and song.lrc and returns their paths.
func writeTestInput(t *testing.T, mp3 string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	mp3Path := filepath.Join(dir, "song.mp3")
	lrcPath := filepath.Join(dir, "song.lrc")
	if err := os.WriteFile(mp3Path, []byte(mp3), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lrcPath, []byte(testLRC), 0644); err != nil {
		t.Fatal(err)
	}
	return mp3Path, lrcPath
}

func TestProcessFiles_PreservesTag(t *testing.T) {
	const (
		title  = "TIT2\x00\x00\x00\x06\x00\x00\x03Title"
		artist = "TPE1\x00\x00\x00\x07\x00\x00\x03Artist"

		bigEndian        = "TIT2\x00\x00\x00\x07\x00\x00\x01\xfe\xff\x00H\x00i"
		bigEndianComment = "COMM\x00\x00\x00\x0c\x00\x00\x01eng\xfe\xff\x00\x00\xfe\xff\x4f\x60"
		bigEndianCover   = "APIC\x00\x00\x00\x18\x00\x00\x01image/png\x00\x03\xfe\xff\x00H\x00i\x00\x00\x89PNG"
	)
	cover := "\x03image/png\x00\x03\x00" + strings.Repeat("\x89PNG\xff\x00", 125) + "\x01\x02\x03" // 766 bytes
	text200 := "\x03" + strings.Repeat("a", 199)
	pad := strings.Repeat("\x00", 50)
	otherSYLT := strings.Replace(testSYLTFrame, "eng", "zho", 1)

	tests := []struct {
		name        string
		tag         string
		wantVersion byte
		wantFlags   byte
		wantFrames  string
	}{
		{"no tag", "", 4, 0, ""},
		{"empty tag", makeTag(3, 0, ""), 3, 0, ""},
		{"v2.3 with padding", makeTag(3, 0, title+artist+pad), 3, 0, title + artist},
		{"v2.4 with padding", makeTag(4, 0, title+artist+pad), 4, 0, title + artist},
		{"v2.3 plain sizes", makeTag(3, 0, "APIC\x00\x00\x02\xfe\x00\x00"+cover+artist), 3, 0,
			"APIC\x00\x00\x02\xfe\x00\x00" + cover + artist},
		{"v2.4 synchsafe size", makeTag(4, 0, "APIC\x00\x00\x05\x7e\x00\x00"+cover+artist), 4, 0,
			"APIC\x00\x00\x05\x7e\x00\x00" + cover + artist},
		{"v2.4 plain size that is also valid synchsafe", makeTag(4, 0, "TALB\x00\x00\x01\x00\x00\x00\x03"+strings.Repeat("b", 255)+artist+pad), 4, 0,
			"TALB\x00\x00\x02\x00\x00\x00\x03" + strings.Repeat("b", 255) + artist},
		{"v2.4 plain size with a high bit", makeTag(4, 0, "APIC\x00\x00\x02\xfe\x00\x00"+cover+"TALB\x00\x00\x00\xc8\x00\x00"+text200+artist), 4, 0,
			"APIC\x00\x00\x05\x7e\x00\x00" + cover + "TALB\x00\x00\x01\x48\x00\x00" + text200 + artist},
		{"v2.4 plain size in the last frame", makeTag(4, 0, artist+"TALB\x00\x00\x01\x00\x00\x00\x03"+strings.Repeat("b", 255)), 4, 0,
			artist + "TALB\x00\x00\x02\x00\x00\x00\x03" + strings.Repeat("b", 255)},
		{"v2.3 extended header", makeTag(3, 0x40, "\x00\x00\x00\x06\x00\x00\x00\x00\x00\x32"+title+artist+pad), 3, 0, title + artist},
		{"v2.3 extended header with CRC", makeTag(3, 0x40, "\x00\x00\x00\x0a\x80\x00\x00\x00\x00\x00\x12\x34\x56\x78"+title+artist), 3, 0, title + artist},
		{"v2.4 extended header", makeTag(4, 0x40, "\x00\x00\x00\x06\x01\x00"+title+artist), 4, 0, title + artist},
		{"v2.4 extended header with CRC", makeTag(4, 0x40, "\x00\x00\x00\x0c\x01\x20\x05\x01\x02\x03\x04\x05"+title+artist), 4, 0, title + artist},
		{"extended header flag without extended header", makeTag(3, 0x40, title+artist), 3, 0, title + artist},
		{"v2.3 unsynchronised", makeTag(3, 0x80, "PRIV\x00\x00\x00\x06\x00\x00o\x00\xff\x00\xe0\xff\x00\x00"+artist), 3, 0,
			"PRIV\x00\x00\x00\x06\x00\x00o\x00\xff\xe0\xff\x00" + artist},
		{"v2.4 unsynchronised with data length indicator", makeTag(4, 0x80, "PRIV\x00\x00\x00\x0c\x00\x03\x00\x00\x00\x06o\x00\xff\x00\xe0\xff\x00\x00"+artist), 4, 0,
			"PRIV\x00\x00\x00\x0a\x00\x01\x00\x00\x00\x06o\x00\xff\xe0\xff\x00" + artist},
		{"v2.4 unsynchronised by the tag flag only", makeTag(4, 0x80, "PRIV\x00\x00\x00\x08\x00\x00o\x00\xff\x00\xe0\xff\x00\x00"+artist), 4, 0,
			"PRIV\x00\x00\x00\x06\x00\x00o\x00\xff\xe0\xff\x00" + artist},
		{"v2.4 unsynchronised by the frame flag only", makeTag(4, 0, "PRIV\x00\x00\x00\x08\x00\x02o\x00\xff\x00\xe0\xff\x00\x00"+"PRIV\x00\x00\x00\x04\x00\x00o\x00\xff\x00"), 4, 0,
			"PRIV\x00\x00\x00\x06\x00\x00o\x00\xff\xe0\xff\x00" + "PRIV\x00\x00\x00\x04\x00\x00o\x00\xff\x00"},
		{"unsynchronisation flag on data that is not encoded", makeTag(4, 0x80, "PRIV\x00\x00\x00\x06\x00\x02o\x00\xff\xfb\xff\x00"+artist), 4, 0,
			"PRIV\x00\x00\x00\x06\x00\x00o\x00\xff\xfb\xff\x00" + artist},
		{"v2.3 wrong unsynchronisation flag", makeTag(3, 0x80, artist+bigEndian+pad), 3, 0, artist + bigEndian},
		{"v2.4 wrong unsynchronisation flag", makeTag(4, 0x80, bigEndian+artist+pad), 4, 0, bigEndian + artist},
		{"v2.4 wrong unsynchronisation flag of the frame", makeTag(4, 0, strings.Replace(bigEndian, "\x07\x00\x00", "\x07\x00\x02", 1)+artist), 4, 0, bigEndian + artist},
		{"wrong unsynchronisation flag, comment without descriptor", makeTag(4, 0x80, bigEndianComment+artist), 4, 0, bigEndianComment + artist},
		{"wrong unsynchronisation flag, cover with descriptor", makeTag(4, 0x80, bigEndianCover+artist), 4, 0, bigEndianCover + artist},
		{"wrong unsynchronisation flag, JPEG", makeTag(4, 0x80, "APIC\x00\x00\x00\x17\x00\x00\x03image/jpeg\x00\x03\x00\xff\xd8\xff\xdb\xff\x00\x34\xff\xd9"+artist), 4, 0,
			"APIC\x00\x00\x00\x17\x00\x00\x03image/jpeg\x00\x03\x00\xff\xd8\xff\xdb\xff\x00\x34\xff\xd9" + artist},
		{"unsynchronised big-endian title", makeTag(4, 0x80, "TIT2\x00\x00\x00\x08\x00\x00\x01\xfe\xff\x00\x00H\x00i"+artist), 4, 0, bigEndian + artist},
		{"unsynchronised big-endian title with more than one 0xFF", makeTag(4, 0x80, "TIT2\x00\x00\x00\x0b\x00\x00\x01\xfe\xff\x00\x00\xfcN\xff\x00\x00A"+"TIT3\x00\x00\x00\x09\x00\x00\x01\xfe\xff\x00\xf8\xff\x00\x00H"), 4, 0,
			"TIT2\x00\x00\x00\x09\x00\x00\x01\xfe\xff\x00\xfcN\xff\x00A" + "TIT3\x00\x00\x00\x07\x00\x00\x01\xfe\xff\xf8\xff\x00H"},
		{"unsynchronised by TagLib#", makeTag(4, 0x80, "TIT2\x00\x00\x00\x08\x00\x02\x01\xfe\xff\x00N\x00N\xba"+"PRIV\x00\x00\x00\x0a\x00\x02o\x00\xfe\xff\x00D\x00\xff\x00\xdb"), 4, 0,
			"TIT2\x00\x00\x00\x07\x00\x00\x01\xfe\xffN\x00N\xba" + "PRIV\x00\x00\x00\x08\x00\x00o\x00\xfe\xffD\x00\xff\xdb"},
		{"comment unsynchronised by TagLib#", makeTag(4, 0x80, "COMM\x00\x00\x00\x12\x00\x02\x01eng\xfe\xff\x00\x4f\x60\x00\x00\xfe\xff\x00\x4f\x60\x59\x7d"), 4, 0,
			"COMM\x00\x00\x00\x10\x00\x00\x01eng\xfe\xff\x4f\x60\x00\x00\xfe\xff\x4f\x60\x59\x7d"},
		{"v2.4 footer", makeTag(4, 0x10, title+artist) + "3DI\x04\x00\x10\x00\x00\x00\x21", 4, 0, title + artist},
		{"v2.4 footer flag without footer", makeTag(4, 0x10, title+artist), 4, 0, title + artist},
		{"duplicate comments", makeTag(4, 0, "COMM\x00\x00\x00\x08\x00\x00\x03eng\x00one"+"COMM\x00\x00\x00\x08\x00\x00\x03eng\x00two"), 4, 0,
			"COMM\x00\x00\x00\x08\x00\x00\x03eng\x00one" + "COMM\x00\x00\x00\x08\x00\x00\x03eng\x00two"},
		{"existing SYLT in another language", makeTag(4, 0, otherSYLT+title), 4, 0, otherSYLT + title},
		{"empty frames", makeTag(3, 0, title+"TENC\x00\x00\x00\x00\x00\x00"+artist+"TCOP\x00\x00\x00\x00\x00\x00"), 3, 0, title + artist},
		{"stray data after the padding", makeTag(3, 0, title+artist+pad+"junk"+pad), 3, 0, title + artist},
		{"v2.4 plain size before padding with stray data", makeTag(4, 0, "TALB\x00\x00\x01\x00\x00\x00\x03"+strings.Repeat("b", 255)+pad+"junk"), 4, 0,
			"TALB\x00\x00\x02\x00\x00\x00\x03" + strings.Repeat("b", 255)},
		{"only padding with stray data", makeTag(4, 0, pad+"junk"), 4, 0, ""},
		{"other flags", makeTag(4, 0x20, "TIT2\x00\x00\x00\x07\x40\x40\x80\x03Title"), 4, 0x20, "TIT2\x00\x00\x00\x07\x40\x40\x80\x03Title"},
		{"ID3v2.2 frame id", makeTag(3, 0, "TT2\x00\x00\x00\x00\x06\x00\x00\x03Title"+"TP1 \x00\x00\x00\x07\x00\x00\x03Artist"), 3, 0,
			"TT2\x00\x00\x00\x00\x06\x00\x00\x03Title" + "TP1 \x00\x00\x00\x07\x00\x00\x03Artist"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mp3Path, lrcPath := writeTestInput(t, tt.tag+testAudio)
			if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
				t.Fatalf("processFiles: %v", err)
			}
			outputPath := getOutputPath(mp3Path)
			got, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatal(err)
			}
			syltFrame := testSYLTFrame
			if tt.wantVersion == 3 {
				syltFrame = testSYLTFrameV23
			}
			want := makeTag(tt.wantVersion, tt.wantFlags, tt.wantFrames+syltFrame+strings.Repeat("\x00", 1024)) + testAudio
			if string(got) != want {
				t.Errorf("output differs\n got %q\nwant %q", got, want)
			}

			tag, err := id3v2.Open(outputPath, id3v2.Options{Parse: true})
			if err != nil {
				t.Fatalf("id3v2.Open: %v", err)
			}
			defer func() { _ = tag.Close() }()
			wantSYLT := 1 + strings.Count(tt.tag, "SYLT")
			if n := len(tag.GetFrames("SYLT")); n != wantSYLT {
				t.Errorf("the read path finds %d SYLT frames, want %d", n, wantSYLT)
			}
		})
	}
}

func TestProcessFiles_ReplacesSYLT(t *testing.T) {
	const title, artist = "TIT2\x00\x00\x00\x06\x00\x00\x03Title", "TPE1\x00\x00\x00\x07\x00\x00\x03Artist"
	// The data must be shorter than 128 bytes, so that its size is the same in ID3v2.3 and ID3v2.4.
	sylt := func(format byte, data string) string {
		return "SYLT\x00\x00\x00" + string([]byte{byte(len(data)), 0, format}) + data
	}
	tests := []struct {
		name     string
		version  byte
		frames   string
		replaced bool
	}{
		{"UTF-8", 4, testSYLTFrame, true},
		{"UTF-16 with BOM", 3, testSYLTFrameV23, true},
		{"UTF-16 descriptor without BOM", 3, sylt(0, "\x01eng\x02\x01\x00\x00\xff\xfeo\x00\x00\x00\x00\x00\x00\x01"), true},
		{"UTF-16BE", 4, sylt(0, "\x02eng\x02\x01\x00\x00\x00o\x00\x00\x00\x00\x00\x01"), true},
		{"ISO-8859-1", 3, sylt(0, "\x00eng\x02\x01\x00old\x00\x00\x00\x00\x01"), true},
		{"no text", 4, sylt(0, "\x03eng\x02\x01\x00"), true},
		{"uppercase language", 4, sylt(0, "\x03ENG\x02\x01\x00old\x00\x00\x00\x00\x01"), true},
		{"several", 4, testSYLTFrame + testSYLTFrame, true},
		{"other timestamp format", 4, sylt(0, "\x03eng\x01\x01\x00old\x00\x00\x00\x00\x01"), true},
		{"other content type", 4, sylt(0, "\x03eng\x02\x05\x00Am\x00\x00\x00\x00\x01"), true},
		{"v2.4 group and data length", 4, sylt(0x41, "\x80\x00\x00\x00\x0f\x03eng\x02\x01\x00old\x00\x00\x00\x00\x01"), true},
		{"v2.3 group", 3, sylt(0x20, "\x80\x00eng\x02\x01\x00old\x00\x00\x00\x00\x01"), true},

		{"other language", 4, sylt(0, "\x03zho\x02\x01\x00old\x00\x00\x00\x00\x01"), false},
		{"descriptor", 4, sylt(0, "\x03eng\x02\x01x\x00old\x00\x00\x00\x00\x01"), false},
		{"UTF-16 descriptor", 3, sylt(0, "\x01eng\x02\x01\xff\xfex\x00\x00\x00\xff\xfeo\x00\x00\x00\x00\x00\x00\x01"), false},
		{"plain lyrics", 4, "USLT\x00\x00\x00\x08\x00\x00\x03eng\x00old", false},
		{"compressed", 4, sylt(0x09, "\x00\x00\x00\x0f\x03eng\x02\x01\x00old"), false},
		{"encrypted", 3, sylt(0x40, "\x80\x03eng\x02\x01\x00old"), false},
		{"no descriptor", 4, sylt(0, "\x03eng\x02\x01"), false},
		{"too short", 4, sylt(0, "\x03eng\x02"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mp3Path, lrcPath := writeTestInput(t, makeTag(tt.version, 0, title+tt.frames+artist)+testAudio)
			if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
				t.Fatal(err)
			}
			want := title + tt.frames + artist
			if tt.replaced {
				want = title + artist
			}
			if tt.version == 3 {
				want += testSYLTFrameV23
			} else {
				want += testSYLTFrame
			}
			checkContent(t, getOutputPath(mp3Path), makeTag(tt.version, 0, want+strings.Repeat("\x00", id3PaddingBytes))+testAudio)
		})
	}
}

func TestWrite_WarnsAboutOtherContent(t *testing.T) {
	for contentType, want := range map[string]string{
		"\x01": "",
		"\x05": "Warning: a SYLT frame with other content than lyrics (type 0x05) is replaced, because a tag can only have one in language eng\n",
	} {
		mp3Path, lrcPath := writeTestInput(t, makeTag(4, 0, "SYLT\x00\x00\x00\x0e\x00\x00\x03eng\x02"+contentType+"\x00Am\x00\x00\x00\x00\x01")+testAudio)
		if _, stderr, code := runCLI(t, "--logging", "warning", "--lang", "eng", mp3Path, lrcPath); stderr != want || code != 0 {
			t.Errorf("content type %q: stderr = %q, exit code = %d, want %q", contentType, stderr, code, want)
		}
	}
}

func TestRead_UnreadableFrames(t *testing.T) {
	const (
		lyrics      = "[00:01.000]Hello\n"
		timeError   = "Error: skipped SYLT frame 1: unsupported timestamp format: 0x01\n"
		typeWarning = "Warning: skipped SYLT frame 2: unsupported content type: 0x05\n"
	)
	mpegTime := strings.Replace(testSYLTFrame, "eng\x02", "eng\x01", 1)
	chords := strings.Replace(testSYLTFrame, "eng\x02\x01", "eng\x02\x05", 1)
	tests := []struct {
		name       string
		frames     string
		wantStdout string
		wantStderr string
		wantCode   int
	}{
		{"none can be read", mpegTime + chords, "", timeError + typeWarning + "Error: the lyrics in %s cannot be read\n", 1},
		{"first cannot be read", mpegTime + testSYLTFrame, lyrics, timeError, 4},
		{"second is not lyrics", testSYLTFrame + chords, lyrics, typeWarning, 0},
		{"no lyrics", strings.Replace(chords, "eng", "zho", 1) + chords, "", strings.Replace(typeWarning, "2", "1", 1) + typeWarning + "Error: no lyrics found in %s\n", 3},
		{"all can be read", testSYLTFrame, lyrics, "", 0},
		{"no frame", "", "", "Error: no lyrics found in %s\n", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mp3Path, _ := writeTestInput(t, makeTag(4, 0, tt.frames)+testAudio)
			stdout, stderr, code := runCLI(t, mp3Path)
			wantStderr := strings.ReplaceAll(tt.wantStderr, "%s", mp3Path)
			if stdout != tt.wantStdout || stderr != wantStderr || code != tt.wantCode {
				t.Errorf("got %q, %q, %d\nwant %q, %q, %d", stdout, stderr, code, tt.wantStdout, wantStderr, tt.wantCode)
			}
		})
	}
}

func TestRead_RareTags(t *testing.T) {
	const (
		title     = "TIT2\x00\x00\x00\x06\x00\x00\x03Title"
		pad       = "\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
		lyrics    = "[00:01.000]Hello\n"
		twoLyrics = "[00:00.255]One\n[00:01.000]Two\n"

		unsyncV23 = "SYLT\x00\x00\x00\x1c\x00\x00" + "\x01eng\x02\x01\xff\x00\xfe\x00\x00" + "\xff\x00\xfeH\x00e\x00l\x00l\x00o\x00\x00\x00" + "\x00\x00\x03\xe8"
		unsync    = "\x03eng\x02\x01\x00" + "One\x00\x00\x00\x00\xff\x00" + "Two\x00\x00\x00\x03\xe8"
		unsyncV24 = "SYLT\x00\x00\x00\x18\x00\x02" + unsync
		unsyncDLI = "SYLT\x00\x00\x00\x1c\x00\x03" + "\x00\x00\x00\x17" + unsync
		grouped   = "SYLT\x00\x00\x00\x12\x00\x40" + "\x80" + "\x03eng\x02\x01\x00" + "Hello\x00\x00\x00\x03\xe8"
	)
	// 200 bytes, with the plain size 0xc8 that some iTunes versions write.
	plainSize := "SYLT\x00\x00\x00\xc8\x00\x00" + "\x03eng\x02\x01\x00" + strings.Repeat("a", 188) + "\x00\x00\x00\x03\xe8"
	wrongFlags := strings.Replace(testSYLTFrame, "\x11\x00\x00", "\x11\x00\x40", 1)
	cut := func(mp3 string, n int) string { return mp3[:len(mp3)-n] }
	longPad := strings.Repeat("\x00", id3PaddingBytes)
	longLyrics := "SYLT\x00\x00\x01\x48\x00\x00" + "\x03eng\x02\x01\x00" + strings.Repeat("a", 188) + "\x00\x00\x00\x03\xe8"
	longWant := "[00:01.000]" + strings.Repeat("a", 188) + "\n"
	invalidID := "tit2" + title[4:]
	tooLarge := strings.Replace(testSYLTFrame, "\x11", "\x21", 1) + "TPE1\x00\x00\x00\x0c\x00\x00\x03Some Artist"
	// The data is not encoded, although the flag says so.
	bigEndian := "\x01eng\x02\x01\xfe\xff\x00\x00" + "\xfe\xff\x00O\x00n\x00e\x00\x00" + "\x00\x00\x03\xe8" + "\xfe\xff\x00T\x00w\x00o\x00\x00" + "\x00\x00\x07\xd0"
	bigEndianWant := "[00:01.000]One\n[00:02.000]Two\n"
	falseFlag := func(format string) string { return "SYLT\x00\x00\x00\x26\x00" + format + bigEndian }

	tests := []struct {
		name    string
		mp3     string
		want    string
		damaged bool
	}{
		{"v2.3 unsynchronised", makeTag(3, tagFlagUnsync, title+unsyncV23+pad), lyrics, false},
		{"v2.4 unsynchronised", makeTag(4, tagFlagUnsync, title+unsyncV24+pad), twoLyrics, false},
		{"v2.4 unsynchronised with data length", makeTag(4, tagFlagUnsync, title+unsyncDLI+pad), twoLyrics, false},
		{"v2.4 plain sizes", makeTag(4, 0, plainSize+title+pad), longWant, false},
		{"v2.4 plain size at the end", makeTag(4, 0, title+plainSize+longPad), longWant, false},
		{"v2.3 false unsynchronisation flag", makeTag(3, tagFlagUnsync, falseFlag("\x00")+longPad), bigEndianWant, false},
		{"v2.4 false unsynchronisation flag", makeTag(4, tagFlagUnsync, falseFlag("\x00")+longPad), bigEndianWant, false},
		{"v2.4 false unsynchronisation flag of the frame", makeTag(4, 0, falseFlag("\x02")+longPad), bigEndianWant, false},
		{"v2.3 extended header", makeTag(3, tagFlagExtended, "\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00"+testSYLTFrameV23+pad), lyrics, false},
		{"v2.4 extended header", makeTag(4, tagFlagExtended, "\x00\x00\x00\x06\x01\x00"+testSYLTFrame+pad), lyrics, false},
		{"empty frame", makeTag(4, 0, "TXXX\x00\x00\x00\x00\x00\x00"+testSYLTFrame+pad), lyrics, false},
		{"group byte", makeTag(4, 0, grouped+pad), lyrics, false},
		{"group flag without the byte", makeTag(4, 0, wrongFlags+pad), lyrics, false},
		{"v2.3 padding shorter than a frame header", makeTag(3, 0, testSYLTFrameV23+"\x00\x00\x00"), lyrics, false},

		{"unknown tag flag", makeTag(4, 0x08, testSYLTFrame+pad), lyrics, true},
		{"invalid data after the lyrics", makeTag(4, 0, testSYLTFrame+"?!ab\x00\x00\x00\x05\x00\x00hello"+pad), lyrics, true},
		{"frame after the lyrics is too long", makeTag(4, 0, testSYLTFrame+"TPE1\x00\x00\x7f\x7f\x00\x00abc"+pad), lyrics, true},
		{"frame before the lyrics has an invalid id", makeTag(4, 0, invalidID+testSYLTFrame+title), lyrics, true},
		{"two frames before the lyrics have an invalid id", makeTag(4, 0, invalidID+invalidID+testSYLTFrame+pad), lyrics, true},
		{"frame with an invalid id after long lyrics", makeTag(4, 0, longLyrics+invalidID+longPad), longWant, true},
		{"size of the lyrics is too large", makeTag(4, 0, tooLarge+longPad), lyrics + "[00:03.072]TPE1\n", true},
		{"few bytes after the lyrics", makeTag(4, 0, testSYLTFrame+"junk"), lyrics, true},
		{"cut off after the lyrics", cut(makeTag(4, 0, testSYLTFrame+title), 3), lyrics, true},
		{"cut off in the lyrics", cut(makeTag(4, 0, "SYLT\x00\x00\x00\x1b\x00\x00"+"\x03eng\x02\x01\x00"+"Hello\x00\x00\x00\x03\xe8"+"Missing\x00\x00\x00"), 1), lyrics, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mp3 := tt.mp3
			if !strings.HasPrefix(tt.name, "cut off") {
				mp3 += testAudio
			}
			mp3Path, lrcPath := writeTestInput(t, mp3)
			wantCode := 0
			if tt.damaged {
				wantCode = exitIncomplete
			}
			stdout, stderr, code := runCLI(t, mp3Path)
			if stdout != tt.want || code != wantCode {
				t.Errorf("stdout = %q, exit code = %d, want %q and %d (stderr: %q)", stdout, code, tt.want, wantCode, stderr)
			}
			if got := strings.HasPrefix(stderr, "Error: the ID3 tag is damaged"); got != tt.damaged || !tt.damaged && stderr != "" {
				t.Errorf("stderr = %q, want an error: %v", stderr, tt.damaged)
			}
			// Writing must not start from a damaged tag.
			if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); (err != nil) != tt.damaged {
				t.Errorf("processFiles: error = %v, want an error: %v", err, tt.damaged)
			}
		})
	}
}

func TestRead_AfterMalformedFrame(t *testing.T) {
	for _, frame := range []string{
		"COMM\x00\x00\x00\x04\x00\x00\x03eng",
		"USLT\x00\x00\x00\x04\x00\x00\x03eng",
		"TXXX\x00\x00\x00\x04\x00\x00\x03abc",
		"UFID\x00\x00\x00\x03\x00\x00abc",
		"APIC\x00\x00\x00\x0a\x00\x00\x03image/png",
	} {
		t.Run(frame[:4], func(t *testing.T) {
			mp3Path, lrcPath := writeTestInput(t, makeTag(4, 0, frame)+testAudio)
			if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
				t.Fatalf("processFiles: %v", err)
			}
			if lrc, err := readLRC(getOutputPath(mp3Path), "", nil); err != nil || lrc != "[00:01.000]Hello\n" {
				t.Errorf("readLRC: %q, %v", lrc, err)
			}
		})
	}
}

func TestProcessFiles_SYLTEncoding(t *testing.T) {
	const (
		lrc         = "[00:01.00]Café\n[00:02.00]你好\n[00:03.00]🎵"
		utf8Payload = "\x03eng\x02\x01\x00" +
			"Café\x00\x00\x00\x03\xe8" + "\n你好\x00\x00\x00\x07\xd0" + "\n🎵\x00\x00\x00\x0b\xb8"
		utf16Payload = "\x01eng\x02\x01\xff\xfe\x00\x00" +
			"\xff\xfeC\x00a\x00f\x00\xe9\x00\x00\x00" + "\x00\x00\x03\xe8" +
			"\xff\xfe\n\x00\x60\x4f\x7d\x59\x00\x00" + "\x00\x00\x07\xd0" +
			"\xff\xfe\n\x00\x3c\xd8\xb5\xdf\x00\x00" + "\x00\x00\x0b\xb8"
	)

	tests := []struct {
		name        string
		tag         string
		wantVersion byte
		wantPayload string
	}{
		{"v2.3", makeTag(3, 0, ""), 3, utf16Payload},
		{"v2.4", makeTag(4, 0, ""), 4, utf8Payload},
		{"no tag", "", 4, utf8Payload},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mp3Path, lrcPath := writeTestInput(t, tt.tag+testAudio)
			if err := os.WriteFile(lrcPath, []byte(lrc), 0644); err != nil {
				t.Fatal(err)
			}
			if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
				t.Fatalf("processFiles: %v", err)
			}
			output, err := os.ReadFile(getOutputPath(mp3Path))
			if err != nil {
				t.Fatal(err)
			}
			tag, _, err := parseTag(bytes.NewReader(output))
			if err != nil {
				t.Fatalf("parseTag: %v", err)
			}
			payload := tag.frames[id3HeaderSize:]
			if tag.version != tt.wantVersion || string(payload) != tt.wantPayload {
				t.Errorf("got version %d, payload %q\nwant version %d, payload %q", tag.version, payload, tt.wantVersion, tt.wantPayload)
			}

			entries, lang, err := parseSYLTFrame(payload)
			if err != nil || lang != "eng" || len(entries) != 3 {
				t.Fatalf("parseSYLTFrame = %+v, %q, %v", entries, lang, err)
			}
			if entries[0] != (LyricEntry{"Café", 1000}) || entries[1] != (LyricEntry{"\n你好", 2000}) {
				t.Errorf("read back %+v", entries[:2])
			}
		})
	}
}

func TestProcessFiles_RejectsBadTag(t *testing.T) {
	const title = "TIT2\x00\x00\x00\x06\x00\x00\x03Title"

	tests := []struct {
		name    string
		mp3     string
		wantErr string
	}{
		{"v2.2", makeTag(2, 0, "TT2\x00\x00\x06\x00Title"), "unsupported version of ID3 tag"},
		{"v2.5", makeTag(5, 0, title), "unsupported version of ID3 tag"},
		{"truncated header", "ID3\x04\x00", "truncated"},
		{"truncated tag", makeTag(4, 0, title+title)[:30], "truncated"},
		{"huge size in a small file", "ID3\x04\x00\x00\x7f\x7f\x7f\x7f" + title, "truncated"},
		{"tag size is not synchsafe", "ID3\x04\x00\x00\x00\x00\x00\x90" + title, "invalid ID3 tag size"},
		{"unknown tag flag", makeTag(3, 0x10, title), "unknown ID3 tag flags"},
		{"v2.3 frame larger than tag", makeTag(3, 0, title+"TPE1\x00\x00\x00\x50\x00\x00\x03A"), "invalid ID3 frame"},
		{"v2.4 frame larger than tag", makeTag(4, 0, title+"TPE1\x00\x00\x00\x50\x00\x00\x03A"), "invalid ID3 frame"},
		{"invalid frame id", makeTag(4, 0, title+"tpe1\x00\x00\x00\x02\x00\x00\x03A"), "invalid ID3 frame"},
		{"truncated frame header", makeTag(4, 0, title+"TPE1\x00\x00"), "invalid ID3 frame"},
		{"frame after padding", makeTag(4, 0, title+strings.Repeat("\x00", 20)+title), "invalid ID3 frame"},
		{"stray data without padding", makeTag(4, 0, title+"\x00\x00junk"+strings.Repeat("\x00", 20)), "invalid ID3 frame"},
		{"stray data between v2.3 frames with the unsynchronisation flag", makeTag(3, 0x80, title+title+strings.Repeat("junk", 3)+title), "invalid ID3 frame"},
		{"v2.3 extended header larger than tag", makeTag(3, 0x40, "\x00\x00\x01\x00\x00\x00"+title), "invalid ID3 extended header size"},
		{"v2.4 extended header size is not synchsafe", makeTag(4, 0x40, "\x00\x00\x00\x86\x01\x00"+title), "invalid ID3 extended header size"},
		{"truncated extended header", makeTag(4, 0x40, "\x00\x00"), "extended header is truncated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mp3Path, lrcPath := writeTestInput(t, tt.mp3)
			outputPath := getOutputPath(mp3Path)
			if err := os.WriteFile(outputPath, []byte("keep"), 0644); err != nil {
				t.Fatal(err)
			}
			err := processFiles(mp3Path, lrcPath, options{lang: "eng"})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
			if got, err := os.ReadFile(outputPath); err != nil || string(got) != "keep" {
				t.Errorf("existing output file was changed: %q, %v", got, err)
			}
		})
	}
}

func TestProcessFiles_NamedPipe(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, "")
	if err := os.Remove(mp3Path); err != nil {
		t.Fatal(err)
	}
	makePipe(t, mp3Path)
	frame := "TIT2\x00\x00\x00\x06\x00\x00\x03Title"
	audio := strings.Repeat(testAudio, 20000)
	written := make(chan error, 1)
	go func() { written <- os.WriteFile(mp3Path, []byte(makeTag(4, 0, frame)+audio), 0644) }()

	if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
		t.Fatalf("processFiles: %v", err)
	}
	if err := <-written; err != nil {
		t.Fatalf("writing to the pipe: %v", err)
	}
	got, err := os.ReadFile(getOutputPath(mp3Path))
	if err != nil {
		t.Fatal(err)
	}
	want := makeTag(4, 0, frame+testSYLTFrame+strings.Repeat("\x00", 1024)) + audio
	if string(got) != want {
		t.Errorf("output differs: got %d bytes, want %d", len(got), len(want))
	}
}

func FuzzParseTag(f *testing.F) {
	const title = "TIT2\x00\x00\x00\x06\x00\x00\x03Title"
	f.Add([]byte(makeTag(3, 0xC0, "\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00"+title) + testAudio))
	f.Add([]byte(makeTag(4, 0xD0, "\x00\x00\x00\x06\x01\x00"+title) + "3DI\x04\x00\x10\x00\x00\x00\x16" + testAudio))
	f.Add([]byte(makeTag(4, 0, "tit2"+title[4:]+"junk")))
	f.Add([]byte(makeTag(4, 0x80, "COMM\x00\x00\x00\x11\x00\x00\x01eng\xfe\xff\x00\x4e\x00\x00\xfe\xff\x00\x4e\xff\x00\x00"+testSYLTFrame+title)))
	f.Add([]byte(makeTag(4, 0, "TALB\x00\x00\x00\xc8\x00\x02"+strings.Repeat("\xff\x00", 100)+title)))

	f.Fuzz(func(t *testing.T, data []byte) {
		tag, audio, err := parseTag(bytes.NewReader(data))
		if err != nil {
			tag.removeLyrics("SYLT", "eng") // panics if the frames of a damaged tag are not whole
			return
		}
		newTag, err := tag.withSYLT([]byte("payload"))
		if err != nil {
			t.Fatal(err)
		}
		rest, err := io.ReadAll(audio)
		if err != nil || !bytes.HasSuffix(data, rest) {
			t.Fatalf("audio is not the end of the input: %q, %v", rest, err)
		}
		again, _, err := parseTag(bytes.NewReader(newTag))
		if err != nil {
			t.Fatalf("cannot parse the new tag: %v", err)
		}
		if want := string(tag.frames) + "SYLT\x00\x00\x00\x07\x00\x00payload"; string(again.frames) != want {
			t.Fatalf("frames changed in the second run\n got %q\nwant %q", again.frames, want)
		}
	})
}

// On 32-bit systems, these sizes do not fit into an int.
func TestParseTag_HugeFrameSize(t *testing.T) {
	for _, size := range []string{"\xff\xff\xff\xf6", "\xff\xff\xff\x00", "\x80\x00\x00\x00", "\x7f\xff\xff\xff"} {
		for _, version := range []byte{3, 4} {
			body := testSYLTFrame + "tit2" + size + "\x00\x00" + strings.Repeat("a", 30) + testSYLTFrame
			if tag, _, err := parseTag(strings.NewReader(makeTag(version, 0, body))); err == nil || len(tag.frames) == 0 {
				t.Errorf("ID3v2.%d, size %q: error = %v, %d bytes of frames, want an error and the readable frames", version, size, err, len(tag.frames))
			}
		}
	}
}

// Reading shows an invalid language as "und", so writing "und" must replace it.
func TestWrite_ReplacesInvalidLanguage(t *testing.T) {
	const title = "TIT2\x00\x00\x00\x06\x00\x00\x03Title"
	for _, invalid := range []string{"\x00\x00\x00", "e1g"} {
		old := strings.Replace(testSYLTFrame, "eng", invalid, 1) + "USLT\x00\x00\x00\x08\x00\x00\x03" + invalid + "\x00old"
		mp3Path, lrcPath := writeTestInput(t, makeTag(4, 0, old+title)+testAudio)
		if err := processFiles(mp3Path, lrcPath, options{lang: "und", plainText: true}); err != nil {
			t.Fatal(err)
		}
		want := title + "USLT\x00\x00\x00\x0a\x00\x00\x03und\x00Hello" + strings.Replace(testSYLTFrame, "eng", "und", 1)
		checkContent(t, getOutputPath(mp3Path), makeTag(4, 0, want+strings.Repeat("\x00", id3PaddingBytes))+testAudio)
	}
}
