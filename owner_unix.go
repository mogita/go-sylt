//go:build unix

package main

import (
	"io/fs"
	"os"
	"syscall"
)

// copyOwner gives f the owner and group of the file that it replaces. Only root can change the owner, so for other users it tries the group alone. It reports whether f has the old group in the end.
func copyOwner(f *os.File, replaced fs.FileInfo) bool {
	stat, ok := replaced.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	if err := f.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
		_ = f.Chown(-1, int(stat.Gid))
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	got, ok := info.Sys().(*syscall.Stat_t)
	return ok && got.Gid == stat.Gid
}
