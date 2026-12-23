//go:build unix

package main

import (
	"io/fs"
	"os"
	"syscall"
)

// copyOwner gives f the owner and group of the file that it replaces. Only root can change the owner, so for other users it tries the group alone.
func copyOwner(f *os.File, replaced fs.FileInfo) {
	stat, ok := replaced.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	if err := f.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
		_ = f.Chown(-1, int(stat.Gid))
	}
}
