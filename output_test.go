package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
)

// getOutputPath returns the first automatic name for a song, in the folder of the song.
func getOutputPath(mp3Path string) string {
	return filepath.Join(filepath.Dir(mp3Path), automaticName(mp3Path, 0))
}

func writeFileMode(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	// os.WriteFile applies the umask.
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func checkContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s has %d bytes starting with %.20q, want %d bytes starting with %.20q", filepath.Base(path), len(got), got, len(want), want)
	}
}

// checkDir fails if dir contains anything other than the given names, which must be sorted.
func checkDir(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("directory contains %q, want %q", got, want)
	}
}

func TestWriteOutput_ReplacesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.mp3")
	for _, audio := range []string{"a long first version", "second"} {
		if err := writeOutput(path, []byte("tag"), strings.NewReader(audio)); err != nil {
			t.Fatal(err)
		}
		checkContent(t, path, "tag"+audio)
		checkDir(t, dir, "out.mp3")
	}
}

func TestWriteOutput_FailureKeepsExisting(t *testing.T) {
	errRead := errors.New("read failed")
	failing := func() io.Reader {
		return io.MultiReader(strings.NewReader(strings.Repeat("a", 100000)), iotest.ErrReader(errRead))
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.mp3")

	if err := writeOutput(path, []byte("tag"), failing()); !errors.Is(err, errRead) {
		t.Errorf("without an existing file: error = %v, want %v", err, errRead)
	}
	checkDir(t, dir)

	writeFileMode(t, path, "keep", 0644)
	if err := writeOutput(path, []byte("tag"), failing()); !errors.Is(err, errRead) {
		t.Errorf("with an existing file: error = %v, want %v", err, errRead)
	}
	checkDir(t, dir, "out.mp3")
	checkContent(t, path, "keep")
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestWriteOutput_OverlappingRuns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.mp3")
	secondAudio := strings.Repeat("2", 1000)

	// The second run starts and finishes while the first one is reading its audio.
	audio := readerFunc(func([]byte) (int, error) {
		if err := writeOutput(path, []byte("second"), strings.NewReader(secondAudio)); err != nil {
			t.Errorf("second run: %v", err)
		}
		checkContent(t, path, "second"+secondAudio)
		return 0, io.EOF
	})
	if err := writeOutput(path, []byte("first"), audio); err != nil {
		t.Errorf("first run: %v", err)
	}
	checkContent(t, path, "first")
	checkDir(t, dir, "out.mp3")
}

func TestWriteOutput_Mode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.mp3")
	checkMode := func(want os.FileMode) {
		t.Helper()
		if err := writeOutput(path, []byte("tag"), strings.NewReader("audio")); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != want {
			t.Errorf("mode = %v, want %v", info.Mode(), want)
		}
	}

	reference := filepath.Join(t.TempDir(), "reference")
	if err := os.WriteFile(reference, nil, 0666); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(reference)
	if err != nil {
		t.Fatal(err)
	}
	checkMode(info.Mode())

	for _, mode := range []os.FileMode{0600, 0666, 0755} {
		writeFileMode(t, path, "old", mode)
		checkMode(mode)
	}
}

func TestWriteOutput_ReadOnlyExisting(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only files")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.mp3")
	writeFileMode(t, path, "keep", 0444)
	if err := writeOutput(path, []byte("tag"), strings.NewReader("audio")); !errors.Is(err, os.ErrPermission) {
		t.Errorf("error = %v, want %v", err, os.ErrPermission)
	}
	checkContent(t, path, "keep")
	checkDir(t, dir, "out.mp3")
}

func TestWriteOutput_Directory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.mp3")
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	err := writeOutput(path, []byte("tag"), strings.NewReader("audio"))
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Errorf("error = %v, want it to contain %q", err, "is a directory")
	}
	checkDir(t, dir, "out.mp3")
}

func TestAutomaticName(t *testing.T) {
	for name, want := range map[string][2]string{
		"song.mp3":       {"song - sylt.mp3", "song - sylt-12.mp3"},
		"a.b.MP3":        {"a.b - sylt.MP3", "a.b - sylt-12.MP3"},
		"song":           {"song - sylt.mp3", "song - sylt-12.mp3"},
		"01. Intro":      {"01. Intro - sylt.mp3", "01. Intro - sylt-12.mp3"},
		"dir/a song.mp3": {"a song - sylt.mp3", "a song - sylt-12.mp3"},
	} {
		if got := [2]string{automaticName(name, 0), automaticName(name, 12)}; got != want {
			t.Errorf("automaticName(%q) = %q, want %q", name, got, want)
		}
		if !hasAutomaticName(want[0]) || !hasAutomaticName(want[1]) || hasAutomaticName(name) {
			t.Errorf("hasAutomaticName is wrong for %q or one of %q", name, want)
		}
	}
	for _, name := range []string{"song-sylt.mp3", "song - sylt-.mp3", "song - sylt-x.mp3", "song - sylt 1.mp3", " - sylting.mp3"} {
		if hasAutomaticName(name) {
			t.Errorf("hasAutomaticName(%q) = true", name)
		}
	}
}

// Each path that an automatic name must not touch is a different kind of file.
func TestWriteSong_AutomaticNames(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	folder := t.TempDir()
	writeTestFile(t, filepath.Join(folder, "song - sylt.mp3"), "keep")
	if err := os.Mkdir(filepath.Join(folder, "song - sylt-1.mp3"), 0755); err != nil {
		t.Fatal(err)
	}
	outputPathLink(t, os.Symlink, "missing", filepath.Join(folder, "song - sylt-2.mp3"))
	for _, name := range []string{"song - sylt-3.mp3", "song - sylt-4.mp3"} {
		stdout, stderr, code := runCLI(t, "--logging", "warning", "--lang", "eng", "-o", folder, mp3Path, lrcPath)
		if stdout != filepath.Join(folder, name)+"\n" || stderr != "" || code != 0 {
			t.Errorf("stdout = %q, stderr = %q, exit code = %d, want %s", stdout, stderr, code, name)
		}
		checkContent(t, filepath.Join(folder, name), want)
	}
	checkContent(t, filepath.Join(folder, "song - sylt.mp3"), "keep")
	checkDir(t, folder, "song - sylt-1.mp3", "song - sylt-2.mp3", "song - sylt-3.mp3", "song - sylt-4.mp3", "song - sylt.mp3")
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")

	// Runs at the same time must not share a name.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	entries, err := os.ReadDir(filepath.Dir(mp3Path))
	if err != nil || len(entries) != 10 {
		t.Errorf("%d files (error: %v), want the two input files and 8 copies", len(entries), err)
	}
}

func TestWriteSong_PathWithHyphen(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	dir := filepath.Dir(mp3Path)
	if err := os.Rename(mp3Path, filepath.Join(dir, "-song.mp3")); err != nil {
		t.Fatal(err)
	}
	cmd := cliCommand("--logging", "error", "./-song.mp3", lrcPath)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "./-song - sylt.mp3\n" {
		t.Errorf("output = %q, error = %v", out, err)
	}
}

func TestWriteSong_FailureLeavesNoFile(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, "RIFF....WAVE")
	folder := t.TempDir()
	for _, output := range []string{"", folder, filepath.Join(folder, "new.mp3")} {
		if err := processFiles(mp3Path, lrcPath, options{lang: "eng", output: output}); err == nil {
			t.Errorf("-o %q: no error for a WAV file", output)
		}
	}
	checkDir(t, folder)
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}

func TestWriteSong_ExistingFile(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	folder := t.TempDir()
	target := filepath.Join(folder, "target")
	link := filepath.Join(folder, "link")
	writeTestFile(t, target, testAudio)
	outputPathLink(t, os.Symlink, "target", link)
	for _, output := range []string{link, target} {
		writeTestFile(t, target, makeTag(2, 0, "old")+testAudio)
		stdout, stderr, code := runCLI(t, "--logging", "warning", "--lang", "eng", "-o", output, mp3Path, lrcPath)
		if stdout != output+"\n" || stderr != "" || code != 0 {
			t.Errorf("stdout = %q, stderr = %q, exit code = %d, want only %s", stdout, stderr, code, output)
		}
		checkContent(t, target, want)
	}
	if got, err := os.Readlink(link); err != nil || got != "target" {
		t.Errorf("the link points to %q (error: %v), want it unchanged", got, err)
	}
	checkDir(t, folder, "link", "target")
	checkContent(t, mp3Path, testAudio)
}
