//go:build linux || darwin

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

// foreignFile describes a file whose owner and group the current user cannot give to a new file.
type foreignFile struct{ os.FileInfo }

func (f foreignFile) Sys() any {
	stat := *f.FileInfo.Sys().(*syscall.Stat_t)
	stat.Uid, stat.Gid = 54321, 54321
	return &stat
}

func TestCopyAccess_ForeignGroup(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can use any group")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "song.mp3")
	writeFileMode(t, path, "", 0664)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := os.OpenFile(filepath.Join(dir, "tmp"), os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tmp.Close() }()

	if err := copyAccess(tmp, path, foreignFile{info}); err != nil {
		t.Errorf("without a list: %v", err)
	}
	if got, err := tmp.Stat(); err != nil || got.Mode() != 0644 {
		t.Errorf("file is %v (error: %v), want mode 0644", got, err)
	}

	setFileACL(t, path)
	if err := copyAccess(tmp, path, foreignFile{info}); err == nil || !strings.Contains(err.Error(), "cannot keep the access control list") {
		t.Errorf("with a list: error = %v", err)
	}
	if err := copyAccess(tmp, path+"x", info); err == nil {
		t.Error("no error for a missing file")
	}
}
