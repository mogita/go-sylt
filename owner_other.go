//go:build !unix

package main

import (
	"io/fs"
	"os"
)

func copyOwner(*os.File, fs.FileInfo) {}
