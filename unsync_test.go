package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// utf16BE returns text as big-endian UTF-16 with a BOM.
func utf16BE(text string) string { return string(encodeUTF16(binary.BigEndian, text)) }

func testFrame(version byte, id, data string) string {
	return string(appendFrame(nil, version, []byte(id), 0, 0, []byte(data)))
}

// unsyncLike inserts 0x00 between 0xFF and 0x00 or a byte of at least low, which is 0xE0 in the specification and 0x20 in TagLib#, and in the specification also at the end.
func unsyncLike(low byte, data string) string {
	var b strings.Builder
	for i := range []byte(data) {
		if i > 0 && data[i-1] == 0xFF && (data[i] == 0 || data[i] >= low) {
			b.WriteByte(0)
		}
		b.WriteByte(data[i])
	}
	if low == 0xE0 && strings.HasSuffix(data, "\xff") {
		b.WriteByte(0)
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
			"Warning: the description of APIC can be \"Nÿ!\" or \"一Ａ\", using \"Nÿ!\", so please check the picture, too\n"},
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
	type frame struct {
		low      byte
		id, data string
		format   byte
		added    string // what the format flags add in front of the data
	}
	const png, jpeg = "\x89PNG", "\xff\xd8\xff\xe0\x00\x10JFIF\x00\xff\xdb\xff\x00\xff\xd9"
	b := utf16BE
	cover := func(mime, description, image string) string {
		return "\x01" + mime + "\x00\x03" + b(description) + "\x00\x00" + image
	}
	latinCover := func(size int) string {
		data := "\x00image/jpeg\x00\x03d\x00" + jpeg
		return data + strings.Repeat("a", size-len(data))
	}
	rawTitle, encodedArtist := frame{never, "TIT2", "\x01\xff\xfeA\x00", 0, ""}, frame{taglib, "TPE1", "\x01\xff\xfeA\x00", 0, ""}
	tests := []struct {
		name       string
		version    byte
		frames     []frame
		want       string // data of the first frame if it is not kept
		wantStderr string // without "Warning: " and the end of the line
	}{
		{"title from TagLib#", 4, []frame{{taglib, "TIT2", "\x01" + b("仿AB"), 0, ""}}, "", ""},
		{"title from TagLib#", 3, []frame{{taglib, "TIT2", "\x01" + b("仿AB"), 0, ""}}, "", ""},
		{"comment from TagLib#", 4, []frame{{taglib, "COMM", "\x01eng" + b("一") + "\x00\x00" + b("仿AB"), 0, ""}}, "", ""},
		{"TXXX with two values from TagLib#", 4, []frame{{taglib, "TXXX", "\x01" + b("一人") + "\x00\x00" + b("A") + "\x00\x00" + b("B"), 0, ""}}, "", ""},
		{"URL with a space from TagLib#", 4, []frame{{taglib, "WXXX", "\x01" + b("一人") + "\x00\x00http://example.com/a b", 0, ""}}, "", ""},
		{"TIFF cover from TagLib#", 4, []frame{{taglib, "APIC", cover("image/tiff", "一人", "II*\x00"), 0, ""}}, "", ""},
		{"AVIF cover from TagLib#", 4, []frame{{taglib, "APIC", cover("image/avif", "一人", "\x00\x00\x00\x1cftypavif"), 0, ""}}, "", ""},
		{"linked cover from TagLib#", 4, []frame{{taglib, "APIC", cover("-->", "一人", "http://example.com/a.png"), 0, ""}}, "", ""},
		{"iTunes grouping from TagLib#", 4, []frame{{taglib, "GRP1", "\x01" + b("一人"), 0, ""}}, "", ""},
		{"short iTunes grouping from TagLib#", 4, []frame{{taglib, "GRP1", "\x01" + b("一"), 0, ""}}, "", `GRP1 can be "一" or "N", using "一"`},
		{"short iTunes grouping from TagLib#", 3, []frame{{taglib, "GRP1", "\x01" + b("一"), 0, ""}}, "", `GRP1 can be "一" or "N", using "一"`},
		{"iTunes grouping with two added zeros from TagLib#", 4, []frame{{taglib, "GRP1", "\x01" + b("夏～"), 0, ""}}, "", `GRP1 can be "夏～" or "Y\u0fff^", using "夏～"`},
		{"short terms of use from TagLib#", 4, []frame{{taglib, "USER", "\x01eng" + b("一"), 0, ""}}, "", `USER can be "一" or "N", using "一"`},
		{"BOM only on the empty file name from TagLib#", 4, []frame{{taglib, "GEOB", "\x01a/b\x00" + b("") + "\x00\x00" + b("Info")[2:] + "\x00\x00\xffA", 0, ""}}, "", `GEOB can be "Info" or "", using "Info", so please check the attached file, too`},
		{"cover that ends after the first bytes from TagLib#", 4, []frame{{taglib, "APIC", cover("image/jpeg", "一人", "\xff\xd8\xff"), 0, ""}}, "", ""},
		{"linked cover with a short description from TagLib#", 4, []frame{{taglib, "APIC", cover("-->", "一", "http://e.com/a.png"), 0, ""}}, "", ""},
		{"encoded linked cover", 4, []frame{{spec, "APIC", cover("-->", "Cover", "http://e.com/a.png"), 0, ""}}, "", ""},
		{"terms of use from TagLib#", 4, []frame{{taglib, "USER", "\x01eng" + b("一人"), 0, ""}}, "", ""},
		{"data length of an encoded text", 4, []frame{{taglib, "TIT2", "\x01" + b("一Ａ"), frameFlagDataLength, "\x00\x00\x00\x07"}}, "", ""},
		{"data length of a text without encoding", 4, []frame{{never, "TIT2", "\x01" + b("N一") + "\x00", frameFlagDataLength, "\x00\x00\x00\x08"}}, "", ""},
		{"data length without a text", 4, []frame{{never, "PRIV", "o\x00\xff\x00A", frameFlagDataLength, "\x00\x00\x00\x05"}}, "", ""},
		{"data length as a plain number, like from TagLib#", 4, []frame{{taglib, "TIT2", "\x01" + b("一Ａ"+strings.Repeat("a", 125)), frameFlagDataLength, "\x00\x00\x01\x01"}}, "", ""},
		{"data length after a group byte", 4, []frame{{taglib, "TIT2", "\x01" + b("一Ａ"), 0x40 | frameFlagDataLength, "\x80\x00\x00\x00\x07"}}, "", ""},
		{"data length before a group byte, like from TagLib#", 4, []frame{{taglib, "TIT2", "\x01" + b("一Ａ"), 0x40 | frameFlagDataLength, "\x00\x00\x00\x07\x80"}}, "", ""},
		{"data length as a synchsafe number", 4, []frame{{taglib, "TIT2", "\x01" + b("一Ａ"+strings.Repeat("a", 125)), frameFlagDataLength, "\x00\x00\x02\x01"}}, "", ""},
		{"flag for a data length that is missing", 4, []frame{{spec, "TIT2", "\x01\xff\xfeH\x00i\x00", frameFlagDataLength, ""}}, "", ""},
		{"data length that was encoded with the frame", 4, []frame{{spec, "APIC", "\x00\x00\x00\xff" + latinCover(0xFF), frameFlagDataLength, ""}}, "", ""},
		{"data length with 0xFF from TagLib#", 4, []frame{{taglib, "APIC", latinCover(0xFF78), frameFlagDataLength, "\x00\x00\xff\x78"}, {taglib, "UFID", "o\x00\xffA", 0, ""}}, "", ""},
		{"data length that ends with 0xFF from TagLib#", 4, []frame{{taglib, "APIC", latinCover(0xFF), frameFlagDataLength, "\x00\x00\x00\xff"}}, "", ""},
		{"data length of an encoded frame decides for others", 4, []frame{{taglib, "PRIV", "o\x00\xffA", frameFlagDataLength, "\x00\x00\x00\x04"}, {taglib, "TIT2", "\x01" + b("一Ａ"), 0, ""}}, "", ""},
		{"data length that is not synchsafe", 4, []frame{{taglib, "TIT2", "\x01" + b("Ｂ倀"), frameFlagDataLength, "\x80\x00\x00\x07"}}, "", ""},

		{"empty description without encoding", 4, []frame{{never, "WXXX", "\x01\xfe\xff\x00\x00http://example.com", 0, ""}, rawTitle}, "", ""},
		{"empty description that can be encoded", 4, []frame{{never, "WXXX", "\x01\xfe\xff\x00\x00http://e.com", 0, ""}}, "\x01\xfe\xff\x00http://e.com", `the description of WXXX can be "h瑴瀺⼯攮捯" or "", using "h瑴瀺⼯攮捯"`},
		{"several texts without encoding", 3, []frame{{never, "TIT2", "\x01" + b("Hi"), 0, ""}, {never, "TPE1", "\x01" + b("Hi"), 0, ""}}, "", ""},
		{"comment with several values without encoding", 4, []frame{{never, "COMM", "\x01eng" + b("") + "\x00\x00" + b("Live") + "\x00\x00" + b("Remaster"), 0, ""}, {never, "TIT2", "\x01" + b("Op一"), 0, ""}}, "", ""},
		{"BOM only on the empty description without encoding", 4, []frame{{never, "COMM", "\x01eng" + b("") + "\x00\x00" + b("東京\u3000Tokyo")[2:], 0, ""}, {never, "TIT2", "\x01" + b("Hello"), 0, ""}}, "", ""},
		{"UTF-16 URL without encoding", 3, []frame{{never, "WXXX", "\x01" + b("Hi") + "\x00\x00" + b("http://e.com"), 0, ""}}, "", ""},
		{"damaged comment without encoding", 4, []frame{{never, "COMM", "\x02eng\x00\xff\x00a\x00\x00" + "\x4e\x00\x4e\xba\xd8\x3c", 0, ""}}, "", "the description of COMM can be \"ÿa\" or \"ÿ愀NN뫘\", using \"ÿa\"\nWarning: COMM can be \"一人�\" or \"\", using \"一人�\""},
		{"Latin-1 description without encoding", 4, []frame{{never, "COMM", "\x00eng\xff\x00Text", 0, ""}}, "", "the description of COMM can be \"ÿ\" or \"ÿText\", using \"ÿ\"\nWarning: COMM can be \"Text\" or \"\", using \"Text\""},
		{"text without BOM and encoding", 4, []frame{{never, "TIT2", "\x02\x00\xff\x00a\x00\xff\x00\x00", 0, ""}, rawTitle}, "", ""},

		{"another text from TagLib# decides", 4, []frame{{taglib, "TIT2", "\x01" + b("一Ａ"), 0, ""}, encodedArtist}, "", ""},
		{"another text without encoding decides", 4, []frame{{never, "PRIV", "o\x00\xff\x00A", 0, ""}, rawTitle}, "", ""},
		{"a frame with its own flag does not follow others", 4, []frame{{taglib, "PRIV", "o\x00\xffA", frameFlagUnsync, ""}, rawTitle}, "", ""},
		{"an encoded frame does not follow others", 4, []frame{{spec, "PRIV", "o\x00\xff\xe0", 0, ""}, rawTitle}, "", ""},
		{"a damaged frame does not decide", 4, []frame{{taglib, "PRIV", "o\x00\xffA", 0, ""}, {spec, "COMM", "\x00eng\xff", 0, ""}}, "", ""},
		{"encoded JPEG cover", 3, []frame{{spec, "APIC", "\x00image/jpeg\x00\x03\x00" + jpeg, 0, ""}}, "", ""},
		{"encoded JPEG cover", 4, []frame{{spec, "APIC", "\x00image/jpeg\x00\x03\x00" + jpeg, 0, ""}, {spec, "COMM", "\x00eng\xff", 0, ""}}, "", ""},

		{"frames with their own flag decide together", 4, []frame{{never, "PRIV", "o\x00\xff\x00A", frameFlagUnsync, ""}, {never, "TIT2", "\x01\xff\xfeA\x00", frameFlagUnsync, ""}}, "", ""},
		{"other frames contradict each other", 4, []frame{{taglib, "TIT2", "\x01" + b("一Ａ"), 0, ""}, rawTitle, encodedArtist}, "\x01" + b("Nÿ!"), `TIT2 can be "Nÿ!" or "一Ａ", using "Nÿ!"`},
		{"a frame that can be encoded proves nothing", 4, []frame{{spec, "WXXX", "\x01\xfe\xff\x00 P\x00", 0, ""}, {taglib, "PRIV", "o\x00\xffA", 0, ""}}, "", `the description of WXXX can be " 倀" or "", using " 倀"`},
		{"a frame does not confirm itself", 4, []frame{{never, "TIT2", "\x02\x00\xff\x00a\x00b", 0, ""}}, "", `TIT2 can be "ÿab" or "ÿ愀", using "ÿab"`},
		{"another text confirms the better reading", 4, []frame{{never, "TIT2", "\x02\x00\xff\x00a\x00b", 0, ""}, rawTitle}, "", ""},
		{"an encoded text overrules the better reading", 4, []frame{{never, "TIT2", "\x02\x00\xff\x00a\x00b", 0, ""}, encodedArtist}, "\x02\x00\xffa\x00b", ""},
		{"an encoded text decides for a cover with half a terminator", 4, []frame{{taglib, "APIC", "\x01image/jpeg\x00\x03\xfe\xff\x00H\x00i\x00" + jpeg, 0, ""}, encodedArtist}, "", ""},
		{"damage in the other reading of an encoded title", 4, []frame{{spec, "TIT2", "\x02\x00\xff\x00A\x4e\x00", 0, ""}}, "", ""},
		{"encoded JPEG cover decides", 4, []frame{{spec, "WXXX", "\x01" + b("N") + "\x00\x00", 0, ""}, {spec, "APIC", "\x00image/jpeg\x00\x03\x00" + jpeg, 0, ""}}, "", ""},
		{"encoded link without a URL", 4, []frame{{spec, "WXXX", "\x01" + b("N") + "\x00\x00", 0, ""}}, "", `the description of WXXX can be "N" or "", using "N"`},
		{"encoded comment without a text", 4, []frame{{spec, "COMM", "\x01eng" + b("仿 一人"), 0, ""}}, "", ""},
		{"no reading makes sense", 4, []frame{{never, "TIT2", "\x01\x00\xff\x00a", 0, ""}}, "\x01\x00\xffa", ""},
		{"wrong data length of an encoded text", 4, []frame{{never, "TIT2", "\x01\xfe\xff\x00\x00H\x00i", frameFlagDataLength, "\x00\x00\x00\x08"}}, "\x01" + b("Hi"), ""},

		{"stray byte in an encoded title", 4, []frame{{spec, "TIT2", "\x02\x00\xff\x00", 0, ""}}, "", ""},
		{"cut character in an encoded title", 4, []frame{{spec, "TIT2", "\x01" + b("Hi") + "\xd8\x3c", 0, ""}}, "", ""},
		{"stray byte after a title from TagLib#", 4, []frame{{taglib, "TIT2", "\x01" + b("ｱÿ") + "\x00", 0, ""}}, "", `TIT2 can be "ｱÿ" or "ÿqÿ", using "ｱÿ"`},
		{"stray byte does not decide for others", 4, []frame{{taglib, "UFID", "o\x00\xffA\xff\x00", 0, ""}, {taglib, "TPE1", "\x01" + b("ｱÿ") + "\x00", 0, ""}}, "", `TPE1 can be "ｱÿ" or "ÿqÿ", using "ｱÿ"`},
		{"stray byte after a text without encoding", 4, []frame{{never, "TIT2", "\x01" + b("Hi") + "\x00", 0, ""}}, "\x01\xfe\xffH\x00i\x00", `TIT2 can be "䠀椀" or "Hi", using "䠀椀"`},
		{"same text in both readings of an encoded title", 4, []frame{{spec, "TIT2", "\x00\xff\x00", 0, ""}}, "", ""},
		{"same text in both readings of a comment", 4, []frame{{spec, "COMM", "\x00eng\xff", 0, ""}}, "", ""},
		{"encoded cover with half a terminator", 4, []frame{{spec, "APIC", "\x01image/png\x00\x03\xfe\xff\x00" + png + "\xff\xe0", 0, ""}}, "", `the description of APIC can be "\u0089偎䟿" or "", using "\u0089偎䟿", so please check the picture, too`},
		{"encoded file with half a terminator", 4, []frame{{spec, "GEOB", "\x00a/b\x00\xff\x00\xffA\xff\xe9", 0, ""}}, "", `GEOB "ÿ" can be "ÿAÿé" or "", using "ÿAÿé", so please check the attached file, too`},
		{"thorn before an emoji without encoding", 4, []frame{{never, "TIT2", "\x01" + b("Zþ😀"), 0, ""}}, "", `TIT2 can be "Zþ😀" or "娀ﻘ㷞", using "Zþ😀"`},
		{"text with the other half of a character", 4, []frame{{never, "COMM", "\x01eng\x00\x00" + b("A面"), 0, ""}}, "", `COMM can be "A面" or "䆗", using "A面"`},

		{"unclear title", 4, []frame{{taglib, "TIT2", "\x01" + b("Ｂ倀"), 0, ""}}, "", `TIT2 can be "Ｂ倀" or "ÿ\"倀", using "Ｂ倀"`},
		{"unclear title", 3, []frame{{never, "TIT2", "\x01" + b("N"), 0, ""}}, "", `TIT2 can be "N" or "一", using "N"`},
		{"unclear link", 3, []frame{{never, "WXXX", "\x01" + b("Nÿ!ÿ") + "\x00\x00http://example.com/a b", 0, ""}}, "", `the description of WXXX can be "Nÿ!ÿ" or "一Ａÿh瑴瀺⼯數慭灬攮捯洯愠戀", using "Nÿ!ÿ"`},
		{"cover without encoding", 4, []frame{{never, "APIC", cover("image/png", "N一Nÿ", png), 0, ""}}, "", `the description of APIC can be "N一Nÿ" or "乎", using "N一Nÿ", so please check the picture, too`},
		{"unclear attached file", 4, []frame{{spec, "GEOB", "\x01a/b\x00" + b("一人") + "\x00\x00" + b("þｈ") + "\x00\x00data", 0, ""}}, "", `GEOB "一人" can be "þｈ" or "", using "þｈ", so please check the attached file, too`},
		{"unclear chords", 4, []frame{{never, "SYLT", "\x00eng\x02\x06\x00C\x00\x00\x00\xff\x00G\x00\x00\x01\x11\x70", 0, ""}}, "", `SYLT can be "[01:05.280]C" or "[01:05.351]C", using "[01:05.280]C"`},
		{"encoded lyrics in the wrong order", 4, []frame{{spec, "SYLT", "\x00eng\x02\x01\x00L'Ha\xff\x00\x00\x00\x01\x00Two\x00\x00\x00\x02\x00One\x00\x00\x00\x01\x50", 0, ""}}, "", ""},
		{"encoded lyrics with a translation", 4, []frame{{spec, "SYLT", "\x00eng\x02\x01\x00Paris\x00\x00\x00\x03\xe8Londres\x00\x00\x00\x13\xff\xeatre libre\x00\x00\x00\x23\xff\xe9t\xe9 indien\x00\x00\x00\x03\xe8partir\x00\x00\x00\x13\x88", 0, ""}}, "", ""},
		{"encoded lyrics with a translation after a time that ends with 0xFF", 4, []frame{{spec, "SYLT", "\x03eng\x02\x01\x00Hello\x00\x00\x00\x03\xe8World\x00\x00\x00\x13\xff♪ Bonjour\x00\x00\x00\x03\xe8Le monde\x00\x00\x00\x13\x88", 0, ""}}, "", ""},
		{"encoded lyrics that start with a line without a text", 4, []frame{{spec, "SYLT", "\x02eng\x02\x01\x00\x00\x00\x00\x00\x00\xa2\xff\x00E\x00n\x00d\x00\x00\x00\x00\x28\xff", 0, ""}}, "", ""},
		{"line without a text that goes back in time without encoding", 3, []frame{{never, "SYLT", "\x00eng\x02\x01\x00Hello\x00\x00\x00\x03\xe8World\x00\x00\x00\x13\xff\x00\x00\x00\x00\x64Bonjour\x00\x00\x00\x75\x30Monde\x00\x00\x00\x88\xb8", 0, ""}}, "", `SYLT can be "[00:30.000]Bonjour" or "[00:30.000]onjour", using "[00:30.000]Bonjour"`},
		{"lyrics that end with a line without a text and without encoding", 4, []frame{{never, "SYLT", "\x00eng\x02\x01\x00\xff\x00\x00\x00\x26\xff\x00\x00\x00\xd0\xff", 0, ""}}, "", ""},
		{"lyrics with a line without a text and without encoding", 3, []frame{{never, "SYLT", "\x01eng\x02\x01" + b("") + "\x00\x00" + b("é") + "\x00\x00\x00\x00\x11\x8f\x00\x00\x00\x00\x53\x5d", 0, ""}}, "", ""},
		{"flag for a group byte that is missing in lyrics without encoding", 4, []frame{{never, "SYLT", "\x02eng\x02\x01\x00\x00" + b("Hello")[2:] + "\x00\x00\x00\x00\x03\xe8" + b("World")[2:] + "\x00\x00\x00\x00\x13\xff" + b("Again")[2:] + "\x00\x00\x00\x00\x20\x00" + b("End")[2:] + "\x00\x00\x00\x00\x30\x00", 0x40, ""}}, "", ""},
		{"flag for a data length that is missing in encoded lyrics", 4, []frame{{spec, "SYLT", "\x00eng\x02\x01\x00Hello\x00\x00\x00\x03\xe8World\x00\x00\x00\x13\xff", frameFlagDataLength, ""}}, "", ""},
		{"lyrics with a wrong compression flag from TagLib#", 4, []frame{{taglib, "SYLT", "\x02eng\x02\x01\x00\x00" + b("夏～")[2:] + "\x00\x00\x00\x00\x00\x00", 0x08, ""}}, "", ""},
		{"encrypted frame that ends with zeros from TagLib#", 4, []frame{{taglib, "PRIV", "o\x00\xffA\x00\x00\x00\x00", 0x04, ""}, {taglib, "APIC", "\x00image/png\x00\x03d\x00" + png + "\xffA", 0, ""}}, "", ""},
		{"encoded title with a group byte of 0xFF", 4, []frame{{spec, "TIT2", "\xff\x00Hello", 0x40, ""}}, "", `TIT2 can be "Hello" or "\nHello", using "Hello"`},
		{"lyrics that go back in time next to a title without encoding", 4, []frame{{never, "SYLT", "\x00eng\x02\x01\x00Hello\x00\x00\x00\x03\xe8World\x00\x00\x00\x13\xff\x00\x00\x00\x00\x64Bonjour\x00\x00\x00\x75\x30Monde\x00\x00\x00\x88\xb8", 0, ""}, {never, "TIT2", "\x01" + b("Hello"), 0, ""}}, "\x00eng\x02\x01\x00Hello\x00\x00\x00\x03\xe8World\x00\x00\x00\x13\xff\x00\x00\x00\x64Bonjour\x00\x00\x00\x75\x30Monde\x00\x00\x00\x88\xb8", ""},
		{"lyrics that go back in time twice without encoding", 4, []frame{{never, "SYLT", "\x00eng\x02\x01\x00One\x00\x00\x00\x12\x44Two\x00\x00\x00\x1b\x07Three\x00\x00\x00\x28\xff\x00\x00\x00\x12\x44I\x00\x00\x00\x0f\xabFour\x00\x00\x00\x1d\xc5Five\x00\x00\x00\x23\x00", 0, ""}}, "\x00eng\x02\x01\x00One\x00\x00\x00\x12\x44Two\x00\x00\x00\x1b\x07Three\x00\x00\x00\x28\xff\x00\x00\x12\x44I\x00\x00\x00\x0f\xabFour\x00\x00\x00\x1d\xc5Five\x00\x00\x00\x23\x00", `SYLT can be "[00:07.621]Four" or "[00:04.011]I", using "[00:07.621]Four"`},
		{"title without encoding next to an encoded cover", 4, []frame{{never, "TIT2", "\x01" + b("Hello"), 0, ""}, {spec, "APIC", "\x00image/jpeg\x00\x03\x00" + jpeg, 0, ""}}, "", `TIT2 can be "Hello" or "䠀攀氀氀", using "Hello"`},
		{"title next to a text with a wrong length flag without encoding", 4, []frame{{never, "TIT2", "\x01" + b("Night"), 0, ""}, {never, "TPE1", "\x01" + b("Hello"), frameFlagDataLength, ""}}, "", ""},
		{"lyrics with a translation from TagLib#", 4, []frame{{taglib, "SYLT", "\x00eng\x02\x01\x00Paris\x00\x00\x00\x03\xe8London\x00\x00\x00\x13\x88L'Ha\xff-les-Roses\x00\x00\x00\x03\xe8Londres\x00\x00\x00\x13\x88", 0, ""}}, "", ""},
		{"cover with a replacement character from TagLib#", 4, []frame{{taglib, "APIC", cover("image/png", "人\uFFFD", png+"\xffA"), 0, ""}}, "", `the description of APIC can be "人�" or "N뫿ý", using "人�", so please check the picture, too`},
		{"title with a replacement character next to a cover from TagLib#", 4, []frame{{taglib, "TIT2", "\x01" + b("人\uFFFD"), 0, ""}, {taglib, "APIC", "\x00image/png\x00\x03d\x00" + png + "\xffA", 0, ""}}, "\x01\xfe\xff\x00N\xba\xff\x00\xfd", `TIT2 can be "N뫿ý" or "人�", using "N뫿ý"`},
		{"lyrics that go back in time twice next to a title without encoding", 4, []frame{{never, "SYLT", "\x00eng\x02\x01\x00One\x00\x00\x00\x12\x44Two\x00\x00\x00\x1b\x07Three\x00\x00\x00\x28\xff\x00\x00\x00\x12\x44I\x00\x00\x00\x0f\xabFour\x00\x00\x00\x1d\xc5Five\x00\x00\x00\x23\x00", 0, ""}, rawTitle}, "", ""},
		{"wrong data length of an encoded text that is a small number", 4, []frame{{spec, "TIT2", "\x01\xff\xfeB\x00e\x00y\x00o\x00n\x00c\x00\xe9\x00", frameFlagDataLength, "\x00\x00\x00\x1b"}}, "", ""},
		{"flag for a data length that is missing in lyrics with times in MPEG frames from TagLib#", 4, []frame{{taglib, "SYLT", "\x02eng\x01\x01\x00\x00" + b("夏～")[2:] + "\x00\x00\x00\x00\x03\xe8" + b("Ａ")[2:] + "\x00\x00\x00\x00\x13\x88", frameFlagDataLength, ""}}, "", ""},
		{"flag for a group byte that is missing next to a cover from TagLib#", 4, []frame{{taglib, "TXXX", "\x00\x00L'Ha\xff-les-Roses", 0x40, ""}, {taglib, "APIC", "\x00image/png\x00\x03d\x00" + png + "\xffA", 0, ""}}, "", `TXXX can be "L'Haÿ-les-Roses" or "L'Haÿ\n-les-Roses", using "L'Haÿ-les-Roses"`},
		{"flags for a group byte and a data length that are missing before zeros", 4, []frame{{spec, "PCNT", "\xff\x00\x00\x00", 0x40 | frameFlagDataLength, ""}}, "", ""},
		{"lyrics with a replacement character next to a cover from TagLib#", 4, []frame{{taglib, "SYLT", "\x02eng\x02\x01\x00\x00" + b("冬")[2:] + "\x00\x00\x00\x00\x1a\xff" + b("歌\uFFFDう")[2:] + "\x00\x00\x00\x00\x24\x0d", 0, ""}, {taglib, "APIC", "\x00image/png\x00\x03d\x00" + png + "\xffA", 0, ""}}, "", `SYLT can be "[00:09.229]歌�う" or "[00:09.229]k䳿ýう", using "[00:09.229]歌�う"`},
		{"flag for a group byte that is missing in a damaged UTF-8 field from TagLib#", 4, []frame{{taglib, "TXXX", "\x03\x00a\xffb", 0x40, ""}}, "", `TXXX can be "a�b" or "a�\nb", using "a�b"`},
		{"flag for a data length that is missing in a title that starts with a space from TagLib#", 4, []frame{{taglib, "TIT2", "\x00 L'Ha\xff-les-Roses", frameFlagDataLength, ""}}, "", `TIT2 can be " L'Haÿ-les-Roses" or " L'Haÿ\n-les-Roses", using " L'Haÿ-les-Roses"`},
		{"group byte and data length of an empty description that can be encoded", 4, []frame{{never, "WXXX", "\x01\xfe\xff\x00\x00http://e.com", 0x40 | frameFlagDataLength, "\x80\x00\x00\x00\x11"}}, "\x01\xfe\xff\x00http://e.com", `the description of WXXX can be "h瑴瀺⼯攮捯" or "", using "h瑴瀺⼯攮捯"`},
		{"unclear lyrics with a wrong compression flag", 4, []frame{{never, "SYLT", "\x00eng\x02\x01\x00\xff\x00\x00\x00\xda\x1eN\x00\x00\x00\xde\x1f", 0x08, ""}}, "", `SYLT can be "[00:55.838]ÿ" or "[238:14.606]ÿ", using "[00:55.838]ÿ"`},
		{"unclear lyrics with line breaks", 4, []frame{{spec, "SYLT", "\x00eng\x02\x01\x00\nL'Ha\xff\x00\x00\x00\x07\x61\nTwo\x00\x00\x00\x0b\xb8", 0, ""}}, "", `SYLT can be "[00:01.889] L'Haÿ" or "[00:00.007] L'Haÿ", using "[00:01.889] L'Haÿ"`},
		{"unclear name and value", 4, []frame{{never, "TXXX", "\x02" + b("ÿaÿb")[2:] + "\x00\x00" + b("ÿaÿb")[2:], 0, ""}}, "\x02\x00\xffa\x00\xffb\x00\x00\x00\xffa\x00\xffb", "the description of TXXX can be \"ÿ愀｢\" or \"ÿaÿb\", using \"ÿ愀｢\"\nWarning: TXXX can be \"ÿ愀｢\" or \"ÿaÿb\", using \"ÿ愀｢\""},
		{"link that looks like Latin text from TagLib#", 4, []frame{{taglib, "WXXX", "\x01" + b("䠀A") + "\x00\x00http://e.com", 0, ""}, rawTitle}, "", ""},
		{"unclear lyrics without encoding", 4, []frame{{never, "SYLT", "\x00eng\x02\x01\x00\xff\x00\x00\x00\xda\x1eN\x00\x00\x00\xde\x1f", 0, ""}}, "", `SYLT can be "[00:55.838]ÿ" or "[238:14.606]ÿ", using "[00:55.838]ÿ"`},
		{"unclear lyrics with a wrong group flag", 3, []frame{{never, "SYLT", "\x00eng\x02\x01\x00\xff\x00\x00\x00\x1e\x38\x00\x00\x00\x8b\x40", 0x20, ""}}, "\x00eng\x02\x01\x00\xff\x00\x00\x1e\x38\x00\x00\x00\x8b\x40\x00", `SYLT can be "[33:00.416]ÿ" or "[00:07.736]ÿ", using "[33:00.416]ÿ"`},
		{"lyrics without content", 3, []frame{{never, "SYLT", "", 0x20, "\x80"}, {never, "TIT2", "\x01" + b("Hi"), 0, ""}}, "", `TIT2 can be "Hi" or "䠀椀", using "Hi"`},
		{"lyrics that are too short", 4, []frame{{spec, "SYLT", "\x00\xff\x41", 0, ""}}, "", ""},
		{"encoded chords with half a terminator", 4, []frame{{spec, "SYLT", "\x01eng\x02\x06\xfe\xff\x00" + b("好倀") + "\x00\x00\x00\x00\x46\x17", 0, ""}}, "", "the description of SYLT can be \"þｙ結\" or \"\", using \"þｙ結\"\nWarning: SYLT can be \"\" or \"[00:17.943]好倀\", using \"\""},
		{"lyrics in the wrong order without encoding", 4, []frame{{never, "SYLT", "\x01eng\x02\x01" + b("") + "\x00\x00" + b("你N一仿") + "\x00\x00\x00\x00\x00\x7c" + b("一") + "\x00\x00\x00\x00\x00\x3e", 0, ""}, rawTitle}, "", ""},
		{"encrypted frame", 4, []frame{{spec, "PRIV", "o\x00\xff\xe0", 0x04, "\x80"}}, "", ""},
		{"encoded lyrics with a line without a text", 4, []frame{{spec, "SYLT", "\x00eng\x02\x01\x00L'Ha\xff\x00\x00\x00\x07\x61\x00\x00\x00\x0a\x00", 0, ""}}, "", `SYLT can be "[00:01.889]L'Haÿ" or "[00:00.007]L'Haÿ", using "[00:01.889]L'Haÿ"`},
		{"encoded chords with a line without a text", 4, []frame{{spec, "SYLT", "\x00eng\x02\x06\x00L'Ha\xff\x00\x00\x00\x07\x61\x00\x00\x00\x0a\x00", 0, ""}}, "", `SYLT can be "[00:01.889]L'Haÿ" or "[00:00.007]L'Haÿ", using "[00:01.889]L'Haÿ"`},
		{"lyrics without encoding", 3, []frame{{never, "SYLT", "\x01eng\x02\x01" + b("") + "\x00\x00" + b("倀Ａ倀") + "\x00\x00\x00\x00\x5d\x8b", 0, ""}}, "", ""},
		{"encoded lyrics with a time that ends with 0xFF", 4, []frame{{spec, "SYLT", "\x00eng\x02\x01\x00Hello\x00\x00\x01\x6b\xff\xeatre ou ne pas \xeatre\x00\x00\x01\x7b\xf1", 0, ""}}, "", ""},
		{"encoded cover with half a terminator and another text", 4, []frame{{spec, "APIC", "\x01image/png\x00\x03\xfe\xff\x00" + png, 0, ""}, {spec, "TPE1", "\x01\xff\xfeA\x00", 0, ""}}, "", ""},
		{"damaged iTunes grouping that can be encoded", 4, []frame{{spec, "GRP1", "\x01\xfe\xff\xe0AN", 0, ""}}, "", `GRP1 can be "\ue041" or "à䅎", using "\ue041"`},
		{"unclear field with a long name", 4, []frame{{never, "TXXX", "\x02" + b(strings.Repeat("Name ", 9))[2:] + "\x00\x00" + b("ÿaÿb")[2:], 0, ""}}, "\x02" + b(strings.Repeat("Name ", 9))[2:] + "\x00\x00\x00\xffa\x00\xffb", `TXXX "Name Name Name Name Name Name Name Name ..." can be "ÿ愀｢" or "ÿaÿb", using "ÿ愀｢"`},
		{"unclear field with a name of 40 characters", 4, []frame{{never, "TXXX", "\x02" + b(strings.Repeat("Name ", 8))[2:] + "\x00\x00" + b("ÿaÿb")[2:], 0, ""}}, "\x02" + b(strings.Repeat("Name ", 8))[2:] + "\x00\x00\x00\xffa\x00\xffb", `TXXX "Name Name Name Name Name Name Name Name " can be "ÿ愀｢" or "ÿaÿb", using "ÿ愀｢"`},
		{"unclear name of a field", 4, []frame{{never, "TXXX", "\x02" + b("ÿaÿb")[2:] + "\x00\x00" + b("5")[2:], 0, ""}}, "\x02\x00\xffa\x00\xffb\x00\x00\x005", `the description of TXXX can be "ÿ愀｢" or "ÿaÿb", using "ÿ愀｢"`},
		{"unclear file name", 4, []frame{{never, "GEOB", "\x02a/b\x00" + b("ÿaÿb")[2:] + "\x00\x00" + b("Hi")[2:] + "\x00\x00data", 0, ""}}, "\x02a/b\x00\x00\xffa\x00\xffb\x00\x00\x00H\x00i\x00\x00data", `the file name of GEOB can be "ÿ愀｢" or "ÿaÿb", using "ÿ愀｢", so please check the attached file, too`},
		{"unclear field with a name", 4, []frame{{never, "TXXX", "\x02\x00M\x00E\x00\x00\x00\xff\x00a\x00\xff\x00b", 0, ""}}, "\x02\x00M\x00E\x00\x00\x00\xffa\x00\xffb", `TXXX "ME" can be "ÿ愀｢" or "ÿaÿb", using "ÿ愀｢"`},
	}
	for _, start := range []string{
		"\xff\xd8\xff\xdb", "\x00\x00\x00\x1cftyp", "\x89PNG", "GIF8", "BM", "RIFF", "II*\x00", "MM\x00*",
		"\xff\x0a", "\x00\x00\x00\x0cJXL ", "\x00\x00\x00\x0cjP  ", "\x00\x00\x01\x00",
	} {
		tests = append(tests, tests[0])
		last := &tests[len(tests)-1]
		last.name, last.frames = fmt.Sprintf("image %q", start), []frame{{taglib, "APIC", cover("image/x", "一", start), 0, ""}}
	}
	for _, id := range []string{"IPLS", "GRP1", "MVNM", "MVIN", "XSOA", "XSOP", "XSOT"} {
		tests = append(tests, tests[0])
		last := &tests[len(tests)-1]
		last.name, last.frames = id, []frame{{taglib, id, "\x01" + b("一人"), 0, ""}}
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s v2.%d", tt.name, tt.version), func(t *testing.T) {
			body, want := "", ""
			for i, f := range tt.frames {
				data, kept := f.data, f.data
				if i == 0 && tt.want != "" {
					kept = tt.want
				}
				if f.low != never && tt.version == 4 {
					data = unsyncLike(f.low, data)
				}
				body += string(appendFrame(nil, tt.version, []byte(f.id), 0, f.format, []byte(f.added+data)))
				want += string(appendFrame(nil, tt.version, []byte(f.id), 0, f.format&^frameFlagUnsync, []byte(f.added+kept)))
			}
			if low := tt.frames[0].low; low != never && tt.version == 3 {
				body = unsyncLike(low, body)
			}
			stderr := ""
			if tt.wantStderr != "" {
				stderr = "Warning: " + tt.wantStderr + "\n"
			}
			checkUnsync(t, makeTag(tt.version, tagFlagUnsync, body+strings.Repeat("\x00", 40))+testAudio, want, stderr)
		})
	}
}

func TestWrite_WithoutUnsyncFlag(t *testing.T) {
	for _, version := range []byte{3, 4} {
		frame := testFrame(version, "PRIV", "o\x00\xff\x00A")
		checkUnsync(t, makeTag(version, 0, frame+strings.Repeat("\x00", 40))+testAudio, frame, "")
	}
}

func TestReadFrameTexts(t *testing.T) {
	hi, png := utf16BE("Hi"), "\x89PNG"
	tests := []struct {
		name, id, data string
		wantText       string // the description and the texts, one per line
		want           textState
	}{
		{"several texts", "TIT2", "\x01" + hi + "\x00\x00" + hi + "\x00\x00", "Hi\nHi", textValid},
		{"BOM only on the first text", "TIT2", "\x01" + hi + "\x00\x00\x00H", "Hi\nH", textValid},
		{"no BOM", "TIT2", "\x01H\x00i\x00", "Hi", textImpossible},
		{"no BOM after an empty text", "TIT2", "\x01\xfe\xff\x00\x00H\x00", "\nH", textImpossible},
		{"BOM one byte too early", "TIT2", "\x02\x00\xfe\xff\x48", "þｈ", textDoubtful},
		{"thorn in a word", "TIT2", "\x01" + utf16BE("það"), "það", textValid},
		{"character that does not exist", "TIT2", "\x02\xff\x00", "\uFF00", textImpossible},
		{"another character that does not exist", "TIT2", "\x02\xff\xfe", "\uFFFE", textImpossible},
		{"last character that does not exist", "TIT2", "\x02\xff\xff", "\uFFFF", textImpossible},
		{"stray zero", "TIT2", "\x01" + hi + "\x00", "Hi", textStrayZero},
		{"half a character", "TIT2", "\x01" + hi + "N", "Hi", textDoubtful},
		{"half a surrogate pair", "TIT2", "\x01" + hi + "\xd8\x3c", "Hi\uFFFD", textDoubtful},
		{"invalid UTF-8", "TIT2", "\x03caf\xe9", "caf\xe9", textDoubtful},
		{"replacement character", "TIT2", "\x01" + utf16BE("人\uFFFD"), "人\uFFFD", textValid},
		{"replacement character in UTF-8", "TIT2", "\x03\uFFFD", "\uFFFD", textValid},
		{"lyrics with half a character", "SYLT", "\x02eng\x02\x01\x00\x00\xd8\x3c\x00\x00\x00\x00\x00\x01", "\n[00:00.001]\uFFFD", textDoubtful},
		{"lyrics with a replacement character", "SYLT", "\x02eng\x02\x01\x00\x00\xff\xfd\x00\x00\x00\x00\x00\x01", "\n[00:00.001]\uFFFD", textValid},
		{"little-endian lyrics with a replacement character", "SYLT", "\x01eng\x02\x01\xff\xfe\x00\x00\xff\xfe\xfd\xff\x00\x00\x00\x00\x00\x01", "\n[00:00.001]\uFFFD", textValid},
		{"UTF-8 lyrics with a replacement character", "SYLT", "\x03eng\x02\x01\x00\uFFFD\x00\x00\x00\x00\x01", "\n[00:00.001]\uFFFD", textValid},
		{"UTF-8 lyrics with half a character", "SYLT", "\x03eng\x02\x01\x00\xe9\x00\x00\x00\x00\x01", "\n[00:00.001]\xe9", textDoubtful},
		{"lyrics with line breaks", "SYLT", "\x03eng\x02\x01\x00\nOne\x00\x00\x00\x00\x01", "\n[00:00.001] One", textValid},
		{"comment with zeros at the end", "COMM", "\x03eng\x00Text\x00\x00", "\nText", textValid},
		{"comment with a stray zero", "COMM", "\x02eng\x00\x00\x00T\x00\x00\x00", "\nT", textStrayZero},
		{"comment with several values", "COMM", "\x03eng\x00Text\x00More", "\nText\nMore", textValid},
		{"terms of use", "USER", "\x03engText", "Text", textValid},
		{"terms of use without a text", "USER", "\x03eng", "", textValid},
		{"terms of use that are too short", "USER", "\x03en", "", textImpossible},
		{"lyrics without times", "USLT", "\x03eng\x00Text", "\nText", textValid},
		{"link with a UTF-16 URL", "WXXX", "\x01" + hi + "\x00\x00" + hi, "Hi\nHi", textValid},
		{"link with a UTF-16 URL and a Latin-1 description", "WXXX", "\x00Hi\x00" + hi, "Hi", textImpossible},
		{"comment without a description", "COMM", "\x03engText", "Text", textImpossible},
		{"field without a value", "TXXX", "\x03Name", "Name", textImpossible},
		{"field with a BOM only on the empty description", "TXXX", "\x01\xfe\xff\x00\x00\x00H", "\nH", textValid},
		{"lyrics with a BOM only on the empty description", "USLT", "\x01eng\xfe\xff\x00\x00\x00H", "\nH", textValid},
		{"comment that is too short", "COMM", "\x03en", "", textImpossible},
		{"link", "WXXX", "\x01" + hi + "\x00\x00http://example.com\x00", "Hi", textValid},
		{"link with other data", "WXXX", "\x01" + hi + "\x00\x00i\x00\x00http://example.com", "Hi", textImpossible},
		{"cover", "APIC", "\x01image/png\x00\x03" + hi + "\x00\x00" + png, "Hi", textValid},
		{"attached file", "GEOB", "\x03a/b\x00name\x00Hi\x00data", "name\nHi", textValid},
		{"attached file without a description", "GEOB", "\x03a/b\x00name\x00Hi", "name\nHi", textImpossible},
		{"lyrics", "SYLT", "\x03eng\x02\x01\x00One\x00\x00\x00\x00\x02Two\x00\x00\x00\x00\x01", "\n[00:00.002]One\n[00:00.001]Two", textValid},
		{"chords with times in MPEG frames", "SYLT", "\x03eng\x01\x06\x00C\x00\x00\x00\x00\x01", "\n[1]C", textValid},
		{"lyrics with a stray zero", "SYLT", "\x03eng\x02\x01\x00One\x00\x00\x00\x00\x01\x00", "\n[00:00.001]One", textStrayZero},
		{"lyrics with a line without a text", "SYLT", "\x03eng\x02\x01\x00\x00\x00\x00\x00\x01One\x00\x00\x00\x00\x02", "\n[00:00.002]One", textValid},
		{"lyrics without lines", "SYLT", "\x03eng\x02\x01\x00", "", textValid},
		{"lyrics that are cut off", "SYLT", "\x03eng\x02\x01\x00One\x00\x00\x00\x00\x01Tw", "\n[00:00.001]One", textDoubtful},
		{"lyrics that are too short", "SYLT", "\x03eng\x02", "", textImpossible},
		{"too many texts", "TIT2", "\x03" + strings.Repeat("a\x00", maxTexts+1), strings.Repeat("a\n", maxTexts-1) + "a", textImpossible},
		{"too many lines", "SYLT", "\x03eng\x02\x01\x00" + strings.Repeat("a\x00\x00\x00\x00\x01", maxTexts+1), "\n" + strings.Repeat("[00:00.001]a\n", maxTexts-1) + "[00:00.001]a", textValid},
		{"many zeros", "TIT2", "\x03a" + strings.Repeat("\x00", 1<<20), "a", textValid},
		{"unknown encoding", "TIT2", "\x04Hi", "", textImpossible},
		{"frame without a text", "PRIV", "\x03Hi", "", textImpossible},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readFrameTexts(tt.id, []byte(tt.data))
			text := got.text
			if strings.Contains("COMM USLT TXXX WXXX APIC GEOB SYLT", tt.id) {
				text = strings.TrimRight(got.description+"\n"+text, "\n")
			}
			if text != tt.wantText || got.state != tt.want {
				t.Errorf("readFrameTexts() = %.99q, %d, want %.99q, %d", text, got.state, tt.wantText, tt.want)
			}
		})
	}
}

func TestReadFrameTexts_WithoutContent(t *testing.T) {
	if got := readFrameTexts("TIT2", nil); got.state != textImpossible {
		t.Errorf("state = %d, want %d", got.state, textImpossible)
	}
}

func TestRemoveUnsync(t *testing.T) {
	for _, tt := range []struct {
		data, want string
		wantPlain  bool
	}{
		{"\xff\x00A", "\xffA", false},
		{"\xff\xe0\xff\x00", "\xff\xe0\xff\x00", true},
		{"\xffAB\xff\x00\x00", "\xffAB\xff\x00", false},
		{"\xff\x20\xff\x00\xdf", "\xff\x20\xff\x00\xdf", true},
		{"\xff\x00\x20\xff\xdf", "\xff\x00\x20\xff\xdf", true},
		{"\xff\x1f\xff\x00\x20", "\xff\x1f\xff\x20", false},
		{"\xffA\xff\x00\xe0", "\xffA\xff\xe0", false},
		{"\xffA\xff\x00", "\xffA\xff", false},
	} {
		if got, plain := removeUnsync([]byte(tt.data)); string(got) != tt.want || plain != tt.wantPlain {
			t.Errorf("removeUnsync(%q) = %q, %t, want %q, %t", tt.data, got, plain, tt.want, tt.wantPlain)
		}
	}
}

func TestIsPlainBigEndian(t *testing.T) {
	for _, tt := range []struct {
		version     byte
		id, data    string
		followsSpec bool
		want        bool
	}{
		{4, "TIT2", "\x01\xfe\xff\x00H", false, true},
		{4, "TIT2", "\x01\xfe\xff\x00H\x00", false, false},
		{4, "TIT2", "\x01\xfe\xff\x00\x00", false, false},
		{4, "TIT2", "\x01\xfe\xff\x00\xf7", false, true},
		{4, "TIT2", "\x01\xfe\xff\x00\xf8", false, false},
		{4, "TIT2", "\x01\xfe\xff\x00", false, false},
		{4, "TIT2", "\x00\xfe\xff\x00H", false, false},
		{4, "TIT2", "\x01Hi", false, false},
		{4, "TXXX", "\x01\xfe\xff\x00H\x00i\x00", false, true},
		{4, "TXXX", "\x01\xfe\xff\x00HN\x00", false, false},
		{4, "COMM", "\x01eng\xfe\xff\x00H\x00i\x00", false, true},
		{4, "GRP1", "\x01\xfe\xff\x00H\x00i", false, true},
		{4, "GRP1", "\x01\xfe\xff\x00H\x00", false, false},
		{4, "GRP1", "\x01\xfe\xff\x00H\x00", true, true},
		{3, "GRP1", "\x01\xfe\xff\x00H\x00", false, true},
		{4, "GRP1", "\x01\xfe\xff\x00H", false, false},
	} {
		if got := isPlainBigEndian([]byte(testFrame(tt.version, tt.id, tt.data)), tt.version, tt.followsSpec); got != tt.want {
			t.Errorf("isPlainBigEndian(v2.%d %s %q, %t) = %t", tt.version, tt.id, tt.data, tt.followsSpec, got)
		}
	}
}

func TestTimeOrder(t *testing.T) {
	var times timeOrder
	for _, ms := range []uint32{0, 0, 5, 5, 4, 0x1FFFFFFF, 0x20000000} {
		times.add(ms)
	}
	if times.forward != 5 || times.backward != 2 {
		t.Errorf("forward = %d, backward = %d, want 5 and 2", times.forward, times.backward)
	}
}

func TestCompareReadings_MissingFrame(t *testing.T) {
	frame := []byte(testFrame(4, "TIT2", "\x03Hi"))
	for _, readings := range [][2][]byte{{frame, nil}, {nil, frame}} {
		if got := compareReadings(readings[0], readings[1], 4); got.id != "" {
			t.Errorf("compareReadings(%q, %q) compared %s", readings[0], readings[1], got.id)
		}
	}
}

func TestUnclearLyrics(t *testing.T) {
	const warning = "Warning: SYLT can be \"[00:01.000]ÿ愀｢\" or \"[00:01.000]ÿaÿb\", using \"[00:01.000]ÿ愀｢\"\n"
	title := testFrame(4, "TIT2", "\x01"+unsyncLike(0x20, utf16BE("Ｂ倀")))
	unclear := testFrame(4, "SYLT", "\x02eng\x02\x01\x00\x00"+"\x00\xff\x00a\x00\xff\x00b\x00\x00"+"\x00\x00\x03\xe8")
	clearLyrics := testFrame(4, "SYLT", "\x03deu\x02\x01\x00Hallo\x00\x00\x00\x03\xe8")
	mp3Path, lrcPath := writeTestInput(t, makeTag(4, tagFlagUnsync, title+unclear+clearLyrics)+testAudio)
	const titleWarning = "Warning: TIT2 can be \"Ｂ倀\" or \"ÿ\\\"倀\", using \"Ｂ倀\"\n"
	for _, tt := range []struct {
		args       []string
		wantStdout string
		wantStderr string
	}{
		{[]string{"--lang", "eng", mp3Path}, "[00:01.000]ÿ愀｢\n", warning},
		{[]string{"--lang", "deu", mp3Path}, "[00:01.000]Hallo\n", ""},
		{[]string{"--list-languages", mp3Path}, "eng\ndeu\n", ""},
		{[]string{"--logging", "warning", "--lang", "eng", mp3Path, lrcPath}, getOutputPath(mp3Path) + "\n", titleWarning}, // replaces the unclear lyrics
		{[]string{"--logging", "warning", "--lang", "deu", mp3Path, lrcPath}, filepath.Join(filepath.Dir(mp3Path), automaticName(mp3Path, 1)) + "\n", titleWarning + warning},
	} {
		stdout, stderr, code := runCLI(t, tt.args...)
		if stdout != tt.wantStdout || stderr != tt.wantStderr || code != 0 {
			t.Errorf("%q: exit code = %d, stdout = %q, stderr = %q, want 0, %q and %q", tt.args, code, stdout, stderr, tt.wantStdout, tt.wantStderr)
		}
	}
}

// The lines are the same in both readings, so only writing has to warn about the description.
func TestUnclearDescription(t *testing.T) {
	lyrics := testFrame(4, "SYLT", "\x02eng\x02\x01\x00\xff\x00a\x00\xff\x00b\x00\x00"+"\x00H\x00i\x00\x00\x00\x00\x03\xe8")
	mp3Path, lrcPath := writeTestInput(t, makeTag(4, tagFlagUnsync, lyrics)+testAudio)
	if stdout, stderr, _ := runCLI(t, mp3Path); stdout != "[00:01.000]Hi\n" || stderr != "" {
		t.Errorf("read: stdout = %q, stderr = %q", stdout, stderr)
	}
	want := "Warning: the description of SYLT can be \"ÿ愀｢\" or \"ÿaÿb\", using \"ÿ愀｢\"\n"
	if _, stderr, _ := runCLI(t, "--logging", "warning", mp3Path, lrcPath); stderr != want {
		t.Errorf("write: stderr = %q, want %q", stderr, want)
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
