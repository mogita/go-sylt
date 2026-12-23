//go:build !unix

package main

import (
	"io/fs"
	"os"
)

// copyOwner has nothing to do on systems without group permissions.
func copyOwner(*os.File, fs.FileInfo) bool { return true }
