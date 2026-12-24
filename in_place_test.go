package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// outputPathResult returns what the default output contains for the given input files.
func outputPathResult(t *testing.T, mp3Path, lrcPath string) string {
	t.Helper()
	if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
		t.Fatal(err)
	}
	result, err := os.ReadFile(getOutputPath(mp3Path))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(getOutputPath(mp3Path)); err != nil {
		t.Fatal(err)
	}
	return string(result)
}

func outputPathLink(t *testing.T, link func(string, string) error, target, path string) {
	t.Helper()
	if err := link(target, path); err != nil {
		t.Skipf("links are not available: %v", err)
	}
}

// makePipe creates a named pipe, or skips the test on Windows, where the mkfifo of Git creates an ordinary file.
func makePipe(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no named pipes in folders")
	}
	if err := exec.Command("mkfifo", path).Run(); err != nil {
		t.Skipf("mkfifo is not available: %v", err)
	}
}

func TestOutputPath_CLI(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	other := t.TempDir()
	out := filepath.Join(other, "new.mp3")
	run := func(wantStdout, wantStderr string, wantCode int, args ...string) {
		t.Helper()
		stdout, stderr, code := runCLI(t, args...)
		if stdout != wantStdout || code != wantCode || !strings.Contains(stderr, wantStderr) || (wantStderr == "") != (stderr == "") {
			t.Errorf("%q: stdout %q, stderr %q, exit code %d, want %q, %q, %d", args, stdout, stderr, code, wantStdout, wantStderr, wantCode)
		}
		if wantStderr != "" && !strings.HasSuffix(stderr, helpHint) {
			t.Errorf("%q: stderr %q does not point to --help", args, stderr)
		}
	}

	run("", "-o and --in-place cannot be used together", 1, "--lang", "eng", "-o", out, "--in-place", mp3Path, lrcPath)
	run("", "the path is empty", 1, "--lang", "eng", "-o", "", mp3Path, lrcPath)
	run("", "-o cannot be used when showing lyrics", 1, "-o", out, mp3Path)
	run("", "--in-place cannot be used when showing lyrics", 1, "--in-place", mp3Path)
	checkDir(t, other)
	checkContent(t, mp3Path, testAudio)

	run(out+"\n", "", 0, "--logging", "error", "--lang", "eng", "-o", out, mp3Path, lrcPath)
	checkContent(t, out, want)
	checkContent(t, mp3Path, testAudio)
	checkDir(t, other, "new.mp3")
	run(mp3Path+"\n", "", 0, "--logging", "error", "--lang", "eng", "--in-place", mp3Path, lrcPath)
	checkContent(t, mp3Path, want)
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestOutputPath_Refused(t *testing.T) {
	const exists, noFolder = "the output file already exists: ", "output folder not found: "
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	dir := filepath.Dir(mp3Path)
	writeTestFile(t, filepath.Join(dir, "photo.jpg"), "photo")
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0755); err != nil {
		t.Fatal(err)
	}
	outputPathLink(t, os.Symlink, "missing", filepath.Join(dir, "link.mp3"))
	if pipe := filepath.Join(dir, "pipe.mp3"); runtime.GOOS == "windows" {
		writeTestFile(t, pipe, "")
	} else {
		makePipe(t, pipe)
	}

	for output, want := range map[string]string{
		mp3Path:                                exists,
		lrcPath:                                exists,
		dir + "/folder/../song.mp3":            exists,
		filepath.Join(dir, "photo.jpg"):        exists,
		filepath.Join(dir, "folder"):           exists,
		filepath.Join(dir, "link.mp3"):         exists,
		filepath.Join(dir, "pipe.mp3"):         exists,
		os.DevNull:                             exists,
		filepath.Join(dir, "missing/new.mp3"):  noFolder,
		filepath.Join(dir, "song.mp3/new.mp3"): noFolder,
	} {
		if err := processFiles(mp3Path, lrcPath, options{lang: "eng", output: output}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("-o %s: error = %v, want it to contain %q", output, err, want)
		}
	}
	checkContent(t, mp3Path, testAudio)
	checkContent(t, lrcPath, testLRC)
	checkContent(t, filepath.Join(dir, "photo.jpg"), "photo")
	checkDir(t, dir, "folder", "link.mp3", "photo.jpg", "pipe.mp3", "song.lrc", "song.mp3")
	checkDir(t, filepath.Join(dir, "folder"))
}

func TestOutputPath_PipeInput(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe.mp3")
	makePipe(t, pipe)

	if _, err := inPlaceTarget(filepath.Join(dir, "missing.mp3")); err == nil {
		t.Error("in place: no error for a missing file")
	}
	// This must fail without opening the pipe, which would wait for a writer.
	if _, err := inPlaceTarget(pipe); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("in place: error = %v, want it to contain %q", err, "not a regular file")
	}

	for _, out := range []string{"", filepath.Join(dir, "new.mp3")} {
		go func() { _ = os.WriteFile(pipe, []byte(testAudio), 0) }() // waits for the reader
		if err := processFiles(pipe, lrcPath, options{lang: "eng", output: out}); err != nil {
			t.Fatal(err)
		}
	}
	checkContent(t, getOutputPath(pipe), want)
	checkContent(t, filepath.Join(dir, "new.mp3"), want)
}

func TestInPlace_LooksLikeMP3(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		content string
		want    bool
	}{
		{"extension", "song.MP3", "\x00\x00\x00", true},
		{"ID3 tag", "song", makeTag(4, 0, ""), true},
		{"MPEG 1 frame", "song.bin", "\xff\xfb\x90\x00", true},
		{"MPEG 2 frame", "song.bin", "\xff\xf3\x90\x00", true},
		{"MPEG 2.5 frame", "song.bin", "\xff\xe3\x90\x00", true},
		{"AIFF", "song.aiff", "FORM\x00\x00\x00\x04AIFF", false},
		{"WMA", "song.wma", "\x30\x26\xb2\x75\x8e\x66", false},
		{"AAC", "song.aac", "\xff\xf1\x50\x80", false},
		{"JPEG", "cover.jpg", "\xff\xd8\xff\xe0", false},
		{"UTF-16 text", "song.txt", "\xff\xfea\x00", false},
		{"reserved version", "song.bin", "\xff\xeb\x90\x00", false},
		{"too short", "song.bin", "\xff", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, lrcPath := writeTestInput(t, testAudio)
			path := filepath.Join(t.TempDir(), tt.file)
			writeTestFile(t, path, tt.content)

			err := processFiles(path, lrcPath, options{lang: "eng", inPlace: true})
			if tt.want {
				if err != nil {
					t.Errorf("error = %v, want none", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "does not look like an MP3 file") {
				t.Errorf("error = %v, want it to contain %q", err, "does not look like an MP3 file")
			}
			checkContent(t, path, tt.content)
		})
	}
}

func TestInPlace_Symlink(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	links := t.TempDir()
	link := filepath.Join(links, "link.mp3")
	outputPathLink(t, os.Symlink, mp3Path, filepath.Join(links, "first.mp3"))
	outputPathLink(t, os.Symlink, "first.mp3", link)

	if err := processFiles(link, lrcPath, options{lang: "eng", inPlace: true}); err != nil {
		t.Fatal(err)
	}
	checkContent(t, mp3Path, want)
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
	checkDir(t, links, "first.mp3", "link.mp3")
	for path, want := range map[string]string{link: "first.mp3", filepath.Join(links, "first.mp3"): mp3Path} {
		if got, err := os.Readlink(path); err != nil || got != want {
			t.Errorf("%s points to %q (error: %v), want %q", filepath.Base(path), got, err, want)
		}
	}
}

func TestInPlace_SymlinkTarget(t *testing.T) {
	const aiff, noFrame = "FORM\x00\x00\x00\x04AIFF", "\x00\x00\x00\x00"
	_, lrcPath := writeTestInput(t, testAudio)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "sound.aiff"), aiff)
	writeTestFile(t, filepath.Join(dir, "song.mp3"), noFrame)
	outputPathLink(t, os.Symlink, "sound.aiff", filepath.Join(dir, "link.mp3"))
	outputPathLink(t, os.Symlink, "song.mp3", filepath.Join(dir, "link"))

	opts := options{lang: "eng", inPlace: true}
	if err := processFiles(filepath.Join(dir, "link.mp3"), lrcPath, opts); err == nil || !strings.Contains(err.Error(), "does not look like an MP3 file") {
		t.Errorf("link to an AIFF file: error = %v", err)
	}
	checkContent(t, filepath.Join(dir, "sound.aiff"), aiff)
	if err := processFiles(filepath.Join(dir, "link"), lrcPath, opts); err != nil {
		t.Errorf("link without extension to an MP3 file: %v", err)
	}
	checkDir(t, dir, "link", "link.mp3", "song.mp3", "sound.aiff")
}

func TestInPlace_Batch(t *testing.T) {
	dir := batchFolder(t, "a.mp3", "a.lrc", "b.mp3")
	for _, lyrics := range []string{"Helo", "Hello"} {
		writeTestFile(t, filepath.Join(dir, "a.lrc"), "[00:01.00]"+lyrics)
		stdout, stderr, code := runCLI(t, "--lang", "eng", "--logging", "warning", "--batch", "--in-place", "--uslt", dir)
		if want := filepath.Join(dir, "a.mp3") + "\n"; stdout != want || stderr != "" || code != 0 {
			t.Errorf("stdout = %q, stderr = %q, exit code = %d, want %q", stdout, stderr, code, want)
		}
	}
	if stdout, stderr, _ := runCLI(t, filepath.Join(dir, "a.mp3")); stdout != "Language: eng\n[00:01.000] Hello\n" {
		t.Errorf("a.mp3 shows %q %q, want only the new lyrics", stdout, stderr)
	}
	checkContent(t, filepath.Join(dir, "b.mp3"), testAudio)
	checkDir(t, dir, "a.lrc", "a.mp3", "b.mp3")
}

func TestInPlace_PathWithoutLink(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	folder := filepath.Join(t.TempDir(), "folder")
	outputPathLink(t, os.Symlink, filepath.Dir(mp3Path), folder)
	path := filepath.Join(folder, "song.mp3")

	opts := options{lang: "eng", inPlace: true}
	if got, err := inPlaceTarget(path); got != path || err != nil {
		t.Errorf("inPlaceTarget() = %q, %v, want %q unchanged", got, err, path)
	}
	if err := processFiles(path, lrcPath, opts); err != nil {
		t.Fatal(err)
	}
	checkContent(t, mp3Path, want)
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestInPlace_SameFile(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	dir := filepath.Dir(mp3Path)
	if err := os.Chmod(mp3Path, 0640); err != nil {
		t.Fatal(err)
	}
	outputPathLink(t, os.Link, mp3Path, filepath.Join(dir, "link.mp3"))
	before, err := os.Stat(mp3Path)
	if err != nil {
		t.Fatal(err)
	}

	if err := processFiles(mp3Path, lrcPath, options{lang: "eng", inPlace: true}); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(mp3Path); err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() {
		t.Errorf("not the same file with the same mode: %v (error: %v), want %v", after, err, before)
	}
	checkContent(t, mp3Path, want)
	checkContent(t, filepath.Join(dir, "link.mp3"), want)
	checkDir(t, dir, "link.mp3", "song.lrc", "song.mp3")
}

func TestInPlace_SmallerResult(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, makeTag(4, 0, strings.Repeat("\x00", 5000))+testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	if err := processFiles(mp3Path, lrcPath, options{lang: "eng", inPlace: true}); err != nil {
		t.Fatal(err)
	}
	checkContent(t, mp3Path, want)
}

func TestInPlace_Unfinished(t *testing.T) {
	for content, want := range map[string]string{
		"":                     "song.mp3 is unchanged: delete the .tmp file",
		"\x00\x00\x00\x04\x00": "song.mp3 is unchanged: delete the .tmp file",
		"ID3\x04\x00":          "song.mp3 can be damaged: replace it with the .tmp file",
	} {
		mp3Path, lrcPath := writeTestInput(t, testAudio)
		dir, tmpPath := filepath.Dir(mp3Path), mp3Path+".go-sylt.tmp"
		writeTestFile(t, tmpPath, content)
		// A link must find the file of a run on the MP3 file itself.
		outputPathLink(t, os.Symlink, "song.mp3", filepath.Join(dir, "link.mp3"))
		for _, path := range []string{mp3Path, filepath.Join(dir, "link.mp3")} {
			if err := processFiles(path, lrcPath, options{lang: "eng", inPlace: true}); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: error = %v, want it to contain %q", content, err, want)
			}
		}
		checkContent(t, mp3Path, testAudio)
		checkContent(t, tmpPath, content)
	}
}

// outputPathCommand returns a command that updates the MP3 file in place.
func outputPathCommand(mp3Path, lrcPath string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "--lang", "eng", "--in-place", mp3Path, lrcPath)
	cmd.Env = append(os.Environ(), "GO_SYLT_TEST_MAIN=1")
	return cmd
}

func TestInPlace_Interrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot send an interrupt to one process")
	}
	old := testAudio + strings.Repeat("audio", 4<<20)
	mp3Path, lrcPath := writeTestInput(t, old)
	want := outputPathResult(t, mp3Path, lrcPath)
	cmd := outputPathCommand(mp3Path, lrcPath)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(mp3Path + ".go-sylt.tmp"); err == nil {
			break
		}
	}
	_ = cmd.Process.Signal(os.Interrupt) // it fails if the command is already done
	_ = cmd.Wait()                       // the exit code is checked below
	if state := cmd.ProcessState.String(); state != "signal: interrupt" && state != "exit status 0" {
		t.Errorf("the command ended with %q, want the signal, or 0 if the signal came too late", state)
	}
	if got, err := os.ReadFile(mp3Path); err != nil || string(got) != want && string(got) != old {
		t.Errorf("the MP3 file has %d bytes (error: %v), want the old %d or the new %d", len(got), err, len(old), len(want))
	}
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestInPlace_WriteFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs ulimit")
	}
	mp3Path, lrcPath := writeTestInput(t, testAudio+strings.Repeat("a", 5000))
	cmd := outputPathCommand(mp3Path, lrcPath)
	// The limit makes the write stop after the first 512 or 1024 bytes.
	cmd.Args = append([]string{"sh", "-c", `ulimit -f 1 && exec "$0" "$@"`}, cmd.Args...)
	var err error
	if cmd.Path, err = exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "failed to write "+mp3Path+".go-sylt.tmp") {
		t.Errorf("error = %v, output = %q", err, out)
	}
	checkContent(t, mp3Path, testAudio+strings.Repeat("a", 5000))
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestWriteComplete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	errRead := errors.New("read failed")
	if err := writeComplete(f, []byte("ID3tag"), readerFunc(func([]byte) (int, error) { return 0, errRead })); !errors.Is(err, errRead) {
		t.Errorf("error = %v, want %v", err, errRead)
	}
	checkContent(t, path, "\x00\x00\x00tag") // not marked as complete
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if err := writeComplete(f, []byte("ID3tag"), strings.NewReader("audio")); err != nil {
		t.Fatal(err)
	}
	checkContent(t, path, "ID3tagaudio")
}

func TestOverwrite_Failure(t *testing.T) {
	tests := []struct {
		name        string
		new         string
		songFlag    int
		newFlag     int // reading fails with os.O_WRONLY
		wantDamaged bool
	}{
		{"new end cannot be written, but removed", "longer than old", os.O_RDWR, os.O_WRONLY, false},
		{"new end cannot be written or removed", "longer than old", os.O_RDONLY, os.O_RDONLY, true},
		{"start cannot be written", "new", os.O_RDWR, os.O_WRONLY, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			songPath, newPath := filepath.Join(dir, "song"), filepath.Join(dir, "new")
			writeTestFile(t, songPath, "old")
			writeTestFile(t, newPath, tt.new)
			song, err := os.OpenFile(songPath, tt.songFlag, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = song.Close() }()
			newFile, err := os.OpenFile(newPath, tt.newFlag, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = newFile.Close() }()

			if damaged, err := overwrite(song, newFile, 3); damaged != tt.wantDamaged || err == nil {
				t.Errorf("overwrite() = %v, %v, want %v and an error", damaged, err, tt.wantDamaged)
			}
			checkContent(t, songPath, "old")
		})
	}
}

func TestCheckUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.mp3")
	write := func(path, content string, before os.FileInfo) error {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			return err
		}
		return os.Chtimes(path, before.ModTime(), before.ModTime())
	}
	changes := map[string]func(before os.FileInfo) error{
		"size": func(before os.FileInfo) error { return write(path, "longer", before) },
		"time": func(before os.FileInfo) error {
			return os.Chtimes(path, before.ModTime(), before.ModTime().Add(time.Second))
		},
		"replaced": func(before os.FileInfo) error {
			if err := write(path+"2", "new", before); err != nil {
				return err
			}
			return os.Rename(path+"2", path)
		},
		"removed": func(os.FileInfo) error { return os.Remove(path) },
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		changes["content with the old size and time"] = func(before os.FileInfo) error { return write(path, "new", before) }
		changes["permissions"] = func(os.FileInfo) error { return os.Chmod(path, 0600) }
	}
	for name, change := range changes {
		writeFileMode(t, path, "old", 0644)
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkUnchanged(path, before); err != nil {
			t.Errorf("%s: error before the change: %v", name, err)
		}
		time.Sleep(20 * time.Millisecond) // longer than the steps of the clock that the file system uses
		if err := change(before); err != nil {
			t.Fatal(err)
		}
		if err := checkUnchanged(path, before); err == nil {
			t.Errorf("%s: no error after the change", name)
		}
	}
}

func TestInPlace_FailureKeepsOriginal(t *testing.T) {
	const badTag = "ID3\x04\x00\x00\x00\x00\x00\x7f" + "short"
	tests := []struct {
		name     string
		mp3      string
		lyrics   string
		fileMode os.FileMode
		dirMode  os.FileMode
	}{
		{"bad lyrics", testAudio, "no timestamps", 0644, 0755},
		{"bad tag", badTag, testLRC, 0644, 0755},
		{"read-only file", testAudio, testLRC, 0444, 0755},
		{"read-only folder", testAudio, testLRC, 0644, 0555},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readOnly := tt.fileMode == 0444 || tt.dirMode == 0555
			if readOnly && (os.Geteuid() == 0 || runtime.GOOS == "windows") {
				t.Skip("permissions do not apply")
			}
			mp3Path, lrcPath := writeTestInput(t, tt.mp3)
			dir := filepath.Dir(mp3Path)
			writeFileMode(t, lrcPath, tt.lyrics, 0644)
			if err := os.Chmod(mp3Path, tt.fileMode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, tt.dirMode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0755) })

			if err := processFiles(mp3Path, lrcPath, options{lang: "eng", inPlace: true}); err == nil {
				t.Error("processFiles succeeded, want an error")
			}
			checkContent(t, mp3Path, tt.mp3)
			checkDir(t, dir, "song.lrc", "song.mp3")
		})
	}
}
