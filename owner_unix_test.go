//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func outputPathOwner(t *testing.T, path string) (uid, gid int) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stat := info.Sys().(*syscall.Stat_t)
	return int(stat.Uid), int(stat.Gid)
}

func TestInPlace_Owner(t *testing.T) {
	mp3Path, lrcPath := writeTestInput(t, testAudio)
	// A new file in this folder gets the same owner and group as this one.
	uid, newGID := outputPathOwner(t, mp3Path)
	gid := -1
	if uid == 0 {
		uid, gid = 12345, 12346
	} else {
		groups, err := os.Getgroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range groups {
			if group != newGID && os.Chown(mp3Path, -1, group) == nil {
				gid = group
				break
			}
		}
	}
	if gid < 0 {
		t.Skip("needs root or a second group")
	}
	if err := os.Chown(mp3Path, uid, gid); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mp3Path, 0640); err != nil {
		t.Fatal(err)
	}

	if err := processFiles(mp3Path, lrcPath, options{lang: "eng", inPlace: true}); err != nil {
		t.Fatal(err)
	}
	if gotUID, gotGID := outputPathOwner(t, mp3Path); gotUID != uid || gotGID != gid {
		t.Errorf("owner is %d:%d, want %d:%d", gotUID, gotGID, uid, gid)
	}
	if info, err := os.Stat(mp3Path); err != nil || info.Mode() != 0640 {
		t.Errorf("file is %v (error: %v), want mode 0640", info, err)
	}
	checkDir(t, filepath.Dir(mp3Path), "song.lrc", "song.mp3")
}
