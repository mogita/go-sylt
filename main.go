package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
)

// Build-time variable set via -ldflags
var version = "dev"

const helpText = `go-sylt %s
Read and write synced lyrics (SYLT) in MP3 files.

Usage:
  go-sylt [options] <mp3>             Print the lyrics as LRC
  go-sylt [options] <mp3> <lyrics>    Add lyrics to a copy of the MP3
  go-sylt [options] <folder>          Add lyrics to a copy of each MP3 that has
                                      a lyrics file with the same name

Options:
  --lang <code>      Language of the lyrics, a 3-letter ISO 639-2 code. Writing
                     uses it as the label (default: und), reading as a filter.
  --list-languages   Print the languages of the lyrics in the MP3
  -o, --output <path>
                     Write to this file or folder, or to stdout with "-".
                     An existing MP3 file is overwritten.
  --with-plain-text  Also store the lyrics without times (USLT), for players
                     that ignore synced lyrics
  -r, --recursive    Folder: include subfolders
  --max-depth <n>    Folder: levels of subfolders for -r (default: 10)
  --parallel <n>     Folder: songs to process at the same time, up to 64
                     (default: 4, or fewer on a small CPU)
  -y, --yes          Folder: write without asking
  --logging <level>  What to report on stderr: none, error, warning or info
                     (default: info)
  --version          Show the version
  -h, --help         Show this help

Files:
  Lyrics   LRC, SRT or WebVTT, in UTF-8 or UTF-16 with a BOM
  MP3      ID3v2.3 or ID3v2.4 tag, or no tag
  Copy     "song - sylt.mp3", then "song - sylt-1.mp3" and so on
  -        Read from stdin

Exit codes:
  0  success      1  error, no result      3  no lyrics found
  4  incomplete: there is a result, but something is missing

Examples:
  go-sylt --lang eng song.mp3 song.lrc
  go-sylt -o song.mp3 song.mp3 song.lrc     Update the song itself

Author:    mogita <https://github.com/mogita>
License:   MIT <https://github.com/mogita/go-sylt/blob/main/LICENSE>
Homepage:  https://github.com/mogita/go-sylt`

const helpHint = "Run 'go-sylt --help' for usage."

// buildVersion falls back to the module version, which go install records.
func buildVersion(info *debug.BuildInfo, ok bool) string {
	if version != "dev" || !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return version
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

func main() {
	fillStandardFiles()
	handleSignals()
	exit(run(os.Args[1:]))
}

// fillStandardFiles opens the null device for stdin, stdout and stderr if they are closed. Older Go versions would give their numbers to the next files, so messages could end up in a song.
func fillStandardFiles() {
	for {
		fd, err := syscall.Open(os.DevNull, syscall.O_RDWR, 0)
		if err != nil {
			return
		}
		if fd > 2 {
			_ = syscall.Close(fd)
			return
		}
	}
}

// run does what the command line asks for and returns the exit code.
func run(args []string) int {
	msg := &messages{stdout: pipeWriter{os.Stdout}, stderr: pipeWriter{os.Stderr}, level: levelInfo}
	currentVersion := buildVersion(debug.ReadBuildInfo())
	help := fmt.Sprintf(helpText, currentVersion)
	versionText := fmt.Sprintf("go-sylt version %s %s/%s", currentVersion, runtime.GOOS, runtime.GOARCH)
	switch {
	case wants(args, "-h", "--help"):
		return msg.exitCode(msg.result(help))
	case wants(args, "--version"):
		return msg.exitCode(msg.result(versionText))
	case len(args) == 0:
		_, _ = fmt.Fprintln(msg.stderr, help)
		return exitError
	}

	c, err := parseCommand(args)
	switch {
	case err == nil && c.help.on(): // other spellings, such as -help
		return msg.exitCode(msg.result(help))
	case err == nil && c.version.on():
		return msg.exitCode(msg.result(versionText))
	}
	if err == nil {
		if c.logging.set {
			msg.level, _ = parseLogLevel(c.logging.value) // the option has checked it
		}
		err = c.validate()
	}
	if err != nil {
		return msg.exitCode(fmt.Errorf("%w\n%s", err, helpHint))
	}

	if c.listLanguages.on() {
		langs, _, err := findLyrics(c.paths[0], "", msg)
		if err == nil {
			err = msg.result(strings.Join(langs, "\n"))
		}
		return msg.exitCode(err)
	}
	if len(c.paths) == 1 && !c.folder() {
		lrc, err := readLRC(c.paths[0], c.lang.value, msg)
		if err == nil {
			err = msg.result(strings.TrimSuffix(lrc, "\n"))
		}
		return msg.exitCode(err)
	}

	opts := options{lang: defaultLang, plainText: c.plainText.on(), output: c.output.value, msg: msg}
	if c.lang.set {
		opts.lang = c.lang.value
	}
	if c.folder() {
		folderOpts := folderOptions{recursive: c.recursive.on(), parallel: min(defaultParallel, runtime.NumCPU()), yes: c.yes.on()}
		if c.maxDepth.set {
			folderOpts.maxDepth, _ = strconv.Atoi(c.maxDepth.value) // the option has checked both numbers
		}
		if c.parallel.set {
			folderOpts.parallel, _ = strconv.Atoi(c.parallel.value)
		}
		return msg.exitCode(processFolder(c.paths[0], folderOpts, opts))
	}
	return msg.exitCode(processFiles(c.paths[0], c.paths[1], opts))
}
