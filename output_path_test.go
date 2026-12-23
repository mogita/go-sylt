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

func outputPathFIFO(t *testing.T, path string) {
	t.Helper()
	if err := exec.Command("mkfifo", path).Run(); err != nil {
		t.Skipf("mkfifo is not available: %v", err)
	}
}

func TestOutputPath_CLI(t *testing.T) {
	const success = "Successfully added SYLT lyrics to MP3 file\n"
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
	run("", "the path is empty", 2, "--lang", "eng", "-o", "", mp3Path, lrcPath)
	run("", "-o cannot be used when showing lyrics", 1, "-o", out, mp3Path)
	run("", "--in-place cannot be used when showing lyrics", 1, "--in-place", mp3Path)
	checkDir(t, other)
	checkContent(t, mp3Path, testAudio)

	// The second run replaces the file from the first one.
	for i := 0; i < 2; i++ {
		run(success, "", 0, "--lang", "eng", "-o", out, mp3Path, lrcPath)
		checkContent(t, out, want)
		checkContent(t, mp3Path, testAudio)
		checkDir(t, other, "new.mp3")
	}
	run(success, "", 0, "--lang", "eng", "--in-place", mp3Path, lrcPath)
	checkContent(t, mp3Path, want)
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestOutputPath_Refused(t *testing.T) {
	const isInput, isLyrics, notRegular = "use --in-place", "is the lyrics file", "not a regular file"
	tests := []struct {
		name    string
		mp3     string // default: song.mp3
		output  string // empty means --in-place
		want    string
		prepare func(t *testing.T, path string)
	}{
		{name: "input", output: "song.mp3", want: isInput},
		{name: "input in another spelling", output: "folder/../song.mp3", want: isInput},
		{name: "symlink to the input", output: "new.mp3", want: isInput, prepare: func(t *testing.T, path string) {
			outputPathLink(t, os.Symlink, "song.mp3", path)
		}},
		{name: "hard link to the input", output: "new.mp3", want: isInput, prepare: func(t *testing.T, path string) {
			outputPathLink(t, os.Link, filepath.Join(filepath.Dir(path), "song.mp3"), path)
		}},
		{name: "lyrics", output: "song.lrc", want: isLyrics},
		{name: "symlink to the lyrics", output: "new.mp3", want: isLyrics, prepare: func(t *testing.T, path string) {
			outputPathLink(t, os.Symlink, "song.lrc", path)
		}},
		{name: "folder", output: "folder", want: notRegular},
		{name: "device", output: os.DevNull, want: notRegular},
		{name: "pipe", output: "new.mp3", want: notRegular, prepare: outputPathFIFO},
		{name: "file instead of a folder", output: "song.mp3/new.mp3", want: "not a directory"},
		{name: "missing folder", output: "missing/new.mp3", want: "output folder not found: "},
		{name: "missing folder with a slash", output: "missing/", want: "output folder not found: "},
		{name: "in place, input is the lyrics", mp3: "song.lrc", want: isLyrics},
		{name: "in place, input is a folder", mp3: "folder", want: "is a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mp3Path, lrcPath := writeTestInput(t, testAudio)
			dir := filepath.Dir(mp3Path)
			if err := os.Mkdir(filepath.Join(dir, "folder"), 0755); err != nil {
				t.Fatal(err)
			}
			opts := options{lang: "eng", output: tt.output, inPlace: tt.output == ""}
			if tt.output != "" && tt.output != os.DevNull {
				// filepath.Join would clean the path.
				opts.output = dir + "/" + tt.output
			}
			if tt.prepare != nil {
				tt.prepare(t, opts.output)
			}
			input := mp3Path
			if tt.mp3 != "" {
				input = filepath.Join(dir, tt.mp3)
			}
			before, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, entry := range before {
				names = append(names, entry.Name())
			}

			if err := processFiles(input, lrcPath, opts); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
			checkContent(t, mp3Path, testAudio)
			checkContent(t, lrcPath, testLRC)
			checkDir(t, dir, names...)
			checkDir(t, filepath.Join(dir, "folder"))
			for i, entry := range before {
				if info, err := os.Lstat(filepath.Join(dir, names[i])); err != nil || info.Mode().Type() != entry.Type() {
					t.Errorf("%s changed: %v, %v", names[i], info, err)
				}
			}
		})
	}
}

func TestOutputPath_Stdout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no /dev/stdout")
	}
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	stdout, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdout.Close() }()

	cmd := exec.Command(os.Args[0], "-o", "/dev/stdout", mp3Path, lrcPath)
	cmd.Env = append(os.Environ(), "GO_SYLT_TEST_MAIN=1")
	cmd.Stdout = stdout // a regular file, unlike the pipe in runCLI
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil || !strings.Contains(stderr.String(), "not a regular file") {
		t.Errorf("error = %v, stderr = %q, want it to contain %q", err, stderr.String(), "not a regular file")
	}
}

func TestOutputPath_Symlink(t *testing.T) {
	for _, target := range []string{"target", "missing"} {
		mp3Path, lrcPath := writeTestInput(t, testAudio)
		want := outputPathResult(t, mp3Path, lrcPath)
		dir := t.TempDir()
		writeFileMode(t, filepath.Join(dir, "target"), "keep", 0644)
		out := filepath.Join(dir, "new.mp3")
		outputPathLink(t, os.Symlink, target, out)

		if err := processFiles(mp3Path, lrcPath, options{lang: "eng", output: out}); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(out); err != nil || !info.Mode().IsRegular() {
			t.Errorf("output is %v (error: %v), want a regular file", info, err)
		}
		checkContent(t, out, want)
		checkContent(t, filepath.Join(dir, "target"), "keep")
		checkDir(t, dir, "new.mp3", "target")
	}
}

func TestOutputPath_PipeInput(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe.mp3")
	outputPathFIFO(t, pipe)

	// This must fail without opening the pipe, which would wait for a writer.
	if _, err := chooseOutputPath(pipe, lrcPath, options{inPlace: true}); err == nil || !strings.Contains(err.Error(), "not a regular file") {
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
		stdout, stderr, code := runCLI(t, "--lang", "eng", "--batch", "--in-place", "--uslt", dir)
		if want := "a.mp3: adding a.lrc\nb.mp3: skipped, no lyrics\nAdded: 1, skipped: 1, failed: 0\n"; stdout != want || stderr != "" || code != 0 {
			t.Errorf("stdout = %q, stderr = %q, exit code = %d, want %q", stdout, stderr, code, want)
		}
	}
	if stdout, stderr, _ := runCLI(t, filepath.Join(dir, "a.mp3")); stdout != "Language: eng\n[00:01.000] Hello\n" {
		t.Errorf("a.mp3 shows %q %q, want only the new lyrics", stdout, stderr)
	}
	checkContent(t, filepath.Join(dir, "b.mp3"), testAudio)
	checkDir(t, dir, "a.lrc", "a.mp3", "b.mp3")
}

func TestCheckUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.mp3")
	for name, change := range map[string]func(before os.FileInfo) error{
		"content": func(before os.FileInfo) error {
			if err := os.WriteFile(path, []byte("new"), 0644); err != nil {
				return err
			}
			return os.Chtimes(path, before.ModTime(), before.ModTime().Add(time.Second))
		},
		"size": func(before os.FileInfo) error {
			if err := os.WriteFile(path, []byte("longer"), 0644); err != nil {
				return err
			}
			return os.Chtimes(path, before.ModTime(), before.ModTime())
		},
		"replaced": func(before os.FileInfo) error {
			if err := os.WriteFile(path+"2", []byte("new"), 0644); err != nil {
				return err
			}
			if err := os.Chtimes(path+"2", before.ModTime(), before.ModTime()); err != nil {
				return err
			}
			return os.Rename(path+"2", path)
		},
		"removed": func(os.FileInfo) error { return os.Remove(path) },
	} {
		writeTestFile(t, path, "old")
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkUnchanged(path, before); err != nil {
			t.Errorf("%s: error before the change: %v", name, err)
		}
		if err := change(before); err != nil {
			t.Fatal(err)
		}
		if err := checkUnchanged(path, before); err == nil {
			t.Errorf("%s: no error after the change", name)
		}
	}
}

func TestInPlace_PathWithoutLink(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	folder := filepath.Join(t.TempDir(), "folder")
	outputPathLink(t, os.Symlink, filepath.Dir(mp3Path), folder)
	path := filepath.Join(folder, "song.mp3")

	opts := options{lang: "eng", inPlace: true}
	if got, err := chooseOutputPath(path, lrcPath, opts); got != path || err != nil {
		t.Errorf("chooseOutputPath() = %q, %v, want %q unchanged", got, err, path)
	}
	if err := processFiles(path, lrcPath, opts); err != nil {
		t.Fatal(err)
	}
	checkContent(t, mp3Path, want)
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestInPlace_Mode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits")
	}
	for _, mode := range []os.FileMode{0600, 0666, 0755} {
		mp3Path, lrcPath := writeTestInput(t, testAudio)
		if err := os.Chmod(mp3Path, mode); err != nil {
			t.Fatal(err)
		}
		if err := processFiles(mp3Path, lrcPath, options{lang: "eng", inPlace: true}); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(mp3Path); err != nil || info.Mode() != mode {
			t.Errorf("file is %v (error: %v), want mode %v", info, err, mode)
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

func TestWriteOutput_BeforeRename(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.mp3")
	writeFileMode(t, path, "old", 0644)
	src, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()

	called := false
	err = writeOutput(path, []byte("tag+"), src, func() error {
		called = true
		if _, err := src.Read(make([]byte, 1)); err != io.EOF {
			t.Errorf("read before the rename: error = %v, want %v, because all audio is copied", err, io.EOF)
		}
		checkContent(t, path, "old") // the rename has not happened yet
		return src.Close()
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Error("beforeRename was not called")
	}
	checkContent(t, path, "tag+old")

	errStop := errors.New("stop")
	if err := writeOutput(path, []byte("new"), strings.NewReader(""), func() error { return errStop }); !errors.Is(err, errStop) {
		t.Errorf("error = %v, want %v", err, errStop)
	}
	checkContent(t, path, "tag+old")
	checkDir(t, filepath.Dir(path), "song.mp3")
}
