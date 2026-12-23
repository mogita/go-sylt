package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
)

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
		if err := writeOutput(path, []byte("tag"), strings.NewReader(audio), io.NopCloser(nil)); err != nil {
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

	if err := writeOutput(path, []byte("tag"), failing(), io.NopCloser(nil)); !errors.Is(err, errRead) {
		t.Errorf("without an existing file: error = %v, want %v", err, errRead)
	}
	checkDir(t, dir)

	writeFileMode(t, path, "keep", 0644)
	if err := writeOutput(path, []byte("tag"), failing(), io.NopCloser(nil)); !errors.Is(err, errRead) {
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
		if err := writeOutput(path, []byte("second"), strings.NewReader(secondAudio), io.NopCloser(nil)); err != nil {
			t.Errorf("second run: %v", err)
		}
		checkContent(t, path, "second"+secondAudio)
		return 0, io.EOF
	})
	if err := writeOutput(path, []byte("first"), audio, io.NopCloser(nil)); err != nil {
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
		if err := writeOutput(path, []byte("tag"), strings.NewReader("audio"), io.NopCloser(nil)); err != nil {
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

func TestLimitSharedAccess(t *testing.T) {
	for mode, want := range map[os.FileMode]os.FileMode{
		0600: 0600,
		0640: 0600,
		0660: 0600,
		0644: 0644,
		0664: 0644,
		0666: 0666,
		0755: 0755,
		0604: 0600, // the old group had no access, and is now part of all other users
	} {
		if got := limitSharedAccess(mode); got != want {
			t.Errorf("limitSharedAccess(%v) = %v, want %v", mode, got, want)
		}
	}
}

func TestWriteOutput_ReadOnlyExisting(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only files")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.mp3")
	writeFileMode(t, path, "keep", 0444)
	if err := writeOutput(path, []byte("tag"), strings.NewReader("audio"), io.NopCloser(nil)); !errors.Is(err, os.ErrPermission) {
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
	err := writeOutput(path, []byte("tag"), strings.NewReader("audio"), io.NopCloser(nil))
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Errorf("error = %v, want it to contain %q", err, "is a directory")
	}
	checkDir(t, dir, "out.mp3")
}

func TestProcessFiles_OutputIsSymlink(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	dir := filepath.Dir(mp3Path)
	target := filepath.Join(dir, "target")
	writeFileMode(t, target, "keep", 0644)
	outputPath := getOutputPath(mp3Path)
	if err := os.Symlink("target", outputPath); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if err := processFiles(mp3Path, lrcPath, options{lang: "eng"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Errorf("output mode = %v, want a regular file", info.Mode())
	}
	checkContent(t, target, "keep")
	checkDir(t, dir, "song - sylt.mp3", "song.lrc", "song.mp3", "target")
}
