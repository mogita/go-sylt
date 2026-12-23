package main

import "testing"

func TestBuildVersion_PrefersInjectedVersion(t *testing.T) {
	original := version
	t.Cleanup(func() { version = original })

	version = "1.2.3"
	if got := buildVersion(); got != "1.2.3" {
		t.Errorf("buildVersion() = %q, want %q", got, "1.2.3")
	}
}
