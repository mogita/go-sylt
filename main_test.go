package main

import (
	"runtime/debug"
	"testing"
)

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
