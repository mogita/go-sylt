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

- Prints the synced lyrics of an MP3 file as LRC
- Adds lyrics from LRC, SRT and WebVTT files, recognized by their content
- Handles one song, or a folder with many songs
- Never changes the original song, unless you ask for it
- Supports lyrics in several languages
- Can also store plain lyrics (USLT) for players that ignore SYLT
- Works in pipes and scripts, with clear exit codes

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
# Print the lyrics of a song
go-sylt song.mp3

# Add English lyrics to a copy of the song: "song - sylt.mp3"
go-sylt --lang eng song.mp3 song.lrc

# Add the lyrics to the song itself
go-sylt -o song.mp3 --lang eng song.mp3 song.lrc

# Add lyrics to a copy of each song that has a lyrics file with the same name.
# It asks before it writes. Add -r to include subfolders.
go-sylt --lang eng Album
```

The [usage guide](USAGE.md) explains all options, pipes, exit codes and supported files. `go-sylt --help` shows a summary.

> `go-sylt` supports ID3v2.3 and ID3v2.4 tags. Convert older tags first, for example with [Kid3](https://kid3.kde.org).

## Credits

- [github.com/bogem/id3v2/v2](https://github.com/bogem/id3v2) - checks the written tags in the tests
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