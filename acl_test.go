//go:build linux || darwin

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInPlace_ACL(t *testing.T) {
	for _, tt := range []struct {
		name         string
		file, folder bool
	}{
		{"file", true, false},
		{"folder", false, true},
		{"file and folder", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mp3Path, lrcPath := writeTestInput(t, testAudio)
			dir := filepath.Dir(mp3Path)
			if err := os.Chmod(mp3Path, 0600); err != nil {
				t.Fatal(err)
			}
			if tt.file {
				setFileACL(t, mp3Path)
			}
			if tt.folder {
				setFolderACL(t, dir)
				writeTestFile(t, filepath.Join(dir, "new"), "")
				if acl, err := readACL(filepath.Join(dir, "new")); err != nil || acl == nil {
					t.Fatalf("a new file does not inherit the list of the folder: %v", err)
				}
				if err := os.Remove(filepath.Join(dir, "new")); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Stat(mp3Path)
			if err != nil {
				t.Fatal(err)
			}
			want, err := readACL(mp3Path)
			if err != nil || (want != nil) != tt.file {
				t.Fatalf("readACL() = %q, %v", want, err)
			}

			if err := processFiles(mp3Path, lrcPath, options{lang: "eng", inPlace: true}); err != nil {
				t.Fatal(err)
			}
			if got, err := readACL(mp3Path); err != nil || !bytes.Equal(got, want) {
				t.Errorf("access control list is %q (error: %v), want %q", got, err, want)
			}
			if after, err := os.Stat(mp3Path); err != nil || after.Mode() != before.Mode() {
				t.Errorf("file is %v (error: %v), want mode %v", after, err, before.Mode())
			}
			checkDir(t, dir, "song.lrc", "song.mp3")
		})
	}
}
