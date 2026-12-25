package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write %s: %v", path, err)
	}
}

func TestProcessFiles_RejectsOtherFormats(t *testing.T) {
	tests := []struct {
		name   string
		file   string
		head   string
		format string
	}{
		{"wav", "song.wav", "RIFF\x24\x00\x00\x00WAVEfmt ", "WAV"},
		{"flac", "song.flac", "fLaC\x00\x00\x00\x22", "FLAC"},
		{"ogg", "song.ogg", "OggS\x00\x02\x00\x00", "Ogg"},
		{"m4a", "song.m4a", "\x00\x00\x00\x1cftypM4A ", "M4A"},
		{"wav named mp3", "song.mp3", "RIFF\x24\x00\x00\x00WAVEfmt ", "WAV"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			input := filepath.Join(dir, tt.file)
			lyrics := filepath.Join(dir, "song.lrc")
			output := getOutputPath(input)
			writeTestFile(t, input, tt.head+strings.Repeat("\x00", 64))
			writeTestFile(t, lyrics, "[00:01.00]Hello")

			err := processFiles(input, lyrics, options{lang: "eng"})
			if err == nil {
				t.Fatal("processFiles succeeded; want an error")
			}
			if msg := err.Error(); !strings.Contains(msg, "not an MP3 file") || !strings.Contains(msg, tt.format) {
				t.Errorf("error = %q, want it to say \"not an MP3 file\" and name %q", msg, tt.format)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Errorf("output file exists after rejection (stat error: %v)", err)
			}

			writeTestFile(t, output, "existing output")
			if err := processFiles(input, lyrics, options{lang: "eng"}); err == nil {
				t.Fatal("processFiles succeeded with an existing output; want an error")
			}
			if got, err := os.ReadFile(output); err != nil || string(got) != "existing output" {
				t.Errorf("existing output = %q (error: %v), want it unchanged", got, err)
			}
		})
	}
}

func TestProcessFiles_DirectoryInput(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "song.mp3")
	if err := os.Mkdir(input, 0755); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	lyrics := filepath.Join(dir, "song.lrc")
	writeTestFile(t, lyrics, "[00:01.00]Hello")
	output := getOutputPath(input)
	writeTestFile(t, output, "existing output")

	if err := processFiles(input, lyrics, options{lang: "eng"}); err == nil {
		t.Fatal("processFiles succeeded on a directory; want an error")
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "existing output" {
		t.Errorf("existing output = %q (error: %v), want it unchanged", got, err)
	}
}

func TestCheckAudio(t *testing.T) {
	const frame = "\xff\xfb\x90\x64" // 417 bytes
	twoFrames := frame + strings.Repeat("\x00", 413) + frame
	tests := []struct {
		name     string
		content  string
		untagged bool // whether the file is accepted
		tagged   bool // whether it is accepted after an ID3 tag
	}{
		{"one frame", frame, true, true},
		{"two frames", twoFrames, true, true},
		{"two frames with padding in the first", "\xff\xfb\x92\x64" + strings.Repeat("\x00", 414) + frame, true, true},
		{"junk before the first frame", "\x00junk" + twoFrames, true, true},
		{"MPEG 2 frames", "\xff\xf3\x90\x00" + strings.Repeat("\x00", 257) + "\xff\xf3\x90\x00", true, true},
		{"MPEG 2.5 frames", "\xff\xe3\x90\x00" + strings.Repeat("\x00", 518) + "\xff\xe3\x90\x00", true, true},
		{"second frame in the wrong place", "x" + frame + strings.Repeat("\x00", 412) + frame, false, true},
		{"frame too late", strings.Repeat("\x00", audioProbeSize) + twoFrames, false, true},
		{"no frame", "\x00\x00\x00\x00", false, true},
		{"empty", "", false, true},
		{"too short", "\xff", false, true},
		{"reserved version", "\xff\xeb\x90\x00", false, true},
		{"Layer II", "\xff\xfd\x90\x00", false, true},
		{"reserved sample rate", "\xff\xfb\x9c\x00", false, true},
		{"invalid bitrate", "\xff\xfb\xf0\x00", false, true},
		{"JPEG", "\xff\xd8\xff\xe0", false, true},
		{"UTF-16 text", "\xff\xfea\x00", false, true},
		{"signature not at the start", "\x00RIFF\x00\x00\x00\x00", false, true},
		{"AIFF", "FORM\x00\x00\x00\x04AIFF", false, false},
		{"WMA", "\x30\x26\xb2\x75\x8e\x66", false, false},
		{"AAC", "\xff\xf1\x50\x80", false, false},
		{"AAC in MPEG 2", "\xff\xf8\x50\x80", false, false},
		{"FLAC", "fLaC\x00\x00\x00\x22", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, prefix := range []string{"", makeTag(4, 0, "")} {
				tag, audio, err := parseTag(strings.NewReader(prefix + tt.content))
				if err != nil {
					t.Fatal(err)
				}
				want := tt.untagged
				if prefix != "" {
					want = tt.tagged
				}
				if err := checkAudio("song.mp3", tag, audio); (err == nil) != want {
					t.Errorf("with a tag: %v, error = %v, want accepted: %v", prefix != "", err, want)
				}
				if rest, err := io.ReadAll(audio); err != nil || string(rest) != tt.content {
					t.Errorf("with a tag: %v, the check changed the audio: %d bytes left, %v", prefix != "", len(rest), err)
				}
			}
		})
	}
}

func TestStandardInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no /dev/stdin")
	}
	const title = "TIT2\x00\x00\x00\x06\x00\x00\x03Title"
	mp3Path, lrcPath := writeTestInput(t, makeTag(4, 0, title+testSYLTFrame)+testAudio)
	output := filepath.Join(t.TempDir(), "new.mp3")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"/dev/stdin"}, "[00:01.000]Hello\n"},
		{[]string{"-"}, "[00:01.000]Hello\n"},
		{[]string{"--logging", "none", "-o", "-", "-", lrcPath}, makeTag(4, 0, title+testSYLTFrame+strings.Replace(testSYLTFrame, "eng", "und", 1)+strings.Repeat("\x00", id3PaddingBytes)) + testAudio},
		{[]string{"--logging", "error", "--lang", "eng", "-o", output, "/dev/stdin", lrcPath}, output + "\n"},
	} {
		stdin, err := os.Open(mp3Path)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], tt.args...)
		cmd.Env = append(os.Environ(), "GO_SYLT_TEST_MAIN=1")
		cmd.Stdin = stdin
		out, err := cmd.CombinedOutput()
		_ = stdin.Close()
		if err != nil || string(out) != tt.want {
			t.Errorf("%q: %q, %v, want %q", tt.args, out, err, tt.want)
		}
	}
	checkContent(t, output, makeTag(4, 0, title+testSYLTFrame+strings.Repeat("\x00", id3PaddingBytes))+testAudio)
}
