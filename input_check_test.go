package main

import (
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

func TestCheckMP3Input_Accepts(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"ID3 tag", string(minimalMP3Header)},
		{"no tag", "\xff\xfb\x90\x64\x00\x00\x00\x00\x00\x00"},
		{"junk before the first frame", "\x00\x00\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x64"},
		{"signature not at the start", "\x00RIFF\x00\x00\x00\x00"},
		{"shorter than a signature", "RIF"},
		{"empty", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "song.mp3")
			writeTestFile(t, path, tt.content)
			if err := checkMP3Input(path); err != nil {
				t.Errorf("checkMP3Input rejected the file: %v", err)
			}
		})
	}
}

func TestCheckMP3Input_LeavesPipeUnread(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.mp3")
	if err := exec.Command("mkfifo", path).Run(); err != nil {
		t.Skipf("mkfifo is not available: %v", err)
	}
	// Read-write mode opens the pipe without waiting for a second process.
	pipe, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("failed to open pipe: %v", err)
	}
	defer func() { _ = pipe.Close() }()
	if _, err := pipe.WriteString("RIFF\x24\x00\x00\x00"); err != nil {
		t.Fatalf("failed to write to pipe: %v", err)
	}

	if err := checkMP3Input(path); err != nil {
		t.Errorf("checkMP3Input read from the pipe: %v", err)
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
		{[]string{"/dev/stdin"}, "Language: eng\n[00:01.000] Hello\n"},
		{[]string{"--export", "/dev/stdin"}, "[00:01.000]Hello\n"},
		{[]string{"--lang", "eng", "-o", output, "/dev/stdin", lrcPath}, "Successfully added SYLT lyrics to MP3 file\n"},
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
