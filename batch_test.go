package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// batchFolder creates a folder with the given files. MP3 files get test audio, and lyrics files get their own name as the lyrics.
func batchFolder(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		content := testAudio
		switch strings.ToLower(filepath.Ext(name)) {
		case ".lrc":
			content = "[00:01.00]" + name
		case ".srt", ".vtt":
			content = "1\n00:00:01.000 --> 00:00:02.000\n" + name + "\n"
		}
		writeTestFile(t, filepath.Join(dir, name), content)
	}
	return dir
}

func checkBatch(t *testing.T, dir, wantStdout, wantStderr string, wantCode int) {
	t.Helper()
	stdout, stderr, code := runCLI(t, "--lang", "ENG", "--batch", dir)
	if stdout != wantStdout {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, wantStdout)
	}
	if stderr != wantStderr {
		t.Errorf("stderr:\n%s\nwant:\n%s", stderr, wantStderr)
	}
	if code != wantCode {
		t.Errorf("exit code = %d, want %d", code, wantCode)
	}
}

func checkBatchLyrics(t *testing.T, dir, song, want string) {
	t.Helper()
	stdout, stderr, _ := runCLI(t, getOutputPath(filepath.Join(dir, song)))
	if want = "Language: eng\n[00:01.000] " + want + "\n"; stdout != want {
		t.Errorf("output of %s shows %q %q, want %q", song, stdout, stderr, want)
	}
}

func TestBatch(t *testing.T) {
	dir := batchFolder(t,
		"-it's one.mp3", "-it's one.lrc",
		"...dots.mp3", "...dots.lrc",
		".hidden.mp3",
		"._all.mp3", "._all.lrc",
		"all.mp3", "all.lrc", "all.srt", "all.vtt",
		"bad lyrics.mp3",
		"bad song.mp3", "bad song.lrc",
		"cover.jpg",
		"none.mp3",
		"old - sylt.mp3", "old - sylt.lrc",
		"two.mp3", "two.srt", "two.vtt",
		"upper.MP3", "upper.LRC",
		"vtt.mp3", "vtt.vtt",
	)
	writeTestFile(t, filepath.Join(dir, "bad lyrics.lrc"), "no timestamp")
	writeTestFile(t, filepath.Join(dir, "bad song.mp3"), "RIFF....WAVE")
	for _, name := range []string{"folder.mp3", "vtt.lrc"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(dir, "folder.mp3", "deep.mp3"), testAudio)
	writeTestFile(t, filepath.Join(dir, "folder.mp3", "deep.lrc"), testLRC)

	upperLyrics := "upper.LRC"
	if _, err := os.Stat(filepath.Join(dir, "upper.lrc")); err == nil {
		upperLyrics = "upper.lrc" // this file system ignores case
	}
	checkBatch(t, dir, `-it's one.mp3: adding -it's one.lrc
...dots.mp3: adding ...dots.lrc
.hidden.mp3: skipped, no lyrics
all.mp3: adding all.lrc
bad lyrics.mp3: adding bad lyrics.lrc
bad song.mp3: adding bad song.lrc
folder.mp3: skipped, not a file
none.mp3: skipped, no lyrics
old - sylt.mp3: skipped, existing output
two.mp3: adding two.srt
upper.MP3: adding `+upperLyrics+`
vtt.mp3: adding vtt.vtt
Added: 6, skipped: 4, failed: 2
`, `Warning: failed to parse LRC line 1
Error: bad lyrics.mp3: failed to parse lyrics: no valid LRC entries found
Error: bad song.mp3: not an MP3 file: `+filepath.Join(dir, "bad song.mp3")+` (detected format: WAV (RIFF))
`, 1)

	checkBatchLyrics(t, dir, "-it's one.mp3", "-it's one.lrc")
	checkBatchLyrics(t, dir, "...dots.mp3", "...dots.lrc")
	checkBatchLyrics(t, dir, "all.mp3", "all.lrc")
	checkBatchLyrics(t, dir, "two.mp3", "two.srt")
	checkBatchLyrics(t, dir, "upper.MP3", "upper.LRC")
	checkBatchLyrics(t, dir, "vtt.mp3", "vtt.vtt")
	checkDir(t, filepath.Join(dir, "folder.mp3"), "deep.lrc", "deep.mp3")
}

func TestBatch_SecondRun(t *testing.T) {
	dir := batchFolder(t, "a.mp3", "a.lrc", "b.mp3")
	checkBatch(t, dir, "a.mp3: adding a.lrc\nb.mp3: skipped, no lyrics\nAdded: 1, skipped: 1, failed: 0\n", "", 0)
	output, err := os.ReadFile(filepath.Join(dir, "a - sylt.mp3"))
	if err != nil {
		t.Fatal(err)
	}

	checkBatch(t, dir, "a - sylt.mp3: skipped, existing output\na.mp3: adding a.lrc\nb.mp3: skipped, no lyrics\nAdded: 1, skipped: 2, failed: 0\n", "", 0)
	checkDir(t, dir, "a - sylt.mp3", "a.lrc", "a.mp3", "b.mp3")
	checkContent(t, filepath.Join(dir, "a - sylt.mp3"), string(output))
}

func TestBatch_AllSkipped(t *testing.T) {
	dir := batchFolder(t, "a.mp3", "b.lrc")
	checkBatch(t, dir, "a.mp3: skipped, no lyrics\nAdded: 0, skipped: 1, failed: 0\n", "", 0)
	checkDir(t, dir, "a.mp3", "b.lrc")
}

func TestBatch_Links(t *testing.T) {
	source := batchFolder(t, "source.mp3", "source.lrc")
	dir := batchFolder(t, "loop.mp3")
	for name, target := range map[string]string{
		"broken.mp3": "missing",
		"link.mp3":   filepath.Join(source, "source.mp3"),
		"link.lrc":   filepath.Join(source, "source.lrc"),
		"loop.lrc":   "loop.lrc",
	} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skipf("symlinks are not available: %v", err)
		}
	}

	stdout, stderr, code := runCLI(t, "--lang", "eng", "--batch", dir)
	if want := "broken.mp3: skipped, not a file\nlink.mp3: adding link.lrc\nloop.mp3: adding loop.lrc\nAdded: 1, skipped: 1, failed: 1\n"; stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	// Lyrics that exist but cannot be read are a failure, not a song without lyrics.
	if want := "Error: loop.mp3: failed to read lyrics file: "; !strings.HasPrefix(stderr, want) || code != 1 {
		t.Errorf("stderr = %q, exit code = %d, want %q and 1", stderr, code, want)
	}
	checkBatchLyrics(t, dir, "link.mp3", "source.lrc")
}

func TestBatch_UnicodeForms(t *testing.T) {
	composed, decomposed := "Caf\u00e9 \u304c", "Cafe\u0301 \u304b\u3099"
	dir := batchFolder(t, "1 "+composed+".mp3", "1 "+decomposed+".lrc", "2 "+decomposed+".mp3", "2 "+composed+".lrc")
	if _, err := os.Stat(filepath.Join(dir, "1 "+composed+".lrc")); err != nil {
		t.Skip("this file system treats the two Unicode forms as different names")
	}
	if _, stderr, code := runCLI(t, "--lang", "eng", "--batch", dir); stderr != "" || code != 0 {
		t.Errorf("stderr = %q, exit code = %d, want no error", stderr, code)
	}
	checkBatchLyrics(t, dir, "1 "+composed+".mp3", "1 "+decomposed+".lrc")
	checkBatchLyrics(t, dir, "2 "+decomposed+".mp3", "2 "+composed+".lrc")
}

func TestBatch_CaseSensitive(t *testing.T) {
	dir := batchFolder(t, "song.MP3", "song.LRC")
	if _, err := os.Stat(filepath.Join(dir, "song.mp3")); err == nil {
		t.Skip("this file system ignores case")
	}
	writeTestFile(t, filepath.Join(dir, "song.mp3"), makeTag(3, 0, "")+testAudio)
	checkBatch(t, dir, "song.MP3: adding song.LRC\nsong.mp3: adding song.LRC\nAdded: 2, skipped: 0, failed: 0\n", "", 0)
	checkDir(t, dir, "song - sylt.MP3", "song - sylt.mp3", "song.LRC", "song.MP3", "song.mp3")
}

func TestBatch_Errors(t *testing.T) {
	dir := batchFolder(t, "song.mp3", "song.lrc")
	empty := batchFolder(t, "song.lrc", "._song.mp3")
	song := filepath.Join(dir, "song.mp3")
	missing := filepath.Join(dir, "missing")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no folder", []string{"--batch"}, "--batch needs one folder"},
		{"two folders", []string{"--batch", dir, dir}, "--batch needs one folder"},
		{"option after the folder", []string{"--batch", dir, "--lang", "eng"}, "--batch needs one folder"},
		{"option that does not fit", []string{"--version=false", "--batch", dir}, "--version cannot be used with --batch"},
		{"invalid language", []string{"--lang", "english", "--batch", dir}, "language code must be"},
		{"file", []string{"--batch", song}, "not a folder: " + song},
		{"missing folder", []string{"--batch", missing}, missing},
		{"no MP3 files", []string{"--batch", empty}, "no MP3 files in folder: " + empty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(t, tt.args...)
			if stdout != "" || !strings.HasPrefix(stderr, "Error: ") || !strings.Contains(stderr, tt.want) || code != 1 {
				t.Errorf("stdout = %q, stderr = %q, exit code = %d, want only an error with %q and 1", stdout, stderr, code, tt.want)
			}
		})
	}
	checkDir(t, dir, "song.lrc", "song.mp3")
}
