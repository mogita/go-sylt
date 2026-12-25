package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The song comes from a pipe that never ends, so the signal always arrives during the write.
func TestInterrupt_RemovesUnfinishedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot send a signal to one process")
	}
	for _, tt := range []struct {
		signal os.Signal
		output string // in a new folder, or the folder itself if empty
		want   string
	}{
		{os.Interrupt, "new.mp3", "signal: interrupt"},
		{syscall.SIGTERM, "new.mp3", "signal: terminated"},
		{os.Interrupt, "", "signal: interrupt"},
	} {
		_, lrcPath := writeTestInput(t, "")
		dir := t.TempDir()
		cmd := cliCommand("--lang", "eng", "-o", filepath.Join(dir, tt.output), "/dev/stdin", lrcPath)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(stdin, makeTag(4, 0, "")+strings.Repeat("audio", 100000)); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			if unfinished, _ := filepath.Glob(filepath.Join(dir, ".go-sylt-*.tmp")); len(unfinished) > 0 {
				break
			}
		}
		if err := cmd.Process.Signal(tt.signal); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait() // the state is checked below
		_ = stdin.Close()
		if state := cmd.ProcessState.String(); state != tt.want {
			t.Errorf("-o %q: the command ended with %q, want %q", tt.output, state, tt.want)
		}
		checkDir(t, dir)
	}
}

func TestCreateUnfinished_NameInUse(t *testing.T) {
	dir := t.TempDir()
	link, folder := filepath.Join(dir, "link"), filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0755); err != nil {
		t.Fatal(err)
	}
	outputPathLink(t, os.Symlink, "missing", link)
	for _, path := range []string{link, folder} {
		if _, err := createUnfinished(path, os.O_WRONLY, 0666); !errors.Is(err, fs.ErrExist) {
			t.Errorf("createUnfinished(%q) error = %v, want %v", path, err, fs.ErrExist)
		}
	}
	checkDir(t, dir, "folder", "link")
}
