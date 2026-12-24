package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

// Build-time variable set via -ldflags
var version = "dev"

const helpText = `go-sylt %s
Read and write synced lyrics (SYLT) in MP3 files.

Usage:
  go-sylt [options] <mp3_file> <lyrics_file>   Add lyrics to a copy of the MP3
  go-sylt [options] --batch <folder>           Add lyrics to a whole folder
  go-sylt <mp3_file>                           Show the lyrics in the MP3
  go-sylt --export <mp3_file> [lrc_file]       Export the lyrics as LRC

Options (before the file names):
  --lang <code>   Lyrics language, a 3-letter ISO 639-2 code (default: und)
  --uslt          Also add plain lyrics (USLT), for players that ignore SYLT
  -o <path>       Write the result to this new file
  --in-place      Update the MP3 itself instead of writing a copy
  --export        Print the lyrics as LRC, or save them to a new .lrc file.
                  --lang selects the language if the MP3 has several.
  --batch         Give each MP3 in a folder the lyrics with the same name
  --logging <level>
                  How much to report on stderr: none, error, warning or info
                  (default: info)
  --version       Show the version
  -h, --help      Show this help

Files:
  Lyrics   LRC, SRT or WebVTT, in UTF-8 or UTF-16 with a BOM
  MP3      ID3v2.3 or ID3v2.4 tag, or no tag
  Output   "song.mp3" becomes "song - sylt.mp3" in the same folder, unless
           -o or --in-place is used. An older output file is replaced.
           Only --in-place changes the original.
           The content decides what a file is, not its extension.

Exit codes:
  0  success      1  error, no result      3  no lyrics found
  4  incomplete: there is a result, but something is missing

Examples:
  go-sylt --lang eng song.mp3 song.lrc
  go-sylt "song - sylt.mp3"

Author:    mogita <https://github.com/mogita>
License:   MIT <https://github.com/mogita/go-sylt/blob/main/LICENSE>
Homepage:  https://github.com/mogita/go-sylt
`

const helpHint = "Run 'go-sylt --help' for usage.\n"

// buildVersion falls back to the module version, which go install records.
func buildVersion(info *debug.BuildInfo, ok bool) string {
	if version != "dev" || !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return version
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

// checkFlags returns an error if the command line sets an option that is not in allowed. The mode completes the message, as in "when showing lyrics".
func checkFlags(mode string, allowed ...string) error {
	var err error
	flag.Visit(func(f *flag.Flag) {
		if err == nil && !slices.Contains(allowed, f.Name) {
			err = fmt.Errorf("%s%s cannot be used %s", strings.Repeat("-", min(len(f.Name), 2)), f.Name, mode)
		}
	})
	return err
}

func main() {
	handleSignals()
	exit(run())
}

// run does what the command line asks for and returns the exit code.
func run() int {
	msg := &messages{stdout: os.Stdout, stderr: os.Stderr, level: levelInfo}
	opts := options{msg: msg}
	var export, showVersion, showHelp bool
	flag.CommandLine.Init("go-sylt", flag.ContinueOnError)
	flag.StringVar(&opts.lang, "lang", "und", "3-letter ISO 639-2 language code")
	flag.BoolVar(&opts.uslt, "uslt", false, "Also add plain lyrics (USLT)")
	flag.Func("o", "Output path", func(path string) error {
		if path == "" {
			return errors.New("the path is empty")
		}
		opts.output = path
		return nil
	})
	flag.BoolVar(&opts.inPlace, "in-place", false, "Update the MP3 itself")
	flag.BoolVar(&export, "export", false, "Export the lyrics as LRC")
	batch := flag.Bool("batch", false, "Add lyrics to every MP3 in a folder")
	flag.Func("logging", "How much to report", func(name string) (err error) {
		msg.level, err = parseLogLevel(name)
		return err
	})
	flag.BoolVar(&showVersion, "version", false, "Show version information")
	flag.BoolVar(&showHelp, "help", false, "Show this help")
	flag.BoolVar(&showHelp, "h", false, "Show this help")
	flag.Usage = func() { fmt.Fprint(os.Stderr, helpHint) }
	if err := flag.CommandLine.Parse(os.Args[1:]); err != nil {
		return exitError // Parse has already printed it
	}

	help := fmt.Sprintf(helpText, buildVersion(debug.ReadBuildInfo()))
	if showHelp {
		return msg.exitCode(msg.result(strings.TrimSuffix(help, "\n")))
	}
	if showVersion {
		return msg.exitCode(msg.result(fmt.Sprintf("go-sylt version %s %s/%s", buildVersion(debug.ReadBuildInfo()), runtime.GOOS, runtime.GOARCH)))
	}

	args := flag.Args()
	usageError := func(err error) int {
		fmt.Fprintf(os.Stderr, "Error: %v\n%s", err, helpHint)
		return exitError
	}

	if export {
		if err := checkFlags("with --export", "export", "lang", "logging"); err != nil {
			return usageError(err)
		}
		if len(args) != 1 && len(args) != 2 {
			return usageError(errors.New("--export needs an MP3 file and at most one LRC file (options go before the file names)"))
		}

		langGiven := false
		flag.Visit(func(f *flag.Flag) { langGiven = langGiven || f.Name == "lang" })
		lrc, err := exportLRC(args[0], opts.lang, langGiven, msg)
		if err == nil && len(args) == 2 {
			if err = writeLRC(args[1], lrc); err == nil {
				err = msg.result(args[1])
			}
		} else if err == nil {
			err = msg.result(strings.TrimSuffix(lrc, "\n"))
		}
		return msg.exitCode(err)
	}

	if len(args) == 0 && !*batch {
		fmt.Fprint(os.Stderr, help)
		return exitError
	}
	if len(args) == 1 && !*batch {
		if err := checkFlags("when showing lyrics", "lang", "logging"); err != nil {
			return usageError(err)
		}
		return msg.exitCode(readSYLT(args[0], msg))
	}

	lang, err := normalizeLanguageCode(opts.lang)
	if err != nil {
		return msg.exitCode(err)
	}
	opts.lang = lang

	if *batch {
		if err := checkFlags("with --batch", "batch", "lang", "uslt", "in-place", "logging"); err != nil {
			return usageError(err)
		}
		if len(args) != 1 {
			return usageError(errors.New("--batch needs one folder (options go before the folder)"))
		}
		return msg.exitCode(processFolder(args[0], opts))
	}
	if len(args) > 2 {
		return usageError(errors.New("too many arguments (options go before the file names)"))
	}
	if opts.output != "" && opts.inPlace {
		return usageError(errors.New("-o and --in-place cannot be used together"))
	}
	return msg.exitCode(processFiles(args[0], args[1], opts))
}
