package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// exportFrame returns a whole ID3v2.4 SYLT frame.
func exportFrame(lang string, entries ...LyricEntry) string {
	return string(appendFrame(nil, 4, []byte("SYLT"), 0, 0, buildSYLT(entries, lang)))
}

func exportTestMP3(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "song.mp3")
	writeTestFile(t, path, content)
	return path
}

func TestExport_RoundTrip(t *testing.T) {
	inputs := map[string]string{
		"song.lrc": "[ar:Name]\n[offset:+100]\n[00:01.10][00:05.10]世界 🎵\r\n[00:02.10]<00:02.10>two  <00:02.50>words\n[00:03.10][Chorus] at [12:30] I <3 you\n[125:00.123]Late\n[71582:47.395]End",
		"song.srt": "1\n00:00:01,001 --> 00:00:02,000\n<i>你好</i>\nsecond line\n\n2\n01:40:00,999 --> 01:41:00,000\n[Music] 😀\n",
		"song.vtt": "WEBVTT\n\n00:01.001 --> 00:02.000\n<v Bob>Rock &amp; &lt;b&gt;roll\n\n100:00:00.000 --> 100:00:01.000\n終わり\n",
	}
	for _, version := range []byte{3, 4} {
		for name, content := range inputs {
			version, name, content := version, name, content
			t.Run(fmt.Sprintf("%s in ID3v2.%d", name, version), func(t *testing.T) {
				t.Parallel()
				mp3Path := exportTestMP3(t, makeTag(version, 0, "TIT2\x00\x00\x00\x06\x00\x00\x00Title")+testAudio)
				dir := filepath.Dir(mp3Path)
				lyricsPath, lrcPath, outputPath := filepath.Join(dir, name), filepath.Join(dir, "export.LRC"), getOutputPath(mp3Path)
				writeTestFile(t, lyricsPath, content)
				if err := processFiles(mp3Path, lyricsPath, options{lang: "zho"}); err != nil {
					t.Fatal(err)
				}
				want, err := os.ReadFile(outputPath)
				if err != nil {
					t.Fatal(err)
				}

				stdout, stderr, code := runCLI(t, "--export", outputPath, lrcPath)
				if code != 0 || stderr != "" || strings.Count(stdout, "\n") != 1 || !strings.Contains(stdout, lrcPath) {
					t.Fatalf("export: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
				}
				if err := processFiles(mp3Path, lrcPath, options{lang: "zho"}); err != nil {
					t.Fatal(err)
				}
				checkContent(t, outputPath, string(want))
			})
		}
	}
}

func TestExport_SelectsFrame(t *testing.T) {
	var (
		eng     = exportFrame("eng", LyricEntry{"Hello", 1000})
		engNew  = exportFrame("ENG", LyricEntry{"Hello again", 1000})
		zho     = exportFrame("zho", LyricEntry{"你好", 1000})
		empty   = exportFrame("fra")
		blank   = exportFrame("fra", LyricEntry{"\n", 1000})
		badTime = strings.Replace(eng, "eng\x02", "eng\x01", 1)
	)
	const engLRC, engNewLRC, zhoLRC = "[00:01.000]Hello\n", "[00:01.000]Hello again\n", "[00:01.000]你好\n"

	tests := []struct {
		name       string
		frames     string
		options    []string
		wantStdout string
		wantStderr []string // nil if stderr must be empty
	}{
		{"only language", zho, nil, zhoLRC, nil},
		{"only language is not the default", zho, []string{"--lang", "und"}, "", []string{`"und"`, "zho"}},
		{"several languages", eng + zho, nil, "", []string{"--lang", "eng, zho"}},
		{"chosen language", eng + zho, []string{"--lang", "ZHO"}, zhoLRC, nil},
		{"missing language", eng + zho, []string{"--lang", "jpn"}, "", []string{`no lyrics found in language "jpn"`, "eng, zho"}},
		{"language that cannot be read", badTime + zho, []string{"--lang", "eng"}, "", []string{"Error: skipped SYLT frame 1", "cannot be read"}},
		{"another language that cannot be read", badTime + zho, []string{"--lang", "zho"}, zhoLRC, []string{"Warning: skipped SYLT frame 1"}},
		{"empty language", eng, []string{"--lang", ""}, "", []string{`""`, "eng"}},
		{"same language twice", eng + engNew, nil, engNewLRC, []string{"Warning", "2 SYLT frames", "eng"}},
		{"same language twice with another one", eng + zho + engNew, []string{"--lang", "eng"}, engNewLRC, []string{"Warning", "2 SYLT frames"}},
		{"one frame of another language twice", eng + zho + engNew, []string{"--lang", "zho"}, zhoLRC, nil},
		{"frames that cannot be read", badTime + zho + empty + blank, nil, zhoLRC, []string{"Error: skipped SYLT frame 1: unsupported timestamp", "Warning: skipped SYLT frame 3", "frame 4: it has no text"}},
		{"no frame can be read", badTime, nil, "", []string{"Error: skipped SYLT frame 1", "cannot be read"}},
		{"no frame", "", nil, "", []string{"no lyrics found"}},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mp3Path := exportTestMP3(t, makeTag(4, 0, tt.frames)+testAudio)
			stdout, stderr, code := runCLI(t, append(tt.options, "--export", mp3Path)...)
			wantCode := 0
			switch {
			case strings.Contains(stderr, "no lyrics found"):
				wantCode = exitNoLyrics
			case tt.wantStdout == "":
				wantCode = exitError
			case strings.Contains(stderr, "Error: "):
				wantCode = exitIncomplete
			}
			if code != wantCode {
				t.Errorf("exit code = %d, want %d", code, wantCode)
			}
			if stdout != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout, tt.wantStdout)
			}
			if tt.wantStderr == nil && stderr != "" {
				t.Errorf("stderr = %q, want nothing", stderr)
			}
			for _, want := range tt.wantStderr {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %q, want it to contain %q", stderr, want)
				}
			}
		})
	}
}

func TestExport_UnsynchronisedTag(t *testing.T) {
	frame := strings.ReplaceAll(testSYLTFrameV23, "\xff\xfe", "\xff\x00\xfe")
	mp3Path := exportTestMP3(t, makeTag(3, tagFlagUnsync, frame)+testAudio)
	if stdout, stderr, _ := runCLI(t, "--export", mp3Path); stdout != "[00:01.000]Hello\n" || stderr != "" {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}
}

func TestExport_Arguments(t *testing.T) {
	mp3Path := exportTestMP3(t, makeTag(4, 0, testSYLTFrame)+testAudio)
	flac := filepath.Join(filepath.Dir(mp3Path), "song.flac")
	writeTestFile(t, flac, "fLaC\x00\x00\x00\x22")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no file", nil, helpHint},
		{"three files", []string{mp3Path, "a.lrc", "b.lrc"}, helpHint},
		{"missing MP3 file", []string{mp3Path + "x"}, "failed to open MP3 file"},
		{"not an MP3 file", []string{flac}, "FLAC"},
		{"wrong extension", []string{mp3Path, mp3Path}, ".lrc"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := runCLI(t, append([]string{"--export"}, tt.args...)...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, tt.want) {
				t.Errorf("code = %d, stdout = %q, stderr = %q, want code 1 and %q", code, stdout, stderr, tt.want)
			}
		})
	}
}

func TestCleanEntries(t *testing.T) {
	tests := []struct {
		name       string
		entries    []LyricEntry
		want       []LyricEntry
		wantJoined bool
	}{
		{"spaces and inner line breaks", []LyricEntry{{" One ", 1}, {"two \r\n\r\n lines", 2}, {"a\rb  c", 3}}, []LyricEntry{{"One", 1}, {"two lines", 2}, {"a b  c", 3}}, false},
		{"line break before each line", []LyricEntry{{"\nOne", 1}, {"\r\nTwo", 2}, {" \r\n", 3}, {"\n Three", 4}}, []LyricEntry{{"One", 1}, {"Two", 2}, {"Three", 4}}, false},
		{"line break only before the first line", []LyricEntry{{"\nOne", 1}, {"Two", 2}}, []LyricEntry{{"One", 1}, {"Two", 2}}, false},
		{"line break after each line", []LyricEntry{{"One\n", 1}, {"Two\n", 2}}, []LyricEntry{{"One", 1}, {"Two", 2}}, false},
		{"syllables", []LyricEntry{{"\nHel", 1}, {"lo", 2}, {" world", 3}, {"\nNew", 4}, {" line", 5}}, []LyricEntry{{"Hello world", 1}, {"New line", 4}}, true},
		{"syllables without a first line break", []LyricEntry{{"Hel", 1}, {"lo", 2}, {"\nNew", 3}}, []LyricEntry{{"Hello", 1}, {"New", 3}}, true},
		{"syllables with a line break after each line", []LyricEntry{{"Hel", 1}, {"lo", 2}, {" world\n", 3}, {"New", 4}, {" line", 5}}, []LyricEntry{{"Hello world", 1}, {"New line", 4}}, true},
		{"syllables with a line break in its own entry", []LyricEntry{{"\nHel", 1}, {"lo", 2}, {"\n", 3}, {"New", 4}, {"\nLast", 5}}, []LyricEntry{{"Hello", 1}, {"New", 4}, {"Last", 5}}, true},
		{"syllables after a space", []LyricEntry{{"\n ", 1}, {"Hel", 2}, {"lo", 3}, {"\nNew", 4}}, []LyricEntry{{"Hello", 2}, {"New", 4}}, true},
		{"lines with an empty entry between them", []LyricEntry{{"One", 1}, {"Two", 2}, {"\n", 3}, {"Three", 4}}, []LyricEntry{{"One", 1}, {"Two", 2}, {"Three", 4}}, false},
		{"lines with an empty entry at the end", []LyricEntry{{"One", 1}, {"Two", 2}, {"\n", 3}}, []LyricEntry{{"One", 1}, {"Two", 2}}, false},
		{"line break after each line and an empty entry", []LyricEntry{{"One\n", 1}, {"\n", 2}, {"Two\n", 3}, {"Three\n", 4}}, []LyricEntry{{"One", 1}, {"Two", 3}, {"Three", 4}}, false},
		{"line break only after the last line", []LyricEntry{{"One", 1}, {"Two", 2}, {"Three\n", 3}}, []LyricEntry{{"One", 1}, {"Two", 2}, {"Three", 3}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, joined := cleanEntries(tt.entries)
			if !slices.Equal(got, tt.want) || joined != tt.wantJoined {
				t.Errorf("cleanEntries() = %q, %v, want %q, %v", got, joined, tt.want, tt.wantJoined)
			}
		})
	}
}

func TestExport_TimedByWord(t *testing.T) {
	mp3Path := exportTestMP3(t, makeTag(4, 0,
		exportFrame("eng", LyricEntry{"\nHel", 1000}, LyricEntry{"lo", 1500}, LyricEntry{"\nWorld", 2000})+
			exportFrame("zho", LyricEntry{"\n你好", 1000}, LyricEntry{"\n世界", 2000}))+testAudio)
	stdout, stderr, _ := runCLI(t, "--lang", "eng", "--export", mp3Path)
	if stdout != "[00:01.000]Hello\n[00:02.000]World\n" || !strings.HasPrefix(stderr, "Warning: the lyrics are timed by word") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("eng: stdout = %q, stderr = %q", stdout, stderr)
	}
	stdout, stderr, _ = runCLI(t, "--lang", "zho", "--export", mp3Path)
	if stdout != "[00:01.000]你好\n[00:02.000]世界\n" || stderr != "" {
		t.Errorf("zho: stdout = %q, stderr = %q", stdout, stderr)
	}
}

func TestExport_FrameFlags(t *testing.T) {
	const lrc = "[00:01.000]Hello\n"
	tests := []struct {
		name       string
		version    byte
		format     byte
		extra      string
		wantStdout string
		wantStderr string
	}{
		{"v2.4 data length", 4, 0x01, "\x00\x00\x00\x11", lrc, ""},
		{"v2.4 group", 4, 0x40, "\x80", lrc, ""},
		{"v2.4 group and data length", 4, 0x41, "\x80\x00\x00\x00\x11", lrc, ""},
		{"v2.3 group", 3, 0x20, "\x80", lrc, ""},
		{"v2.4 compressed", 4, 0x09, "\x00\x00\x00\x11", "", "the frame is compressed"},
		{"v2.3 compressed", 3, 0x80, "\x00\x00\x00\x11", "", "the frame is compressed"},
		{"v2.4 encrypted", 4, 0x04, "\x80", "", "the frame is encrypted"},
		{"v2.3 encrypted", 3, 0x40, "\x80", "", "the frame is encrypted"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			frame := appendFrame(nil, tt.version, []byte("SYLT"), 0, tt.format, append([]byte(tt.extra), buildSYLT([]LyricEntry{{"Hello", 1000}}, "eng")...))
			mp3Path := exportTestMP3(t, makeTag(tt.version, 0, string(frame))+testAudio)
			stdout, stderr, _ := runCLI(t, "--export", mp3Path)
			if stdout != tt.wantStdout || !strings.Contains(stderr, tt.wantStderr) || (tt.wantStderr == "") != (stderr == "") {
				t.Errorf("stdout = %q, stderr = %q, want %q and %q", stdout, stderr, tt.wantStdout, tt.wantStderr)
			}
		})
	}
}

func TestExport_WarnsAboutChangedLines(t *testing.T) {
	mp3Path := exportTestMP3(t, makeTag(4, 0, exportFrame("eng",
		LyricEntry{"[3:16] John", 0},
		LyricEntry{"a <00:12.50> b", 1000},
		LyricEntry{"[00:12.50] again", 2000},
		LyricEntry{"<00:12.50>", 3000},
		LyricEntry{"[99999:00.00]too late", 4000},
		LyricEntry{"caf\xe9", 5000},
		LyricEntry{"Late", 6000000},
	)))
	want := "[00:00.000][3:16] John\n[00:01.000]a <00:12.50> b\n[00:02.000][00:12.50] again\n[00:03.000]<00:12.50>\n[00:04.000][99999:00.00]too late\n[00:05.000]caf\uFFFD\n[100:00.000]Late\n"
	stdout, stderr, code := runCLI(t, "--export", mp3Path)
	if code != 0 || stdout != want {
		t.Errorf("code = %d, stdout = %q, want %q", code, stdout, want)
	}
	if !strings.HasPrefix(stderr, "Warning: 5 line(s)") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("stderr = %q, want one warning about 5 lines", stderr)
	}
}

func TestWriteLRC_Failures(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "song.lrc")
	writeTestFile(t, existing, "keep")
	for path, want := range map[string]string{
		existing: "already exists",
		filepath.Join(dir, "missing", "song.lrc"): "failed to create LRC file",
		filepath.Join(dir, "song.txt"):            "only be exported to a .lrc file",
	} {
		if err := writeLRC(path, "new"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("writeLRC(%s) error = %v, want it to contain %q", path, err, want)
		}
	}
	checkContent(t, existing, "keep")
	checkDir(t, dir, "song.lrc")
}

func TestExport_RemovesPartialFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs ulimit")
	}
	mp3Path := exportTestMP3(t, makeTag(4, 0, exportFrame("eng", LyricEntry{strings.Repeat("a", 5000), 0})))
	lrcPath := filepath.Join(filepath.Dir(mp3Path), "song.lrc")
	// The limit makes the write stop after the first 512 or 1024 bytes.
	cmd := exec.Command("sh", "-c", `ulimit -f 1 && exec "$0" "$@"`, os.Args[0], "--export", mp3Path, lrcPath)
	cmd.Env = append(os.Environ(), "GO_SYLT_TEST_MAIN=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "failed to write LRC file") {
		t.Errorf("error = %v, output = %q", err, out)
	}
	checkDir(t, filepath.Dir(mp3Path), "song.mp3")
}
