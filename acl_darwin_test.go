package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func addACL(t *testing.T, entry, path string) {
	t.Helper()
	if out, err := exec.Command("/bin/chmod", "+a", entry, path).CombinedOutput(); err != nil {
		t.Skipf("access control lists are not available: %v %s", err, out)
	}
}

func setFileACL(t *testing.T, path string) {
	t.Helper()
	addACL(t, "_www allow read,write", path)
	addACL(t, "nobody deny read", path)
}

func setFolderACL(t *testing.T, path string) {
	t.Helper()
	addACL(t, "everyone allow read,file_inherit", path)
}

func TestInPlace_ACLDeniesDelete(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	addACL(t, "everyone deny delete", mp3Path)
	t.Cleanup(func() { _ = writeACL(mp3Path, nil) })
	if err := processFiles(mp3Path, lrcPath, options{lang: "eng", inPlace: true}); err == nil {
		t.Error("processFiles succeeded, want an error")
	}
	checkContent(t, mp3Path, testAudio)
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}
