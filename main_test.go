package main

import (
	"bytes"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
)

// TestMain runs the real command instead of the tests when a test starts this binary again.
func TestMain(m *testing.M) {
	if os.Getenv("GO_SYLT_TEST_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestHelp(t *testing.T) {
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
		{"unknown option", []string{"--bogus"}, 2, "", helpHint},
		{"options after the files", []string{"a.mp3", "a.lrc", "--lang", "eng"}, 1, "", helpHint},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(os.Args[0], tt.args...)
			cmd.Env = append(os.Environ(), "GO_SYLT_TEST_MAIN=1")
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			_ = cmd.Run() // the exit code is checked below
			if code := cmd.ProcessState.ExitCode(); code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			for _, out := range []struct{ name, got, want string }{
				{"stdout", stdout.String(), tt.wantStdout},
				{"stderr", stderr.String(), tt.wantStderr},
			} {
				if (out.want == "") != (out.got == "") || !strings.Contains(out.got, out.want) {
					t.Errorf("%s = %q, want it to contain %q", out.name, out.got, out.want)
				}
			}
		})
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
