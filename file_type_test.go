package main

import (
	"io/fs"
	"testing"
)

func TestSpecialFile(t *testing.T) {
	for mode, want := range map[fs.FileMode]bool{
		0644:                                     false,
		fs.ModeIrregular | 0644:                  false, // a file in a OneDrive folder on Windows
		fs.ModeDir | 0755:                        true,
		fs.ModeNamedPipe | 0644:                  true,
		fs.ModeSocket | 0644:                     true,
		fs.ModeDevice | fs.ModeCharDevice | 0666: true,
	} {
		if got := mode&specialFile != 0; got != want {
			t.Errorf("%v: got %v, want %v", mode, got, want)
		}
	}
}
