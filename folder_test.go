package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// testFolder creates a folder with the given files, where each lyrics file has its own path as the lyrics.
func testFolder(t *testing.T, names ...string) string {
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
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, path, content)
	}
	return dir
}

func sortedLines(text string) []string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	slices.Sort(lines)
	return lines
}

// checkFolder runs the command with --yes and checks its lines, which have no fixed order, where %s in wantStderr stands for the folder.
func checkFolder(t *testing.T, args []string, dir string, wantCode int, wantStderr string, written ...string) {
	t.Helper()
	stdout, stderr, code := runCLI(t, append([]string{"--yes", "--lang", "eng", dir}, args...)...)
	want := ""
	for _, name := range written {
		want += filepath.Join(dir, filepath.FromSlash(name)) + "\n"
	}
	if got, want := sortedLines(stdout), sortedLines(want); !slices.Equal(got, want) {
		t.Errorf("stdout:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	wantStderr = strings.ReplaceAll(wantStderr, "%s", dir)
	if got, want := sortedLines(stderr), sortedLines(wantStderr); !slices.Equal(got, want) {
		t.Errorf("stderr:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if code != wantCode {
		t.Errorf("exit code = %d, want %d", code, wantCode)
	}
}

func checkLyrics(t *testing.T, path, want string) {
	t.Helper()
	if got, err := readLRC(path, "eng", nil); err != nil || got != "[00:01.000]"+want+"\n" {
		t.Errorf("%s has the lyrics %q (error: %v), want %q", filepath.Base(path), got, err, want)
	}
}

func TestFolder(t *testing.T) {
	dir := testFolder(t,
		"-it's one.mp3", "-it's one.lrc",
		"...dots.mp3", "...dots.lrc",
		".hidden.mp3",
		"._all.mp3", "._all.lrc",
		"bad lyrics.mp3",
		"bad song.mp3", "bad song.lrc",
		"broken line.mp3",
		"cover.jpg",
		"empty.mp3",
		"none.mp3",
		"old - sylt.mp3", "old - sylt.lrc",
		"old - sylt-2.mp3", "old - sylt-2.lrc",
		"only space.mp3",
		"several.mp3", "several.lrc", "several.srt", "several.vtt",
		"srt.mp3", "srt.srt",
		"upper.MP3", "upper.LRC",
		"vtt.mp3", "vtt.vtt", "vtt.lrc/file",
		"folder.mp3/deep.mp3", "folder.mp3/deep.lrc",
	)
	writeTestFile(t, filepath.Join(dir, "bad lyrics.lrc"), "no timestamp")
	writeTestFile(t, filepath.Join(dir, "bad song.mp3"), "RIFF....WAVE")
	writeTestFile(t, filepath.Join(dir, "broken line.lrc"), "[00:01.00]kept\nlost")
	writeTestFile(t, filepath.Join(dir, "empty.lrc"), "")
	writeTestFile(t, filepath.Join(dir, "only space.lrc"), "\n")

	const added = ": added 1 line in language eng\n"
	sep := string(filepath.Separator)
	checkFolder(t, nil, dir, exitIncomplete, "looking for songs in %s\n"+
		"-it's one.mp3"+added+
		"...dots.mp3"+added+
		".hidden.mp3: skipped, no lyrics\n"+
		"Error: bad lyrics.mp3: line 1 of %s"+sep+"bad lyrics.lrc cannot be read and is left out\n"+
		"Error: bad lyrics.mp3: no text with a valid time in %s"+sep+"bad lyrics.lrc\n"+
		"Error: bad song.mp3: not an MP3 file: %s"+sep+"bad song.mp3 (detected format: WAV (RIFF))\n"+
		"Error: broken line.mp3: line 2 of %s"+sep+"broken line.lrc cannot be read and is left out\n"+
		"broken line.mp3"+added+
		"empty.mp3: skipped, no lyrics\n"+
		"none.mp3: skipped, no lyrics\n"+
		"only space.mp3: skipped, no lyrics found in %s"+sep+"only space.lrc\n"+
		"Error: several.mp3: it has several lyrics files: several.lrc, several.srt, several.vtt\n"+
		"srt.mp3"+added+
		"upper.MP3"+added+
		"vtt.mp3"+added+
		"added: 6, skipped: 4, failed: 3\n",
		"-it's one - sylt.mp3", "...dots - sylt.mp3", "broken line - sylt.mp3", "srt - sylt.mp3", "upper - sylt.MP3", "vtt - sylt.mp3")

	checkLyrics(t, filepath.Join(dir, "-it's one - sylt.mp3"), "-it's one.lrc")
	checkLyrics(t, filepath.Join(dir, "broken line - sylt.mp3"), "kept")
	checkLyrics(t, filepath.Join(dir, "srt - sylt.mp3"), "srt.srt")
	checkLyrics(t, filepath.Join(dir, "upper - sylt.MP3"), "upper.LRC")
	checkLyrics(t, filepath.Join(dir, "vtt - sylt.mp3"), "vtt.vtt")
	checkDir(t, filepath.Join(dir, "folder.mp3"), "deep.lrc", "deep.mp3")
}

func TestFolder_SecondRun(t *testing.T) {
	dir := testFolder(t, "a.mp3", "a.lrc", "b.mp3")
	quiet := []string{"--logging", "warning"}
	checkFolder(t, quiet, dir, 0, "", "a - sylt.mp3")
	checkFolder(t, quiet, dir, 0, "", "a - sylt-1.mp3")
	checkDir(t, dir, "a - sylt-1.mp3", "a - sylt.mp3", "a.lrc", "a.mp3", "b.mp3")
	checkContent(t, filepath.Join(dir, "a.mp3"), testAudio)
}

func TestFolder_NoResult(t *testing.T) {
	const start = "looking for songs in %s\n"
	noLyrics := "Error: no lyrics found for the songs in %s\n"
	checkFolder(t, nil, testFolder(t, "song.lrc", "._song.mp3", "a - sylt.mp3"), exitNoLyrics, start+"added: 0, skipped: 0, failed: 0\n"+noLyrics)
	checkFolder(t, nil, testFolder(t, "a.mp3", "b.lrc"), exitNoLyrics, start+"a.mp3: skipped, no lyrics\nadded: 0, skipped: 1, failed: 0\n"+noLyrics)

	failed := testFolder(t, "a.mp3", "a.lrc", "a.srt", "b.mp3")
	checkFolder(t, nil, failed, exitError, start+"Error: a.mp3: it has several lyrics files: a.lrc, a.srt\nb.mp3: skipped, no lyrics\n"+
		"added: 0, skipped: 1, failed: 1\nError: no song in %s could be processed\n")
}

func TestFolder_Recursive(t *testing.T) {
	deep := strings.Repeat("d/", defaultMaxDepth)
	dir := testFolder(t, "a.mp3", "a.lrc", "one/a.mp3", "one/a.lrc", "one/two/b.mp3", "one/two/b.lrc", deep+"c.mp3", deep+"c.lrc", deep+"d/e.mp3", deep+"d/e.lrc")
	output := t.TempDir()
	run := func(args ...string) (paths []string, stderr string, code int) {
		t.Helper()
		stdout, stderr, code := runCLI(t, append([]string{"-y", "--logging", "error", "-o", output, dir}, args...)...)
		for _, path := range sortedLines(stdout) {
			if _, err := os.Stat(path); err != nil {
				t.Error(err)
			}
			rel, err := filepath.Rel(output, path)
			if err != nil {
				t.Fatal(err)
			}
			paths = append(paths, filepath.ToSlash(rel))
		}
		return paths, stderr, code
	}

	paths, stderr, code := run()
	if want := []string{"a - sylt.mp3"}; !slices.Equal(paths, want) || stderr != "" || code != 0 {
		t.Errorf("without -r: %q, %q, %d, want %q", paths, stderr, code, want)
	}
	paths, stderr, code = run("-r", "--max-depth", "1")
	if want := []string{"a - sylt-1.mp3", "one/a - sylt.mp3"}; !slices.Equal(paths, want) || stderr != "" || code != 0 {
		t.Errorf("--max-depth 1: %q, %q, %d, want %q", paths, stderr, code, want)
	}
	// Only the default limit makes the result incomplete.
	paths, stderr, code = run("-r")
	want := []string{"a - sylt-2.mp3", deep + "c - sylt.mp3", "one/a - sylt-1.mp3", "one/two/b - sylt.mp3"}
	wantStderr := "Error: " + filepath.Join(dir, filepath.FromSlash(deep), "d") + " is left out, because it is deeper than 10 levels, see --max-depth\n"
	if !slices.Equal(paths, want) || stderr != wantStderr || code != exitIncomplete {
		t.Errorf("-r: %q, %q, %d, want %q, %q", paths, stderr, code, want, wantStderr)
	}
	paths, stderr, code = run("-r", "--max-depth", "11", "--parallel", "1")
	if len(paths) != 5 || stderr != "" || code != 0 {
		t.Errorf("--max-depth 11: %q, %q, %d, want 5 paths", paths, stderr, code)
	}
	checkDir(t, dir, "a.lrc", "a.mp3", "d", "one")
}

func TestFolder_Links(t *testing.T) {
	source := testFolder(t, "source.mp3", "source.lrc")
	dir := testFolder(t, "loop.mp3")
	for name, target := range map[string]string{
		"broken.mp3": "missing",
		"folder":     source,
		"link.mp3":   filepath.Join(source, "source.mp3"),
		"link.lrc":   filepath.Join(source, "source.lrc"),
		"loop.lrc":   "loop.lrc",
		"self":       ".",
	} {
		outputPathLink(t, os.Symlink, target, filepath.Join(dir, name))
	}

	// Lyrics that exist but cannot be opened are a failure, not a song without lyrics.
	stdout, stderr, code := runCLI(t, "-y", "-r", "--lang", "eng", "--logging", "error", dir)
	if want := "Error: loop.mp3: failed to open lyrics file: "; !strings.HasPrefix(stderr, want) || strings.Count(stderr, "\n") != 1 || code != exitIncomplete {
		t.Errorf("stderr = %q, exit code = %d, want %q and %d", stderr, code, want, exitIncomplete)
	}
	link := filepath.Join(dir, "link - sylt.mp3")
	if stdout != link+"\n" {
		t.Errorf("stdout = %q, want only %s", stdout, link)
	}
	checkLyrics(t, link, "source.lrc")
	checkDir(t, source, "source.lrc", "source.mp3")
}

func TestFolder_UnicodeForms(t *testing.T) {
	composed, decomposed := "Caf\u00e9 \u304c", "Cafe\u0301 \u304b\u3099"
	dir := testFolder(t, "1 "+composed+".mp3", "1 "+decomposed+".lrc", "2 "+decomposed+".mp3", "2 "+composed+".lrc")
	if _, err := os.Stat(filepath.Join(dir, "1 "+composed+".lrc")); err != nil {
		t.Skip("this file system treats the two Unicode forms as different names")
	}
	if stdout, stderr, code := runCLI(t, "-y", "--logging", "warning", dir); strings.Count(stdout, "\n") != 2 || stderr != "" || code != 0 {
		t.Errorf("stdout = %q, stderr = %q, exit code = %d, want two paths", stdout, stderr, code)
	}
}

func TestFolder_CaseSensitive(t *testing.T) {
	dir := testFolder(t, "song.MP3", "song.LRC")
	if _, err := os.Stat(filepath.Join(dir, "song.mp3")); err == nil {
		t.Skip("this file system ignores case")
	}
	writeTestFile(t, filepath.Join(dir, "song.mp3"), testAudio)
	checkFolder(t, []string{"--logging", "warning"}, dir, 0, "", "song - sylt.MP3", "song - sylt.mp3")
	writeTestFile(t, filepath.Join(dir, "song.lrc"), testLRC)
	if _, stderr, code := runCLI(t, "-y", dir); !strings.Contains(stderr, "several lyrics files: song.lrc, song.LRC") || code != exitError {
		t.Errorf("stderr = %q, exit code = %d", stderr, code)
	}
}

func TestFolder_UnreadableSubfolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions do not apply")
	}
	dir := testFolder(t, "a.mp3", "a.lrc", "locked/b.mp3")
	locked := filepath.Join(dir, "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0755) })
	stdout, stderr, code := runCLI(t, "-y", "-r", "--logging", "error", dir)
	if !strings.HasSuffix(stdout, "a - sylt.mp3\n") || !strings.HasPrefix(stderr, "Error: left out a folder: ") || strings.Count(stderr, "\n") != 1 || code != exitIncomplete {
		t.Errorf("stdout = %q, stderr = %q, exit code = %d", stdout, stderr, code)
	}
	if _, _, code := runCLI(t, "-y", locked); code != exitError {
		t.Errorf("unreadable folder: exit code = %d, want %d", code, exitError)
	}
}

// A subfolder that becomes unreadable while the question is open must be named, whether or not other songs are left.
func TestFolder_SubfolderFailsLater(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions do not apply")
	}
	for _, tt := range []struct {
		names    []string
		wantCode int
		wantLast string
	}{
		{[]string{"a.mp3", "a.lrc", "locked/b.mp3", "locked/b.lrc"}, exitIncomplete, "Error: the folder has changed from 2 songs to 1, so not all are processed\n"},
		{[]string{"locked/b.mp3", "locked/b.lrc"}, exitError, "Error: no song in %s could be processed\n"},
	} {
		dir := testFolder(t, tt.names...)
		locked := filepath.Join(dir, "locked")
		var stderr strings.Builder
		msg := &messages{stdout: io.Discard, stderr: &stderr, level: levelError}
		run := &folderRun{folder: dir, folderOptions: folderOptions{recursive: true, parallel: 2}, opts: options{lang: "eng", msg: msg}, unreadable: map[string]bool{}}
		if err := run.walk(dir, 0, true, run.count); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0755) })
		code := msg.exitCode(run.finish(run.write()))
		want := "Error: left out a folder: open " + locked + ": permission denied\n"
		if got := stderr.String(); code != tt.wantCode || strings.Count(got, want) != 1 || !strings.HasSuffix(got, strings.ReplaceAll(tt.wantLast, "%s", dir)) {
			t.Errorf("exit code = %d, want %d, stderr:\n%s", code, tt.wantCode, got)
		}
	}
}

// There are more songs than one read of the folder returns, and the copies appear in the same folder.
func TestFolder_ManySongs(t *testing.T) {
	var names []string
	for i := 0; i < namesAtOnce+100; i++ {
		names = append(names, fmt.Sprintf("%d.mp3", i), fmt.Sprintf("%d.lrc", i))
	}
	dir := testFolder(t, names...)
	stdout, stderr, code := runCLI(t, "-y", "--logging", "warning", "--parallel", "8", dir)
	paths := slices.Compact(sortedLines(stdout))
	if len(paths) != namesAtOnce+100 || stderr != "" || code != 0 {
		t.Errorf("%d different paths, stderr = %q, exit code = %d, want %d", len(paths), stderr, code, namesAtOnce+100)
	}
	for _, path := range paths {
		if !strings.HasSuffix(path, " - sylt.mp3") {
			t.Fatalf("a song was processed twice: %s", path)
		}
	}
}

func TestFolder_Question(t *testing.T) {
	dir := testFolder(t, "a.mp3", "a.lrc", "a - sylt.mp3", "b.mp3", "b.lrc", "c.mp3", "c.lrc", "c.srt")
	// The tests have no terminal, so the command must not wait for an answer.
	stdout, stderr, code := runCLI(t, "--logging", "warning", dir)
	if stdout != "" || !strings.HasSuffix(stderr, "Error: there is no terminal to ask on, use --yes to write without a question\n") || code != exitError {
		t.Errorf("stdout = %q, stderr = %q, exit code = %d", stdout, stderr, code)
	}
	checkDir(t, dir, "a - sylt.mp3", "a.lrc", "a.mp3", "b.lrc", "b.mp3", "c.lrc", "c.mp3", "c.srt")

	run := &folderRun{folder: "Album", opts: options{msg: &messages{}}}
	run.folder = dir
	if err := run.walk(dir, 0, true, run.count); err != nil {
		t.Fatal(err)
	}
	run.folder = "Album"
	if got, want := run.question(), "Add lyrics to 2 songs in Album? This writes 2 new files (about 0 KB). Songs that already have a copy: 1. [y/N] "; got != want {
		t.Errorf("question = %q, want %q", got, want)
	}
	run.matched, run.copies, run.size = 1, 0, 1_700_000_000
	if got, want := run.question(), "Add lyrics to 1 song in Album? This writes 1 new file (about 1.7 GB). [y/N] "; got != want {
		t.Errorf("question = %q, want %q", got, want)
	}

	for answer, want := range map[string]bool{"y\n": true, " YES \r\n": true, "y": true, "\n": false, "": false, "n\n": false, "yep\n": false} {
		wantOutput := "Sure? "
		if !strings.HasSuffix(answer, "\n") {
			wantOutput += "\n"
		}
		var out strings.Builder
		if err := readAnswer("Sure? ", strings.NewReader(answer), &out); (err == nil) != want || out.String() != wantOutput {
			t.Errorf("answer %q: error = %v, output = %q, want accepted: %v", answer, err, out.String(), want)
		}
	}
}

// The folder can change while the question is open.
func TestFolder_Changes(t *testing.T) {
	for _, tt := range []struct {
		matched, wantAdded int
		wantStderr         string
	}{
		{1, 1, "Error: the folder has changed from 1 song to 2, so not all are processed\n"},
		{2, 2, ""},
		{3, 2, "Error: the folder has changed from 3 songs to 2, so not all are processed\n"},
	} {
		dir := testFolder(t, "a.mp3", "a.lrc", "b.mp3", "b.lrc")
		var stderr strings.Builder
		run := &folderRun{folder: dir, folderOptions: folderOptions{parallel: 1}, matched: tt.matched,
			opts: options{lang: "eng", msg: &messages{stdout: io.Discard, stderr: &stderr, level: levelError}}}
		if err := run.finish(run.write()); err != nil {
			t.Fatal(err)
		}
		if run.added != tt.wantAdded || stderr.String() != tt.wantStderr || run.opts.msg.incomplete != (tt.wantStderr != "") {
			t.Errorf("%d songs before: added %d, stderr = %q, incomplete = %v, want %d and %q", tt.matched, run.added, stderr.String(), run.opts.msg.incomplete, tt.wantAdded, tt.wantStderr)
		}
	}
}

// An error in the middle of a run must not hide the songs that are already written.
func TestFolder_StopsEarly(t *testing.T) {
	stopped := errors.New("the disk is gone")
	for added, want := range map[int]int{0: exitError, 2: exitIncomplete} {
		msg := &messages{}
		run := &folderRun{added: added, opts: options{msg: msg}}
		if err := run.finish(stopped); msg.exitCode(err) != want || (err == nil) != (added > 0) {
			t.Errorf("%d songs added: error = %v, exit code = %d, want %d", added, err, msg.exitCode(err), want)
		}
	}
}

func TestFolder_StdoutFails(t *testing.T) {
	var names []string
	for i := 0; i < 20; i++ {
		names = append(names, fmt.Sprintf("%d.mp3", i), fmt.Sprintf("%d.lrc", i))
	}
	dir, output := testFolder(t, names...), t.TempDir()
	readOnly, err := os.Open(filepath.Join(dir, names[0]))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = readOnly.Close() }()
	var stderr strings.Builder
	cmd := cliCommand("-y", "--parallel", "1", "--logging", "error", "-o", output, dir)
	cmd.Stdout, cmd.Stderr = readOnly, &stderr
	_ = cmd.Run() // the exit code is checked below
	if code := cmd.ProcessState.ExitCode(); code != exitIncomplete || !strings.HasSuffix(stderr.String(), "Error: stopped, because the paths of the new files cannot be printed\n") {
		t.Errorf("exit code = %d, want %d, stderr = %q", code, exitIncomplete, stderr.String())
	}
	entries, err := os.ReadDir(output)
	if err != nil || len(entries) != 1 {
		t.Errorf("%d copies, want 1 (error: %v)", len(entries), err)
	}
}

func TestFolder_FailureLeavesNoFolder(t *testing.T) {
	dir, output := testFolder(t, "bad/a.mp3", "bad/a.lrc", "blank/b.mp3", "blank/b.lrc", "good/c.mp3", "good/c.lrc"), t.TempDir()
	writeTestFile(t, filepath.Join(dir, "bad", "a.mp3"), "RIFF....WAVE")
	writeTestFile(t, filepath.Join(dir, "blank", "b.lrc"), "\n")
	if _, _, code := runCLI(t, "-y", "-r", "-o", output, dir); code != exitIncomplete {
		t.Errorf("exit code = %d, want %d", code, exitIncomplete)
	}
	checkDir(t, output, "good")
}

// The reader closes the pipe after the first path, while other songs are being written.
func TestFolder_ClosedPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGPIPE")
	}
	var names []string
	for i := 0; i < 40; i++ {
		names = append(names, fmt.Sprintf("%d.mp3", i), fmt.Sprintf("%d.lrc", i))
	}
	dir := testFolder(t, names...)
	song := makeTag(4, 0, "") + strings.Repeat("audio", 100000)
	for i := 0; i < 40; i++ {
		writeTestFile(t, filepath.Join(dir, fmt.Sprintf("%d.mp3", i)), song)
	}
	for run := 0; run < 3; run++ {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd := cliCommand("-y", "--parallel", "16", dir)
		cmd.Stdout = writer
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_ = writer.Close()
		_, _ = reader.Read(make([]byte, 10))
		_ = reader.Close()
		_ = cmd.Wait() // the exit code is checked below
		if code := cmd.ProcessState.ExitCode(); code != 128+int(syscall.SIGPIPE) {
			t.Errorf("the command ended with %v, want exit code 141", cmd.ProcessState)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(entry.Name(), ".tmp") || strings.HasSuffix(entry.Name(), ".mp3") && info.Size() < int64(len(song)) {
			t.Errorf("unfinished file: %s with %d bytes", entry.Name(), info.Size())
		}
	}
}

func TestFormatSize(t *testing.T) {
	for size, want := range map[int64]string{0: "0 KB", 1500: "2 KB", 999_499: "999 KB", 999_500: "1.0 MB", 8_240_000: "8.2 MB", 12_000_000: "12 MB", 1_700_000_000: "1.7 GB", 8_000_000_000_000: "8.0 TB", 5_000_000_000_000_000: "5000 TB"} {
		if got := formatSize(size); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", size, got, want)
		}
	}
}
