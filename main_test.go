package main

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
)

// TestMain runs the real command instead of the tests when a test starts this binary again.
func TestMain(m *testing.M) {
	if os.Getenv("GO_SYLT_TEST_MAIN") == "1" {
		main()
		return
	}
	// With -race, every command that a test starts would wait for a second at its end.
	_ = os.Setenv("GORACE", "atexit_sleep_ms=0")
	os.Exit(m.Run())
}

// cliCommand returns the real command.
func cliCommand(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "GO_SYLT_TEST_MAIN=1")
	return cmd
}

// cliLock keeps two commands from writing the same coverage file at the same time, which can fail.
var cliLock sync.Mutex

// runCLI runs the real command and returns what it printed and its exit code.
func runCLI(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	cmd := cliCommand(args...)
	cmd.Stdout, cmd.Stderr = &outBuf, &errBuf
	cliLock.Lock()
	_ = cmd.Run() // callers check the exit code
	cliLock.Unlock()
	return outBuf.String(), errBuf.String(), cmd.ProcessState.ExitCode()
}

func TestCommandLine(t *testing.T) {
	const repo = "https://github.com/mogita/go-sylt"
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"-h", []string{"-h"}, 0, repo, ""},
		{"--help", []string{"--help"}, 0, repo, ""},
		{"no arguments", nil, 1, "", repo},
		{"--version", []string{"--version"}, 0, "go-sylt version ", ""},
		{"missing MP3 file", []string{"missing.mp3"}, 1, "", "MP3 file not found: missing.mp3"},
		{"invalid language", []string{"--lang", "english", "a.mp3", "a.lrc"}, 1, "", "exactly 3 characters"},
		{"unknown option", []string{"--bogus"}, 1, "", helpHint},
		{"unknown log level", []string{"--logging", "debug", "missing.mp3"}, 1, "", "must be one of none, error, warning, info"},
		{"no messages", []string{"--logging", "none", "missing.mp3"}, 1, "", ""},
		{"options after the files", []string{"a.mp3", "a.lrc", "--lang", "eng"}, 1, "", helpHint},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(t, tt.args...)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			for _, out := range []struct{ name, got, want string }{
				{"stdout", stdout, tt.wantStdout},
				{"stderr", stderr, tt.wantStderr},
			} {
				if (out.want == "") != (out.got == "") || !strings.Contains(out.got, out.want) {
					t.Errorf("%s = %q, want it to contain %q", out.name, out.got, out.want)
				}
			}
		})
	}
}

func TestCheckFlags(t *testing.T) {
	original := flag.CommandLine
	t.Cleanup(func() { flag.CommandLine = original })
	flag.CommandLine = flag.NewFlagSet("go-sylt", flag.ContinueOnError)
	flag.String("lang", "und", "")
	flag.String("o", "", "")
	flag.Bool("batch", false, "")
	if err := flag.CommandLine.Parse([]string{"--lang", "eng", "-o", "x.mp3"}); err != nil {
		t.Fatal(err)
	}

	if err := checkFlags("here", "lang", "o"); err != nil {
		t.Errorf("checkFlags() error = %v, want nil", err)
	}
	if err := checkFlags("here", "lang"); err == nil || err.Error() != "-o cannot be used here" {
		t.Errorf("checkFlags() error = %v, want %q", err, "-o cannot be used here")
	}
}

func TestBuildVersion(t *testing.T) {
	original := version
	t.Cleanup(func() { version = original })

	tests := []struct {
		name     string
		injected string
		module   string
		ok       bool
		want     string
	}{
		{"release build", "1.2.3", "v9.9.9", true, "1.2.3"},
		{"go install", "dev", "v1.2.3", true, "1.2.3"},
		{"local build", "dev", "(devel)", true, "dev"},
		{"empty module version", "dev", "", true, "dev"},
		{"no build info", "dev", "", false, "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			version = tt.injected
			var info *debug.BuildInfo
			if tt.ok {
				info = &debug.BuildInfo{Main: debug.Module{Version: tt.module}}
			}
			if got := buildVersion(info, tt.ok); got != tt.want {
				t.Errorf("buildVersion() = %q, want %q", got, tt.want)
			}
		})
	}
}
