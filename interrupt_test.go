package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The song comes from a pipe that never ends, so the signal always arrives during the write.
func TestInterrupt_RemovesUnfinishedFile(t *testing.T) {
	if runtime.GOOS == "windows" || signal.Ignored(os.Interrupt) {
		t.Skip("Windows cannot send a signal to one process, and a background job of a shell ignores it")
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

// Several runs are needed, because the signal and the failed write arrive at the same time.
func TestClosedPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGPIPE")
	}
	mp3Path, _ := writeTestInput(t, makeTag(4, 0, testSYLTFrame+"\x01")+testAudio) // reading it prints an error and the lyrics
	for run := 0; run < 40; run++ {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = reader.Close()
		cmd := cliCommand("--logging", "error", mp3Path)
		name := "stdout"
		if cmd.Stdout = writer; run%2 == 1 {
			name, cmd.Stdout, cmd.Stderr = "stderr", nil, writer
		}
		_ = cmd.Run() // the exit code is checked below
		_ = writer.Close()
		if code := cmd.ProcessState.ExitCode(); code != 128+int(syscall.SIGPIPE) {
			t.Errorf("%s is closed: the command ended with %v, want exit code 141", name, cmd.ProcessState)
		}
	}
}

// endlessOutput keeps writing from several goroutines, so that some writes always fail while handleSignals ends the program.
func endlessOutput() {
	handleSignals()
	for i := 0; i < 4; i++ {
		go func() {
			for {
				_, _ = os.Stdout.WriteString("a")
			}
		}()
	}
	select {}
}

func TestClosedPipe_EndlessOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGPIPE")
	}
	for run := 0; run < 3; run++ {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = reader.Close()
		cmd := cliCommand()
		cmd.Env = append(cmd.Env, "GO_SYLT_TEST_MAIN=endless output")
		cmd.Stdout = writer
		_ = cmd.Run() // the exit code is checked below
		_ = writer.Close()
		if code := cmd.ProcessState.ExitCode(); code != 128+int(syscall.SIGPIPE) {
			t.Errorf("the command ended with %v, want exit code 141", cmd.ProcessState)
		}
	}
}

func TestClosedStandardFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test needs a shell that can close files")
	}
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	want := outputPathResult(t, mp3Path, lrcPath)
	for _, closed := range []string{">&-", "2>&-", ">&- 2>&-", "<&- >&- 2>&-"} {
		output := filepath.Join(t.TempDir(), "new.mp3")
		command := cliCommand("--lang", "eng", "-o", output, mp3Path, lrcPath)
		cmd := exec.Command("sh", append([]string{"-c", `exec "$0" "$@" ` + closed}, command.Args...)...)
		cmd.Env = command.Env
		if err := cmd.Run(); err != nil {
			t.Errorf("%s: %v", closed, err)
			continue
		}
		checkContent(t, output, want)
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
