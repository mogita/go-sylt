package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

const (
	usltTitle  = "TIT2\x00\x00\x00\x06\x00\x00\x03Title"
	usltArtist = "TPE1\x00\x00\x00\x07\x00\x00\x03Artist"

	// The plain text of testLRC. The sizes are the same in ID3v2.3 and ID3v2.4.
	usltFrame    = "USLT\x00\x00\x00\x0a\x00\x00" + "\x03eng\x00" + "Hello"
	usltFrameV23 = "USLT\x00\x00\x00\x14\x00\x00" + "\x01eng\xff\xfe\x00\x00" + "\xff\xfeH\x00e\x00l\x00l\x00o\x00"
)

// usltRaw builds a USLT frame. Its data must be shorter than 128 bytes.
func usltRaw(format byte, data string) string {
	return "USLT\x00\x00\x00" + string([]byte{byte(len(data)), 0, format}) + data
}

// usltProcess adds the lyrics to mp3 and returns the output file.
func usltProcess(t *testing.T, mp3, lrc string, opts options) string {
	t.Helper()
	mp3Path, lrcPath := writeTestInput(t, mp3)
	if err := os.WriteFile(lrcPath, []byte(lrc), 0644); err != nil {
		t.Fatal(err)
	}
	if err := processFiles(mp3Path, lrcPath, opts); err != nil {
		t.Fatalf("processFiles: %v", err)
	}
	got, err := os.ReadFile(getOutputPath(mp3Path))
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestUSLT_Text(t *testing.T) {
	const (
		lrc = "[00:03.00]🎵\n[00:01.00]Café\n[00:02.00]你好\n[00:04.00]Café"

		utf8Frame  = "USLT\x00\x00\x00\x1c\x00\x00" + "\x03eng\x00" + "Café\n你好\n🎵\nCafé"
		utf16Frame = "USLT\x00\x00\x00\x28\x00\x00" + "\x01eng\xff\xfe\x00\x00" +
			"\xff\xfeC\x00a\x00f\x00\xe9\x00\n\x00\x60\x4f\x7d\x59\n\x00\x3c\xd8\xb5\xdf\n\x00C\x00a\x00f\x00\xe9\x00"
	)
	padding := strings.Repeat("\x00", id3PaddingBytes)

	tests := []struct {
		name    string
		version byte
		tag     string
		frames  string
		want    string
	}{
		{"v2.3", 3, makeTag(3, 0, usltTitle), usltTitle, utf16Frame},
		{"v2.4", 4, makeTag(4, 0, usltTitle), usltTitle, utf8Frame},
		{"no tag", 4, "", "", utf8Frame},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			without := usltProcess(t, tt.tag+testAudio, lrc, options{lang: "eng"})
			sylt := strings.TrimSuffix(without[id3HeaderSize+len(tt.frames):], padding+testAudio)
			if !strings.HasPrefix(sylt, "SYLT") {
				t.Fatalf("output without the flag has no SYLT frame at the end: %q", without)
			}

			got := usltProcess(t, tt.tag+testAudio, lrc, options{lang: "eng", plainText: true})
			if want := makeTag(tt.version, 0, tt.frames+tt.want+sylt+padding) + testAudio; got != want {
				t.Errorf("output differs\n got %q\nwant %q", got, want)
			}
		})
	}
}

func TestUSLT_Existing(t *testing.T) {
	tests := []struct {
		name    string
		version byte
		frame   string
		removed bool
	}{
		{"ISO-8859-1", 3, usltRaw(0, "\x00eng\x00old"), true},
		{"UTF-16 with BOM", 3, usltRaw(0, "\x01eng\xff\xfe\x00\x00\xff\xfeo\x00"), true},
		{"UTF-16 with big endian BOM", 3, usltRaw(0, "\x01eng\xfe\xff\x00\x00\xfe\xff\x00o"), true},
		{"UTF-16 descriptor without BOM", 3, usltRaw(0, "\x01eng\x00\x00\xff\xfeo\x00"), true},
		{"UTF-16BE", 4, usltRaw(0, "\x02eng\x00\x00\x00o"), true},
		{"UTF-8", 4, usltRaw(0, "\x03eng\x00old"), true},
		{"no text", 4, usltRaw(0, "\x03eng\x00"), true},
		{"uppercase language", 4, usltRaw(0, "\x03ENG\x00old"), true},
		{"several", 4, usltRaw(0, "\x03eng\x00old") + usltRaw(0, "\x00Eng\x00older"), true},
		{"long text", 4, "USLT\x00\x00\x02\x05\x00\x00\x03eng\x00" + strings.Repeat("a", 256), true},
		{"v2.3 long text", 3, "USLT\x00\x00\x01\x05\x00\x00\x03eng\x00" + strings.Repeat("a", 256), true},
		{"v2.3 group", 3, usltRaw(0x20, "\x80\x03eng\x00old"), true},
		{"v2.4 group", 4, usltRaw(0x40, "\x80\x03eng\x00old"), true},
		{"v2.4 data length", 4, usltRaw(0x01, "\x00\x00\x00\x08\x03eng\x00old"), true},
		{"v2.4 unsynchronised", 4, usltRaw(0x03, "\x00\x00\x00\x0c\x01eng\xff\x00\xfe\x00\x00\xff\x00\xfeo\x00"), true},
		{"v2.4 group and data length", 4, usltRaw(0x41, "\x80\x00\x00\x00\x08\x03eng\x00old"), true},

		{"other language", 4, usltRaw(0, "\x03zho\x00old"), false},
		{"descriptor", 4, usltRaw(0, "\x03eng\x01x\x00old"), false},
		{"UTF-16 descriptor", 3, usltRaw(0, "\x01eng\xff\xfex\x00\x00\x00\xff\xfeo\x00"), false},
		{"UTF-16 descriptor that starts with a zero byte", 3, usltRaw(0, "\x01eng\xfe\xff\x00x\x00\x00\xfe\xff\x00o"), false},
		{"other frame with the same layout", 4, "COMM\x00\x00\x00\x08\x00\x00\x03eng\x00old", false},
		{"v2.3 compressed", 3, usltRaw(0x80, "\x03eng\x00old"), false},
		{"v2.3 encrypted", 3, usltRaw(0x40, "\x03eng\x00old"), false},
		{"v2.4 compressed", 4, usltRaw(0x09, "\x00\x00\x00\x08\x03eng\x00old"), false},
		{"v2.4 encrypted", 4, usltRaw(0x04, "\x03eng\x00old"), false},
		{"v2.3 group flag without the group byte", 3, usltRaw(0x20, "\x03eng\x00old"), false},
		{"v2.4 unknown flag", 4, usltRaw(0x20, "\x80\x03eng\x00old"), false},
		{"unknown encoding", 4, usltRaw(0, "\x04eng\x00old"), false},
		{"no terminator", 4, usltRaw(0, "\x03engold"), false},
		{"only a BOM", 3, usltRaw(0, "\x01eng\xff\xfe"), false},
		{"half a UTF-16 terminator", 3, usltRaw(0, "\x01eng\xff\xfe\x00"), false},
		{"only the language", 4, usltRaw(0, "\x03eng"), false},
		{"half a language", 4, usltRaw(0, "\x03en"), false},
		{"group byte and half a language", 4, usltRaw(0x40, "\x80\x03en"), false},
		{"half a data length", 4, usltRaw(0x01, "\x00\x00"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kept, uslt := usltTitle+tt.frame+usltArtist, usltFrame
			if tt.removed {
				kept = usltTitle + usltArtist
			}
			if tt.version == 3 {
				uslt = usltFrameV23
			}
			output := usltProcess(t, makeTag(tt.version, 0, usltTitle+tt.frame+usltArtist)+testAudio, testLRC, options{lang: "eng", plainText: true})
			tag, _, err := parseTag(strings.NewReader(output))
			if err != nil {
				t.Fatal(err)
			}
			got, _, _ := strings.Cut(string(tag.frames), "SYLT")
			if got != kept+uslt {
				t.Errorf("frames before SYLT\n got %q\nwant %q", got, kept+uslt)
			}
		})
	}
}

func TestUSLT_SizeLimit(t *testing.T) {
	sylt := buildSYLT(nil, "eng")
	room := id3MaxTagSize - id3PaddingBytes - 2*id3HeaderSize - len(sylt)
	tag := id3Tag{version: 4, frames: appendFrame(nil, 4, []byte("PRIV"), 0, 0, make([]byte, room))}
	if _, err := tag.withSYLT(sylt); err != nil {
		t.Fatalf("without USLT: %v", err)
	}
	tag.addUSLT(nil, "eng")
	if _, err := tag.withSYLT(sylt); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("with USLT: error = %v, want it to contain %q", err, "too large")
	}
}

func TestUSLT_CommandLine(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	for _, tt := range []struct {
		args       []string
		wantStdout string
		wantStderr string
		wantCode   int
	}{
		{[]string{mp3Path, lrcPath}, getOutputPath(mp3Path) + "\n", "added 1 lines in language und\n", 0},
		{[]string{"--lang", "eng", "--with-plain-text", mp3Path, lrcPath}, strings.Replace(getOutputPath(mp3Path), "sylt.", "sylt-1.", 1) + "\n", "added 1 lines in language eng\n", 0},
	} {
		stdout, stderr, code := runCLI(t, tt.args...)
		if stdout != tt.wantStdout || stderr != tt.wantStderr || code != tt.wantCode {
			t.Errorf("%q: got %q, %q, %d\nwant %q, %q, %d", tt.args, stdout, stderr, code, tt.wantStdout, tt.wantStderr, tt.wantCode)
		}
	}
	got, err := os.ReadFile(strings.Replace(getOutputPath(mp3Path), "sylt.", "sylt-1.", 1))
	if err != nil || !strings.Contains(string(got), usltFrame) {
		t.Errorf("--with-plain-text wrote no USLT frame: %q, %v", got, err)
	}
}

func FuzzAddUSLT(f *testing.F) {
	f.Add([]byte(makeTag(3, 0, usltTitle+usltRaw(0x20, "\x80\x01eng\xff\xfe\x00\x00\xff\xfeo\x00"))))
	f.Add([]byte(makeTag(4, 0, usltRaw(0x41, "\x80\x00\x00\x00\x08\x03eng\x00old")+usltTitle)))
	f.Add([]byte(makeTag(4, 0, usltRaw(0, "\x01eng\xff\xfe"))))

	f.Fuzz(func(t *testing.T, data []byte) {
		tag, _, err := parseTag(bytes.NewReader(data))
		if err != nil {
			return
		}
		tag.addUSLT([]LyricEntry{{"Hello", 1000}}, "eng")
		once := string(tag.frames)
		tag.addUSLT([]LyricEntry{{"Hello", 1000}}, "eng")
		if string(tag.frames) != once {
			t.Fatalf("frames changed in the second run\n got %q\nwant %q", tag.frames, once)
		}
	})
}
