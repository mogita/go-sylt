<p align="center">
  <h3 align="center">GO SYLT</h3>
  <p align="center">A pretty convenient CLI tool that reads and writes synced lyrics (SYLT) in MP3 files.</p>
  <p align="center">
    <a href="/LICENSE"><img alt="Software License" src="https://img.shields.io/badge/license-MIT-brightgreen.svg?style=flat-square"></a>
    <a href="https://coveralls.io/github/mogita/go-sylt?branch=main"><img alt="Coverage Status" src="https://img.shields.io/coveralls/mogita/go-sylt/main.svg?style=flat-square"></a>
  </p>
</p>

`go-sylt` stores the lyrics inside the song, so they stay with it wherever it goes, and players can show each line at the right time.

## Features

- Adds lyrics from LRC, SRT and WebVTT files
- Prints the lyrics of a song as LRC
- Handles one song, or a folder with many songs
- Writes to a copy, unless you choose to update the song itself
- Supports lyrics in several languages
- Works in pipes and scripts

> Still, backing up originals is recommended.

## Works with

These apps read the synced lyrics that `go-sylt` writes:

- [Navidrome](https://www.navidrome.org)
- [Music Assistant](https://www.music-assistant.io)
- [Kodi](https://kodi.tv) with the CU LRC Lyrics add-on
- [Tauon](https://tauonmusicbox.rocks)

For players that only show plain lyrics, add `--with-plain-text` to store both.

## Install

macOS or Linux with [Homebrew](https://brew.sh):

```bash
brew install mogita/tap/go-sylt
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
# Add English lyrics to a copy of the song: "song - sylt.mp3"
go-sylt --lang eng song.mp3 song.lrc

# Print the lyrics of a song
go-sylt "song - sylt.mp3"

# Add the lyrics to the song itself
go-sylt --lang eng song.mp3 song.lrc -o song.mp3

# Add lyrics to a copy of each song in a folder: a.mp3 gets a.lrc. It asks first.
go-sylt --lang eng Album
```

The [usage guide](USAGE.md) explains all options, supported files, pipes and exit codes. `go-sylt --help` shows a summary.

## Credits

- [github.com/bogem/id3v2/v2](https://github.com/bogem/id3v2) checks the written tags in the tests
- Package repository hosting is graciously provided by [Cloudsmith](https://cloudsmith.com)

## Contributing

Contributions are welcome! If you find a problem or have a suggestion, please open an issue or a PR. Thank you!

## Development

- Go 1.21 or above
- [golangci-lint](https://golangci-lint.run/) v2 for linting

```bash
# Run tests
go test -v

# Run linter
golangci-lint run
```

## Releasing

Visit the [Releases](https://github.com/mogita/go-sylt/releases) page, create a release on the `main` branch with a tag in the format of `vX.Y.Z` or `vX.Y.Z-rc1`. The workflow builds the binaries, publishes them to every package registry and opens a PR for winget. Pre-releases only go to the Releases page.

The workflow needs two repository secrets: `PACKAGES_TOKEN`, a classic GitHub token with the `public_repo` scope, and `CLOUDSMITH_API_KEY`.

## License

MIT © [mogita](https://github.com/mogita)