package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestParseCommand(t *testing.T) {
	const paths = "a.mp3 a.lrc"
	tests := []struct {
		args       string
		wantPaths  string
		lang       string
		output     string
		wantsPlain bool
	}{
		{"a.mp3 a.lrc", paths, "", "", false},
		{"--lang eng -o out --with-plain-text a.mp3 a.lrc", paths, "eng", "out", true},
		{"a.mp3 --lang ENG a.lrc --output=out", paths, "eng", "out", false},
		{"a.mp3 a.lrc --with-plain-text -o out", paths, "", "out", true},
		{"--lang eng a.mp3 --lang ENG a.lrc -o out --output out", paths, "eng", "out", false},
		{"a.mp3 -", "a.mp3 -", "", "", false},
		{"-o - - a.lrc", "- a.lrc", "", "-", false},
		{"--lang eng -- -o --lang", "-o --lang", "eng", "", false},
		{"a.mp3 -- -o", "a.mp3 -o", "", "", false},
		{"-o --lang a.mp3", "a.mp3", "", "--lang", false},
	}
	for _, tt := range tests {
		c, err := parseCommand(strings.Fields(tt.args))
		if err != nil {
			t.Errorf("%s: %v", tt.args, err)
			continue
		}
		if !slices.Equal(c.paths, strings.Fields(tt.wantPaths)) || c.lang.value != tt.lang || c.output.value != tt.output || c.plainText.on() != tt.wantsPlain {
			t.Errorf("%s: paths = %q, lang = %q, output = %q, plain text = %v", tt.args, c.paths, c.lang.value, c.output.value, c.plainText.on())
		}
	}
}

// The rules come from "Invalid combinations" in USAGE.md.
func TestInvalidCommands(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	dir := filepath.Dir(mp3Path)
	folder, notes, pipe := filepath.Join(dir, "folder"), filepath.Join(dir, "notes.mp3"), filepath.Join(dir, "pipe.mp3")
	if err := os.Mkdir(folder, 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, notes, "ID3 tags, my notes")
	taggedFLAC := filepath.Join(dir, "flac.mp3")
	writeTestFile(t, taggedFLAC, "ID3\x02\x00\x00\x00\x00\x00\x03abcfLaC\x00\x00\x00\x22")
	if runtime.GOOS == "windows" {
		writeTestFile(t, pipe, "text")
	} else {
		makePipe(t, pipe)
	}
	damaged, largeTag := filepath.Join(dir, "damaged.mp3"), "ID3\x04\x00\x00\xff\xff\xff\xff"+strings.Repeat("\x00", audioProbeSize)+testAudio
	writeTestFile(t, damaged, largeTag)
	broken := filepath.Join(dir, "broken.mp3")
	outputPathLink(t, os.Symlink, "missing", broken)

	tests := []struct {
		want string
		args []string
	}{
		{"no file or folder given", []string{"--logging", "error"}},
		{"at most two paths", []string{mp3Path, lrcPath, lrcPath}},
		{`already has the value "eng"`, []string{"--lang", "eng", mp3Path, lrcPath, "--lang", "jpn"}},
		{`option --output: the option already has the value "a.mp3"`, []string{"-o", "a.mp3", "--output", "b.mp3", mp3Path, lrcPath}},
		{`already has the value "true"`, []string{"--with-plain-text", "--with-plain-text=false", mp3Path, lrcPath}},
		{"missing value for option: -o", []string{mp3Path, lrcPath, "-o"}},
		{"missing value for option: --lang", []string{mp3Path, lrcPath, "--lang"}},
		{"option -o: the value is empty", []string{"-o", "", mp3Path, lrcPath}},
		{"option --lang: the value is empty", []string{"--lang=", mp3Path, lrcPath}},
		{"language code must be", []string{"--lang", "en", mp3Path}},
		{`invalid value "maybe" for --with-plain-text: it takes no value`, []string{"--with-plain-text=maybe", mp3Path, lrcPath}},
		{"unknown option: --in-place", []string{"--in-place", mp3Path, lrcPath}},
		{"--list-languages and --lang", []string{"--list-languages", "--lang", "eng", mp3Path}},
		{"--list-languages only works", []string{"--list-languages", mp3Path, lrcPath}},
		{"--list-languages only works", []string{"--list-languages", folder}},
		{"only work with a folder", []string{"-r", mp3Path}},
		{"only work with a folder", []string{"--parallel", "2", mp3Path, lrcPath}},
		{"only work with a folder", []string{"--yes", mp3Path, lrcPath}},
		{"only work with a folder", []string{"--max-depth", "2", "-"}},
		{"folder not found: " + filepath.Join(dir, "Tagged"), []string{"-r", filepath.Join(dir, "Tagged")}},
		{"--max-depth needs -r", []string{"--max-depth", "2", folder}},
		{"option --max-depth: must be a number of at least 1", []string{"-r", "--max-depth", "0", folder}},
		{"option --parallel: must be a number from 1 to 64", []string{"--parallel", "65", folder}},
		{"option --parallel: must be a number from 1 to 64", []string{"--parallel", "many", folder}},
		{"unknown option: -ry", []string{"-ry", folder}},
		{"-o only applies to writing", []string{"-o", filepath.Join(dir, "new.mp3"), mp3Path}},
		{"--with-plain-text only applies to writing", []string{"--with-plain-text", mp3Path}},
		{"must be an existing folder", []string{"-o", filepath.Join(dir, "new.mp3"), folder}},
		{"must be an existing folder", []string{"-o", mp3Path, folder}},
		{"must be an existing folder", []string{"-o", "-", folder}},
		{"output folder not found: " + filepath.Join(dir, "Tagged"), []string{"-o", filepath.Join(dir, "Tagged"), mp3Path, lrcPath}},
		{"output folder not found: " + filepath.Join(dir, "missing"), []string{"-o", filepath.Join(dir, "missing", "new.mp3"), mp3Path, lrcPath}},
		{"output folder not found: " + mp3Path, []string{"-o", filepath.Join(mp3Path, "new.mp3"), mp3Path, lrcPath}},
		{"a folder cannot have a second path", []string{folder, lrcPath}},
		{"cannot both come from stdin", []string{"-", "-"}},
		{"a song from stdin has no name", []string{"-", lrcPath}},
		{"a song from stdin has no name", []string{"-o", folder, "-", lrcPath}},
		{"is not an MP3 file: " + lrcPath, []string{"-o", lrcPath, mp3Path, lrcPath}},
		{"is not an MP3 file: " + notes, []string{"-o", notes, mp3Path, lrcPath}},
		{"is not an MP3 file: " + taggedFLAC, []string{"-o", taggedFLAC, mp3Path, lrcPath}},
		{"its ID3 tag is damaged", []string{"-o", damaged, mp3Path, lrcPath}},
		{broken, []string{"-o", broken, mp3Path, lrcPath}},
		{pipe, []string{"-o", pipe, mp3Path, lrcPath}},
	}
	for _, tt := range tests {
		stdout, stderr, code := runCLI(t, tt.args...)
		if stdout != "" || !strings.HasPrefix(stderr, "Error: ") || !strings.Contains(stderr, tt.want) || !strings.HasSuffix(stderr, helpHint+"\n") || code != exitError {
			t.Errorf("%q: stdout = %q, stderr = %q, exit code = %d, want an error with %q", tt.args, stdout, stderr, code, tt.want)
		}
	}
	checkContent(t, mp3Path, testAudio)
	checkContent(t, lrcPath, testLRC)
	checkContent(t, notes, "ID3 tags, my notes")
	checkContent(t, damaged, largeTag)
	checkDir(t, dir, "broken.mp3", "damaged.mp3", "flac.mp3", "folder", "notes.mp3", "pipe.mp3", "song.lrc", "song.mp3")
	checkDir(t, folder)
}

func TestOutputWithoutPermission(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("permissions do not apply")
	}
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	locked := filepath.Join(t.TempDir(), "locked.mp3")
	writeTestFile(t, locked, testAudio)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	want := "Error: the output exists, but cannot be read: open " + locked + ": permission denied\n" + helpHint + "\n"
	if _, stderr, code := runCLI(t, "-o", locked, mp3Path, lrcPath); stderr != want || code != exitError {
		t.Errorf("stderr = %q, exit code = %d, want %q", stderr, code, want)
	}
}

func TestHyphenIsNeverAFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "-"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := cliCommand("-")
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(makeTag(4, 0, testSYLTFrame)+testAudio)
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "[00:01.000]Hello\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestSpellingsOfHelp(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	for arg, want := range map[string]string{"-help": "Usage:", "--h": "Usage:", "--help=true": "Usage:", "-version": "go-sylt version", "--version=true": "go-sylt version"} {
		if stdout, stderr, code := runCLI(t, arg, mp3Path, lrcPath); !strings.Contains(stdout, want) || stderr != "" || code != 0 {
			t.Errorf("%s: stdout = %q, stderr = %q, exit code = %d", arg, stdout, stderr, code)
		}
	}
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestHelpWinsOverErrors(t *testing.T) {
	for _, args := range [][]string{{"--nope", "--help"}, {"-h", "a", "b", "c"}, {"--version", "--help"}} {
		if stdout, stderr, code := runCLI(t, args...); !strings.Contains(stdout, "Usage:") || stderr != "" || code != 0 {
			t.Errorf("%q: stdout = %q, stderr = %q, exit code = %d", args, stdout, stderr, code)
		}
	}
	if _, stderr, code := runCLI(t, "--", "--help"); !strings.Contains(stderr, "not found: --help") || code != exitError {
		t.Errorf("file with the name --help: stderr = %q, exit code = %d", stderr, code)
	}
}

func TestWrongOrder(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, makeTag(4, 0, "")+testAudio)
	untagged := filepath.Join(filepath.Dir(mp3Path), "untagged")
	writeTestFile(t, untagged, testAudio)
	for _, song := range []string{mp3Path, untagged} {
		if _, stderr, code := runCLI(t, lrcPath, song); !strings.Contains(stderr, "is an MP3 file, but the lyrics must come after the song") || code != exitError {
			t.Errorf("stderr = %q, exit code = %d", stderr, code)
		}
	}
}

func TestListLanguages(t *testing.T) {
	eng, zho := syltFrame("ENG", LyricEntry{"Hello", 1000}), syltFrame("zho", LyricEntry{"你好", 1000})
	unknown := syltFrame("\x00\x00\x00", LyricEntry{"?", 1000})
	chords := strings.Replace(eng, "ENG\x02\x01", "fra\x02\x05", 1)
	badTime := strings.Replace(eng, "ENG\x02", "jpn\x01", 1)
	for frames, want := range map[string]struct {
		stdout string
		code   int
	}{
		zho + eng + zho:  {"zho\neng\n", 0},
		unknown + chords: {"und\n", 0},
		eng + badTime:    {"eng\n", exitIncomplete},
		badTime:          {"", exitError},
		chords:           {"", exitNoLyrics},
		"":               {"", exitNoLyrics},
	} {
		stdout, stderr, code := runCLI(t, "--list-languages", writeTestMP3(t, makeTag(4, 0, frames)+testAudio))
		if stdout != want.stdout || code != want.code {
			t.Errorf("%q: stdout = %q, exit code = %d, want %q and %d (stderr: %q)", frames, stdout, code, want.stdout, want.code, stderr)
		}
	}
}
