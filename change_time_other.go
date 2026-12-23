//go:build !linux && !darwin

package main

import "io/fs"

func changeTime(fs.FileInfo) int { return 0 }
