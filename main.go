package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
)

// Build-time variable set via -ldflags
var version = "dev"

const helpText = `go-sylt %s
Read and write synced lyrics (SYLT) in MP3 files.

Usage:
  go-sylt [options] <mp3_file> <lyrics_file>   Add lyrics to a copy of the MP3
  go-sylt <mp3_file>                           Show the lyrics in the MP3

Options (before the file names):
  --lang <code>   Lyrics language, a 3-letter ISO 639-2 code (default: und)
  --version       Show the version
  -h, --help      Show this help

Files:
  Lyrics   .lrc, .srt or .vtt, in UTF-8 or UTF-16 with a BOM
  MP3      ID3v2.3 or ID3v2.4 tag, or no tag
  Output   "song.mp3" becomes "song - sylt.mp3" in the same folder.
           The original stays unchanged. An older output file is replaced.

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

func main() {
	var lang string
	var showVersion, showHelp bool
	flag.StringVar(&lang, "lang", "und", "3-letter ISO 639-2 language code")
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

	switch len(args) {
	case 0:
		fmt.Fprint(os.Stderr, help)
		os.Exit(1)
	case 1:
		// Read and display existing SYLT from MP3 file
		mp3File := args[0]
		if err := readSYLT(mp3File); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	case 2:
		// Add SYLT lyrics to MP3 file
		mp3File := args[0]
		lyricsFile := args[1]

		normLang, err := normalizeLanguageCode(lang)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		if err := processFiles(mp3File, lyricsFile, normLang); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		fmt.Println("Successfully added SYLT lyrics to MP3 file")
	default:
		fmt.Fprintf(os.Stderr, "Error: too many arguments (options go before the file names)\n%s", helpHint)
		os.Exit(1)
	}
}
