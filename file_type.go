package main

import "io/fs"

// specialFile matches folders, pipes, sockets and devices. fs.FileMode.IsRegular would also refuse normal files in a OneDrive folder on Windows, because Go sets ModeIrregular for them.
const specialFile = fs.ModeDir | fs.ModeNamedPipe | fs.ModeSocket | fs.ModeDevice
