package main

import (
	"io/fs"
	"syscall"
)

// changeTime returns the time of the last change to the content or the permissions, which programs cannot set back.
func changeTime(info fs.FileInfo) syscall.Timespec { return info.Sys().(*syscall.Stat_t).Ctimespec }
