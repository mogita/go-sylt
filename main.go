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
  -o <path>       Write the result to this path. An existing file is replaced.
  --in-place      Update the MP3 itself instead of writing a copy
  --export        Print the lyrics as LRC, or save them to a new .lrc file.
                  --lang selects the language if the MP3 has several.
  --batch         Give each MP3 in a folder the lyrics with the same name
  --version       Show the version
  -h, --help      Show this help

Files:
  Lyrics   .lrc, .srt or .vtt, in UTF-8 or UTF-16 with a BOM
  MP3      ID3v2.3 or ID3v2.4 tag, or no tag
  Output   "song.mp3" becomes "song - sylt.mp3" in the same folder, unless
           -o or --in-place is used. An older output file is replaced.
           Only --in-place changes the original.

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
	var opts options
	var export, showVersion, showHelp bool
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
	flag.BoolVar(&showVersion, "version", false, "Show version information")
	flag.BoolVar(&showHelp, "help", false, "Show this help")
	flag.BoolVar(&showHelp, "h", false, "Show this help")
	flag.Usage = func() { fmt.Fprint(os.Stderr, helpHint) }
	flag.Parse()

	help := fmt.Sprintf(helpText, buildVersion(debug.ReadBuildInfo()))
	if showHelp {
		fmt.Print(help)
		os.Exit(0)
	}

	if showVersion {
		fmt.Printf("go-sylt version %s %s/%s\n", buildVersion(debug.ReadBuildInfo()), runtime.GOOS, runtime.GOARCH)
		os.Exit(0)
	}

	args := flag.Args()

	if export {
		err := checkFlags("with --export", "export", "lang")
		if err == nil && len(args) != 1 && len(args) != 2 {
			err = errors.New("--export needs an MP3 file and at most one LRC file (options go before the file names)")
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n%s", err, helpHint)
			os.Exit(1)
		}

		langGiven := false
		flag.Visit(func(f *flag.Flag) { langGiven = langGiven || f.Name == "lang" })
		lrc, err := exportLRC(args[0], opts.lang, langGiven)
		if err == nil && len(args) == 2 {
			err = writeLRC(args[1], lrc)
		} else if err == nil {
			_, err = os.Stdout.WriteString(lrc)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if len(args) == 2 {
			fmt.Printf("Successfully exported the lyrics to %s\n", args[1])
		}
		return
	}

	if *batch {
		err := checkFlags("with --batch", "batch", "lang", "uslt", "in-place")
		if err == nil && len(args) != 1 {
			err = errors.New("--batch needs one folder (options go before the folder)")
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n%s", err, helpHint)
			os.Exit(1)
		}
		failed, err := processFolder(args[0], opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		if err != nil || failed > 0 {
			os.Exit(1)
		}
		return
	}

	switch len(args) {
	case 0:
		fmt.Fprint(os.Stderr, help)
		os.Exit(1)
	case 1:
		// Read and display existing SYLT from MP3 file
		mp3File := args[0]
		if err := checkFlags("when showing lyrics", "lang"); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n%s", err, helpHint)
			os.Exit(1)
		}
		if err := readSYLT(mp3File); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	case 2:
		// Add SYLT lyrics to MP3 file
		mp3File := args[0]
		lyricsFile := args[1]

		if opts.output != "" && opts.inPlace {
			fmt.Fprintf(os.Stderr, "Error: -o and --in-place cannot be used together\n%s", helpHint)
			os.Exit(1)
		}

		lang, err := normalizeLanguageCode(opts.lang)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		opts.lang = lang
		if err := processFiles(mp3File, lyricsFile, opts); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		if opts.uslt {
			fmt.Println("Successfully added SYLT and plain lyrics (USLT) to MP3 file")
		} else {
			fmt.Println("Successfully added SYLT lyrics to MP3 file")
		}
	default:
		fmt.Fprintf(os.Stderr, "Error: too many arguments (options go before the file names)\n%s", helpHint)
		os.Exit(1)
	}
}
