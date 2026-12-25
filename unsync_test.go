package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// utf16BE returns text as big-endian UTF-16 with a BOM.
func utf16BE(text string) string {
	b := []byte("\xfe\xff")
	for _, unit := range utf16.Encode([]rune(text)) {
		b = append(b, byte(unit>>8), byte(unit))
	}
	return string(b)
}

func testFrame(version byte, id, data string) string {
	return string(appendFrame(nil, version, []byte(id), 0, 0, []byte(data)))
}

// unsyncLike inserts 0x00 between 0xFF and 0x00 or a byte of at least low, which is 0xE0 in the specification and 0x20 in TagLib#.
func unsyncLike(low byte, data string) string {
	var b strings.Builder
	for i := range []byte(data) {
		if i > 0 && data[i-1] == 0xFF && (data[i] == 0 || data[i] >= low) {
			b.WriteByte(0)
		}
		b.WriteByte(data[i])
	}
	return b.String()
}

// TagLib# 2.3.0 wrote these files, and got the same texts encoded as in the specification.
func TestWrite_TagsFromTagLibSharp(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n"
	three := func(version byte) string {
		return testFrame(version, "WXXX", "\x01"+utf16BE("一人")+"\x00\x00http://example.com") +
			testFrame(version, "GEOB", "\x01text/plain\x00"+utf16BE("仿AB")+"\x00\x00"+utf16BE("一人")+"\x00\x00data") +
			testFrame(version, "APIC", "\x01image/png\x00\x03"+utf16BE("仿AB")+"\x00\x00"+png)
	}
	tests := []struct {
		file       string
		wantFrames string
		wantStderr string
	}{
		{"taglib-sharp-v2.3.mp3", three(3), ""},
		{"taglib-sharp-v2.4.mp3", three(4), ""},
		{"taglib-sharp-unclear.mp3", testFrame(4, "APIC", "\x01image/png\x00\x03"+utf16BE("Nÿ!")+"\x00\x00"+png),
			"Warning: APIC can be \"Nÿ!\" or \"一Ａ\", using \"Nÿ!\", so please check the picture, too\n"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			mp3, err := os.ReadFile(filepath.Join("testdata", tt.file))
			if err != nil {
				t.Fatal(err)
			}
			checkUnsync(t, string(mp3), tt.wantFrames, tt.wantStderr)
		})
	}
}

// checkUnsync adds lyrics to the song and checks the frames in front of them and the messages.
func checkUnsync(t *testing.T, mp3, wantFrames, wantStderr string) {
	t.Helper()
	mp3Path, lrcPath := writeTestInput(t, mp3)
	stdout, stderr, code := runCLI(t, "--logging", "warning", mp3Path, lrcPath)
	if code != 0 || stdout != getOutputPath(mp3Path)+"\n" || stderr != wantStderr {
		t.Errorf("exit code = %d, stdout = %q, stderr = %q, want 0, the path and %q", code, stdout, stderr, wantStderr)
	}
	f, err := os.Open(getOutputPath(mp3Path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	tag, _, err := parseTag(f)
	if err != nil {
		t.Fatal(err)
	}
	tag.removeLyrics("SYLT", "und")
	if string(tag.frames) != wantFrames {
		t.Errorf("frames = %q, want %q", tag.frames, wantFrames)
	}
}

func TestWrite_FlaggedFrames(t *testing.T) {
	const (
		spec   = 0xE0
		taglib = 0x20
		never  = 0 // the flag is wrong
	)
	latin := "\x03Artist"
	littleEndian := "\x01\xff\xfeA\x00"
	tests := []struct {
		name       string
		low        byte
		id, data   string
		other      string // data of a second frame
		wantStderr string
	}{
		{"title from TagLib#", taglib, "TIT2", "\x01" + utf16BE("仿AB"), latin, ""},
		{"comment from TagLib#", taglib, "COMM", "\x01eng" + utf16BE("一") + "\x00\x00" + utf16BE("仿AB"), latin, ""},
		{"another text from TagLib# decides", taglib, "TIT2", "\x01" + utf16BE("一Ａ"), littleEndian, ""},
		{"another text without encoding decides", never, "COMM", "\x01eng" + utf16BE("N一") + "\x00\x00" + utf16BE("N一"), littleEndian, ""},
		{"text without BOM and encoding", never, "TIT2", "\x02\x00\xff\x00a\x00b", latin, ""},
		{"Latin-1 description without encoding", never, "COMM", "\x00eng\xff\x00Text", latin, ""},
		{"empty description without encoding", never, "WXXX", "\x01\xfe\xff\x00\x00http://example.com", latin, ""},
		{"same text in both readings", never, "TIT2", "\x01" + utf16BE("仿") + "\x00\x00", littleEndian, ""},

		{"stray byte in an encoded title", spec, "TIT2", "\x02\x00\xff\x00", latin, ""},
		{"same text in both readings of an encoded title", spec, "TIT2", "\x00\xff\x00", latin, ""},
		{"cut character in an encoded title", spec, "TIT2", "\x01" + utf16BE("Hi") + "\xd8\x3c", latin, ""},
		{"encoded link without a URL", spec, "WXXX", "\x01" + utf16BE("N") + "\x00\x00", latin, "Warning: WXXX can be \"N\" or \"\", using \"N\"\n"},

		{"unclear title", taglib, "TIT2", "\x01" + utf16BE("Ｂ倀"), latin, "Warning: TIT2 can be \"Ｂ倀\" or \"ÿ\\\"倀\", using \"Ｂ倀\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, other := tt.data, tt.other
			if tt.low != never {
				data, other = unsyncLike(tt.low, data), unsyncLike(tt.low, other)
			}
			want := testFrame(4, tt.id, tt.data) + testFrame(4, "TPE1", tt.other)
			checkUnsync(t, makeTag(4, tagFlagUnsync, testFrame(4, tt.id, data)+testFrame(4, "TPE1", other))+testAudio, want, tt.wantStderr)
		})
	}
}

func TestFrameText(t *testing.T) {
	hi, png := utf16BE("Hi"), "\x89PNG"
	tests := []struct {
		name, id, data string
		wantText       string
		want           string // "valid", "damaged" or "invalid"
	}{
		{"several texts", "TIT2", "\x01" + hi + "\x00\x00" + hi + "\x00\x00", "Hi\nHi", "valid"},
		{"BOM only on the first text", "TIT2", "\x01" + hi + "\x00\x00\x00H", "Hi\nH", "valid"},
		{"no BOM", "TIT2", "\x01H\x00i\x00", "Hi", "invalid"},
		{"no BOM after an empty text", "TIT2", "\x01\xfe\xff\x00\x00H\x00", "\nH", "invalid"},
		{"BOM one byte too early", "TIT2", "\x02\x00\xfe\xff\x48", "þｈ", "invalid"},
		{"half a character", "TIT2", "\x01" + hi + "\x00", "Hi", "damaged"},
		{"half a surrogate pair", "TIT2", "\x01" + hi + "\xd8\x3c", "Hi\uFFFD", "damaged"},
		{"invalid UTF-8", "TIT2", "\x03caf\xe9", "caf\xe9", "damaged"},
		{"comment with zeros at the end", "COMM", "\x03eng\x00Text\x00\x00", "\nText", "valid"},
		{"comment with a third text", "COMM", "\x03eng\x00Text\x00More", "\nText", "invalid"},
		{"comment without a description", "COMM", "\x03engText", "Text", "invalid"},
		{"comment that is too short", "COMM", "\x03en", "", "invalid"},
		{"link", "WXXX", "\x01" + hi + "\x00\x00http://example.com\x00", "Hi", "valid"},
		{"link with other data", "WXXX", "\x01" + hi + "\x00\x00i\x00\x00http://example.com", "Hi", "invalid"},
		{"cover", "APIC", "\x01image/png\x00\x03" + hi + "\x00\x00" + png, "Hi", "valid"},
		{"cover with other data", "APIC", "\x01image/png\x00\x03" + hi + "\x00\x00\x00" + png, "Hi", "invalid"},
		{"lyrics", "SYLT", "\x03eng\x02\x01\x00One\x00\x00\x00\x00\x01Two\x00\x00\x00\x00\x02", "\n[00:00.001]One\n[00:00.002]Two", "valid"},
		{"lyrics in the wrong order", "SYLT", "\x03eng\x02\x01\x00One\x00\x00\x00\x00\x02Two\x00\x00\x00\x00\x01", "\n[00:00.002]One\n[00:00.001]Two", "invalid"},
		{"unknown encoding", "TIT2", "\x04Hi", "", "invalid"},
		{"frame without a text", "PRIV", "\x03Hi", "", "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, ok, halfChar := frameText([]byte(testFrame(4, tt.id, tt.data)), 4)
			got := "invalid"
			if ok {
				got = "valid"
			} else if halfChar {
				got = "damaged"
			}
			if text != tt.wantText || got != tt.want {
				t.Errorf("frameText() = %q, %s, want %q, %s", text, got, tt.wantText, tt.want)
			}
		})
	}
}

func TestRead_WarnsAboutUnclearLyricsOnly(t *testing.T) {
	title := testFrame(4, "TIT2", "\x01"+unsyncLike(0x20, utf16BE("Ｂ倀")))
	lyrics := testFrame(4, "SYLT", "\x02eng\x02\x01\x00\x00"+"\x00\xff\x00a\x00\xff\x00b\x00\x00"+"\x00\x00\x03\xe8")
	mp3Path := writeTestMP3(t, makeTag(4, tagFlagUnsync, title+lyrics)+testAudio)
	stdout, stderr, code := runCLI(t, mp3Path)
	if want := "Warning: SYLT can be \"[00:01.000]ÿ愀｢\" or \"[00:01.000]ÿaÿb\", using \"[00:01.000]ÿ愀｢\"\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "[00:01.000]ÿ愀｢\n" || code != 0 {
		t.Errorf("stdout = %q, exit code = %d", stdout, code)
	}
}

func TestAroundDifference(t *testing.T) {
	a, b, c := strings.Repeat("a", 30), strings.Repeat("b", 30), strings.Repeat("c", 30)
	tests := []struct{ x, y, wantX, wantY string }{
		{"N", "一", "N", "一"},
		{"", "N", "", "N"},
		{"Key\nN", "Key\n一", "N", "一"},
		{"N", "N\nB", "N", "N\nB"},
		{"N\n" + a, "一\n" + a, "N", "一"},
		{a + "\n" + b + "N" + c, a + "\n" + b + "一", "..." + b[:20] + "N" + c[:19] + "...", "..." + b[:20] + "一"},
	}
	for _, tt := range tests {
		if x, y := aroundDifference(tt.x, tt.y); x != tt.wantX || y != tt.wantY {
			t.Errorf("aroundDifference(%q, %q) = %q, %q, want %q, %q", tt.x, tt.y, x, y, tt.wantX, tt.wantY)
		}
	}
}
