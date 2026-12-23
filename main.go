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

// buildVersion falls back to the module version, which go install records.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return version
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

func main() {
	var lang string
	var showVersion bool
	flag.StringVar(&lang, "lang", "und", "3-letter ISO 639-2 language code")
	flag.BoolVar(&showVersion, "version", false, "Show version information")
	flag.Parse()

	if showVersion {
		fmt.Printf("go-sylt version %s %s/%s\n", buildVersion(), runtime.GOOS, runtime.GOARCH)
		os.Exit(0)
	}

	args := flag.Args()

	switch len(args) {
	case 0:
		fmt.Fprintf(os.Stderr, "Usage: %s [--lang <code>] [--version] <mp3_file> [lyrics_file]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  With lyrics_file: Add SYLT lyrics to MP3 file\n")
		fmt.Fprintf(os.Stderr, "  Without lyrics_file: Read and display existing SYLT lyrics from MP3 file\n")
		fmt.Fprintf(os.Stderr, "  --version: Show version information\n")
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
		fmt.Fprintf(os.Stderr, "Error: too many arguments\n")
		fmt.Fprintf(os.Stderr, "Usage: %s [--lang <code>] <mp3_file> [lyrics_file]\n", os.Args[0])
		os.Exit(1)
	}
}
