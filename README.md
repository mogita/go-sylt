<p align="center">
  <h3 align="center">GO SYLT</h3>
  <p align="center">A pretty convenient CLI tool that reads and writes synced lyrics to MP3 files in SYLT (SYnchronized Lyrics/Text) format.</p>
  <p align="center">
    <a href="/LICENSE"><img alt="Software License" src="https://img.shields.io/badge/license-MIT-brightgreen.svg?style=flat-square"></a>
    <a href="https://goreportcard.com/report/github.com/mogita/go-sylt"><img alt="Go Report Card" src="https://goreportcard.com/badge/github.com/mogita/go-sylt?style=flat-square"></a>
    <a href="https://coveralls.io/github/mogita/go-sylt?branch=main"><img alt="Coverage Status" src="https://img.shields.io/coveralls/mogita/go-sylt/main.svg?style=flat-square"></a>
  </p>
</p>

## Features

- Supported input formats: LRC, SRT, and VTT
- Configurable language codes (case-insensitive 3-letter ISO 639-2 codes, e.g. `eng`, `zho`, `und`)
- Read and display existing SYLT lyrics from MP3 files
- Creates output files with " - sylt" suffix to preserve originals
- Can also write plain lyrics (USLT) for players that ignore SYLT
- Export the lyrics from an MP3 file to a new LRC file
- Batch mode for a whole folder of songs
- Choose another output path with `-o`, or update the MP3 itself with `--in-place`

> Still, backing up originals is recommended.

## Install

macOS or Linux with [Homebrew](https://brew.sh):

```bash
brew install mogita/tap/go-sylt
```

Windows with winget:

```powershell
winget install mogita.go-sylt
```

Windows with [Scoop](https://scoop.sh):

```powershell
scoop bucket add mogita https://github.com/mogita/scoop-bucket
scoop install go-sylt
```

Debian and Ubuntu:

```bash
curl -1sLf https://dl.cloudsmith.io/public/mogita/go-sylt/cfg/setup/bash.deb.sh | sudo -E bash
sudo apt install go-sylt
```

Fedora and RHEL:

```bash
curl -1sLf https://dl.cloudsmith.io/public/mogita/go-sylt/cfg/setup/bash.rpm.sh | sudo -E bash
sudo dnf install go-sylt
```

Arch Linux, with the `.pkg.tar.zst` file from [Releases](https://github.com/mogita/go-sylt/releases):

```bash
sudo pacman -U ./go-sylt-*.pkg.tar.zst
```

Go 1.21 or above:

```bash
go install github.com/mogita/go-sylt@latest
```

Binaries for Linux, macOS and Windows are on the [Releases](https://github.com/mogita/go-sylt/releases) page.

## Usage

```bash
go-sylt [options] <mp3_file> [lyrics_file]
```

Run `go-sylt --help` for all options.

> Currently `go-sylt` supports ID3v2.3 and ID3v2.4 tags only. For MP3 files with older or unsupported ID3 versions, please convert them to a supported version first. You can use tools like [Kid3](https://kid3.kde.org) for this purpose.

### Batch mode

```bash
go-sylt [options] --batch <folder>
```

Every MP3 file directly in the folder gets the lyrics with the same name. `song.mp3` takes the first of `song.lrc`, `song.srt` and `song.vtt` that exists. Songs without lyrics and existing " - sylt" files are skipped. The command lists every song, and its exit code is 1 if a song failed.

### Examples

```bash
# Write SYLT lyrics to MP3 file
go-sylt song.mp3 lyrics.lrc

# Write lyrics and specify English language
go-sylt --lang eng song.mp3 lyrics.srt

# Write lyrics using VTT format in Chinese
go-sylt --lang zho song.mp3 subtitles.vtt

# Read existing SYLT lyrics from MP3 file and display
go-sylt song.mp3
```

### Export lyrics

```bash
# Save the lyrics to a new LRC file
go-sylt --export song.mp3 lyrics.lrc

# Print the lyrics as LRC
go-sylt --export song.mp3
```

You can edit the LRC file and add it to the MP3 file again. An existing LRC file is never replaced. If the lyrics are timed by word, the export keeps only the start time of each line. If the MP3 file has lyrics in several languages, choose one with `--lang`.

On Windows, give a file name instead of using `>`, because PowerShell can damage non-Latin text.

### Language codes

`--lang` accepts any 3-letter ISO 639-2 code and is case-insensitive (`ENG`, `Eng`, and `eng` are all accepted and stored as `eng`). Common values:

- `eng` — English
- `zho` — Chinese
- `jpn` — Japanese
- `kor` — Korean
- `spa` — Spanish
- `fra` — French
- `deu` — German
- `und` — undetermined (default)

For the full list, see the [ISO 639-2 language code list](https://www.loc.gov/standards/iso639-2/php/code_list.php).

An MP3 file can have lyrics in several languages. New lyrics replace the ones that the file already has in the same language, unless those have a description.

### Plain lyrics

Some players ignore SYLT and show no lyrics. With `--uslt`, `go-sylt` also writes the lyrics as plain text without timestamps, in a USLT frame:

```bash
go-sylt --lang eng --uslt song.mp3 lyrics.lrc
```

Plain lyrics that the file already has in the same language are replaced, unless they have a description. All other plain lyrics stay as they are.

## Output

The tool creates a new MP3 file with the same name as the input file but with " - sylt" appended before the extension. For example:

- Input: `song.mp3` → Output: `song - sylt.mp3`

Use `-o` to choose another path, or `--in-place` to update the input file itself:

```bash
go-sylt -o tagged/song.mp3 song.mp3 lyrics.lrc
go-sylt --in-place song.mp3 lyrics.lrc
```

With `-o`, an existing file is replaced, and the folder must already exist.

`--in-place` writes a new file first and then replaces the input file with it. If anything fails, or if another program changes the file at the same time, the input file stays as it is. Other hard links to it keep the old content, and extra file data such as Finder tags is lost.

On macOS and Linux, permissions and access control lists stay the same. The owner and group stay the same where the system allows it. Otherwise the file gets yours, and nobody else gets more access than before. On Windows, permissions that were set on the file itself are lost.

## Encoding

Lyrics files must be UTF-8, or UTF-16 with a BOM.

When writing SYLT frames, `go-sylt` always uses:

- **Text encoding:** UTF-16 with BOM (ID3v2 encoding byte `0x01`) in ID3v2.3 tags, UTF-8 (`0x03`) in ID3v2.4 tags
- **Timestamp format:** absolute milliseconds (`0x02`)
- **Content type:** lyrics (`0x01`)

ID3v2.3 does not define UTF-8. The tag version of the input file never changes, and a file without a tag gets an ID3v2.4 tag. When reading SYLT frames, all four ID3v2 text encodings are supported (ISO-8859-1, UTF-16 with BOM, UTF-16 big-endian, UTF-8) so files written by other tools are readable.

If you need to write a SYLT frame in another encoding, please open an issue describing your use case.

## Credits

- [github.com/bogem/id3v2/v2](https://github.com/bogem/id3v2) - ID3v2 tag manipulation
- Package repository hosting is graciously provided by [Cloudsmith](https://cloudsmith.com)


## Contributing

Contributions are welcome! Should you find any issues or have any suggestions, kindly submit an issue or PR with the provided templates. Thank you!

## Development

- Go 1.21 or above
- [golangci-lint](https://golangci-lint.run/) for linting

```bash
# Run tests
go test -v

# Run linter
golangci-lint run
```

## Releasing

Visit the [Releases](https://github.com/mogita/go-sylt/releases) page, create a release on the `main` branch with a tag in the format of `vX.Y.Z` or `vX.Y.Z-rc1`. The workflow builds the binaries and publishes them to every package registry. Pre-releases only go to the Releases page.

The workflow needs two repository secrets: `PACKAGES_TOKEN`, a classic GitHub token with the `public_repo` scope, and `CLOUDSMITH_API_KEY`.

## License

MIT © [mogita](https://github.com/mogita)