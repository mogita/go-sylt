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

// checkBatch runs the command on dir and expects new files for the songs in written.
func checkBatch(t *testing.T, dir, wantStderr string, wantCode int, written ...string) {
	t.Helper()
	stdout, stderr, code := runCLI(t, "--lang", "ENG", "--batch", dir)
	var wantStdout string
	for _, song := range written {
		wantStdout += getOutputPath(filepath.Join(dir, song)) + "\n"
	}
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
		"empty.mp3",
		"none.mp3",
		"old - sylt.mp3", "old - sylt.lrc",
		"two.mp3", "two.srt", "two.vtt",
		"upper.MP3", "upper.LRC",
		"vtt.mp3", "vtt.vtt",
	)
	writeTestFile(t, filepath.Join(dir, "bad lyrics.lrc"), "no timestamp")
	writeTestFile(t, filepath.Join(dir, "bad song.mp3"), "RIFF....WAVE")
	writeTestFile(t, filepath.Join(dir, "empty.lrc"), "")
	for _, name := range []string{"folder.mp3", "vtt.lrc"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(dir, "folder.mp3", "deep.mp3"), testAudio)
	writeTestFile(t, filepath.Join(dir, "folder.mp3", "deep.lrc"), testLRC)

	badLyrics := filepath.Join(dir, "bad lyrics.lrc")
	const added = ": added 1 lines in language eng\n"
	checkBatch(t, dir, "-it's one.mp3"+added+
		"...dots.mp3"+added+
		".hidden.mp3: skipped, no lyrics\n"+
		"all.mp3"+added+
		"Error: bad lyrics.mp3: line 1 of "+badLyrics+" cannot be read and is left out\n"+
		"Error: bad lyrics.mp3: no text with a valid time in "+badLyrics+"\n"+
		"Error: bad song.mp3: not an MP3 file: "+filepath.Join(dir, "bad song.mp3")+" (detected format: WAV (RIFF))\n"+
		"empty.mp3: skipped, no lyrics found in "+filepath.Join(dir, "empty.lrc")+"\n"+
		"folder.mp3: skipped, not a file\n"+
		"none.mp3: skipped, no lyrics\n"+
		"old - sylt.mp3: skipped, existing output\n"+
		"two.mp3"+added+
		"upper.MP3"+added+
		"vtt.mp3"+added+
		"added: 6, skipped: 5, failed: 2\n",
		exitIncomplete, "-it's one.mp3", "...dots.mp3", "all.mp3", "two.mp3", "upper.MP3", "vtt.mp3")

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
	checkBatch(t, dir, "a.mp3: added 1 lines in language eng\nb.mp3: skipped, no lyrics\nadded: 1, skipped: 1, failed: 0\n", 0, "a.mp3")
	output, err := os.ReadFile(filepath.Join(dir, "a - sylt.mp3"))
	if err != nil {
		t.Fatal(err)
	}

	checkBatch(t, dir, "a - sylt.mp3: skipped, existing output\na.mp3: added 1 lines in language eng\nb.mp3: skipped, no lyrics\nadded: 1, skipped: 2, failed: 0\n", 0, "a.mp3")
	checkDir(t, dir, "a - sylt.mp3", "a.lrc", "a.mp3", "b.mp3")
	checkContent(t, filepath.Join(dir, "a - sylt.mp3"), string(output))
}

func TestBatch_NoSongs(t *testing.T) {
	dir := batchFolder(t, "song.lrc", "._song.mp3")
	checkBatch(t, dir, "added: 0, skipped: 0, failed: 0\nError: no lyrics found for the songs in "+dir+"\n", exitNoLyrics)
}

func TestBatch_AllSkipped(t *testing.T) {
	dir := batchFolder(t, "a.mp3", "b.lrc")
	checkBatch(t, dir, "a.mp3: skipped, no lyrics\nadded: 0, skipped: 1, failed: 0\nError: no lyrics found for the songs in "+dir+"\n", exitNoLyrics)
	checkDir(t, dir, "a.mp3", "b.lrc")
}

func TestBatch_AllFailed(t *testing.T) {
	dir := batchFolder(t, "a.mp3", "a.lrc")
	writeTestFile(t, filepath.Join(dir, "a.mp3"), "RIFF....WAVE")
	checkBatch(t, dir, "Error: a.mp3: not an MP3 file: "+filepath.Join(dir, "a.mp3")+" (detected format: WAV (RIFF))\n"+
		"added: 0, skipped: 0, failed: 1\nError: no song in "+dir+" could be processed\n", exitError)
	checkDir(t, dir, "a.lrc", "a.mp3")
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

	_, stderr, code := runCLI(t, "--lang", "eng", "--logging", "error", "--batch", dir)
	// Lyrics that exist but cannot be read are a failure, not a song without lyrics.
	if want := "Error: loop.mp3: failed to read lyrics file: "; !strings.HasPrefix(stderr, want) || strings.Count(stderr, "\n") != 1 || code != exitIncomplete {
		t.Errorf("stderr = %q, exit code = %d, want %q and %d", stderr, code, want, exitIncomplete)
	}
	checkBatchLyrics(t, dir, "link.mp3", "source.lrc")
}

func TestBatch_UnicodeForms(t *testing.T) {
	composed, decomposed := "Caf\u00e9 \u304c", "Cafe\u0301 \u304b\u3099"
	dir := batchFolder(t, "1 "+composed+".mp3", "1 "+decomposed+".lrc", "2 "+decomposed+".mp3", "2 "+composed+".lrc")
	if _, err := os.Stat(filepath.Join(dir, "1 "+composed+".lrc")); err != nil {
		t.Skip("this file system treats the two Unicode forms as different names")
	}
	if _, stderr, code := runCLI(t, "--lang", "eng", "--logging", "warning", "--batch", dir); stderr != "" || code != 0 {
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
	checkBatch(t, dir, "song.MP3: added 1 lines in language eng\nsong.mp3: added 1 lines in language eng\nadded: 2, skipped: 0, failed: 0\n", 0, "song.MP3", "song.mp3")
	checkDir(t, dir, "song - sylt.MP3", "song - sylt.mp3", "song.LRC", "song.MP3", "song.mp3")
}

func TestBatch_Errors(t *testing.T) {
	dir := batchFolder(t, "song.mp3", "song.lrc")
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
