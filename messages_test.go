package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMessages_Levels(t *testing.T) {
	const errors, warning, info = "Error: a.mp3: 100%\nError: a.mp3: failed\n", "Warning: a.mp3: note\n", "a.mp3: done\n"
	for name, want := range map[string]string{
		"none":    "",
		"error":   errors,
		"warning": errors + warning,
		"info":    errors + warning + info,
	} {
		level, err := parseLogLevel(name)
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr strings.Builder
		msg := &messages{stdout: &stdout, stderr: &stderr, level: level, song: "a.mp3"}
		msg.leaveOut("%d%%", 100)
		msg.fail(fmt.Errorf("failed"))
		msg.warn("note")
		msg.info("done")
		if err := msg.result("path"); err != nil {
			t.Error(err)
		}
		if stderr.String() != want || stdout.String() != "path\n" {
			t.Errorf("%s: stderr = %q, want %q (stdout = %q)", name, stderr.String(), want, stdout.String())
		}
		if code := msg.exitCode(nil); code != exitIncomplete {
			t.Errorf("%s: exit code = %d, want %d", name, code, exitIncomplete)
		}
	}
}

func TestMessages_ExitCode(t *testing.T) {
	for _, tt := range []struct {
		err        error
		incomplete bool
		want       int
	}{
		{nil, false, 0},
		{nil, true, exitIncomplete},
		{errors.New("failed"), true, exitError},
		{fmt.Errorf("%w in song.mp3", errNoLyrics), false, exitNoLyrics},
		{fmt.Errorf("%w in song.mp3", errNoLyrics), true, exitError},
	} {
		if got := (&messages{incomplete: tt.incomplete}).exitCode(tt.err); got != tt.want {
			t.Errorf("exitCode(%v) with incomplete = %v is %d, want %d", tt.err, tt.incomplete, got, tt.want)
		}
	}
}

// A result that cannot be written is an error, as on a full disk, but a new file is still a result.
func TestCommandLine_StdoutFails(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, makeTag(4, 0, testSYLTFrame)+testAudio)
	for _, args := range [][]string{{mp3Path}, {"--list-languages", mp3Path}, {"--version"}, {"--help"}, {mp3Path, lrcPath}, {"-o", "-", mp3Path, lrcPath}} {
		readOnly, err := os.Open(lrcPath)
		if err != nil {
			t.Fatal(err)
		}
		cmd := cliCommand(args...)
		cmd.Stdout = readOnly
		_ = cmd.Run() // the exit code is checked below
		_ = readOnly.Close()
		want := exitError
		if args[0] == mp3Path && len(args) == 2 {
			want = exitIncomplete
		}
		if code := cmd.ProcessState.ExitCode(); code != want {
			t.Errorf("%q: exit code = %d, want %d", args, code, want)
		}
	}
	checkDir(t, filepath.Dir(mp3Path), "song - sylt.mp3", "song.lrc", "song.mp3")
}
