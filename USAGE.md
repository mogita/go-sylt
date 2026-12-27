# go-sylt usage guide

`go-sylt` reads and writes synced lyrics (SYLT) in MP3 files.

- [Get started](#get-started)
- [Operations](#operations)
  - [Read lyrics](#read-lyrics)
  - [Write lyrics](#write-lyrics)
    - [Folder](#folder)
- [Reference](#reference)
  - [Options](#options)
  - [Output](#output)
  - [Pipes](#pipes)
  - [Messages](#messages)
  - [Exit codes](#exit-codes)
  - [Invalid combinations](#invalid-combinations)
  - [Supported files](#supported-files)
  - [What is stored](#what-is-stored)
- [Scripts and agents](#scripts-and-agents)
- [Changes from 0.3](#changes-from-03)

## Get started

```
go-sylt [options] <mp3>             Read
go-sylt [options] <mp3> <lyrics>    Write
go-sylt [options] <folder>          Folder
```

Typical usage:

| Goal | Command | Original song |
| --- | --- | --- |
| Show the lyrics | `go-sylt song.mp3` | unchanged |
| Save the lyrics to a new file | `go-sylt song.mp3 > new.lrc` | unchanged |
| Add lyrics to a copy of the song | `go-sylt song.mp3 song.lrc` | unchanged |
| Add lyrics to the song itself | `go-sylt -o song.mp3 song.mp3 song.lrc` | **changed** |
| Add lyrics to a copy of each song in a folder | `go-sylt Album` | unchanged |
| The same with subfolders, without a question | `go-sylt -r -y Music` | unchanged |

`go-sylt` does as much as it can, and it never guesses:

- **If the command is unclear**, it stops with exit code 1 before it writes anything.
- **If a part cannot be processed**, it leaves out that part, does the rest, reports it on stderr and ends with exit code 4.

## Operations

### Read lyrics

```
go-sylt [--lang <code>] <mp3>
go-sylt --list-languages <mp3>
```

| Read lyrics | |
| --- | --- |
| Input | One MP3 file, or `-` |
| stdout | The lyrics as LRC, one `[mm:ss.mmm]text` line per lyric line. With `--list-languages`, one language code per line |
| Files written | None |
| Options | `--lang`, `--list-languages`, `--logging` |

- If the song has lyrics in several languages, `--lang` is required. Without it, the exit code is 1. `--list-languages` shows the codes.
- If the song has several lyrics in the same language, `go-sylt` prints the ones without a description. If that does not decide, it prints the last ones. The exit code is 4.
- If the song has no lyrics, or none in the language from `--lang`, the exit code is 3.
- If the tag is damaged or a part of the lyrics cannot be read, `go-sylt` prints what it can read, and the exit code is 4. If it cannot read anything, the exit code is 1.
- Lyrics that are timed by word become whole lines. Each line keeps its start time.
- The output does not contain the language. Pass the same `--lang` when you write the lyrics back.
- The shell empties an existing file after `>` before `go-sylt` starts, even if the song has no lyrics. Always save to a new file.

### Write lyrics

You can write lyrics to one song, or to a folder with many songs. The new lyrics replace the ones that a song already has in the same language, unless those have a description. Other synced data in that place, such as chords, is replaced too, with a warning, because the ID3 standard allows only one such frame per language. With `--with-plain-text`, the same applies to its plain lyrics. Other languages, all other tags, the cover and the audio stay the same.

```
go-sylt [--lang <code>] [-o <path>] [--with-plain-text] <mp3> <lyrics>
```

| Write to a file | |
| --- | --- |
| Input | The MP3 file, then the lyrics file. One of them can be `-` |
| stdout | The path of the written file |
| Files written | One, see [Output](#output) |
| Options | `--lang`, `-o`, `--with-plain-text`, `--logging` |

#### Folder

```
go-sylt [-r] [-y] [--max-depth <n>] [--parallel <n>] [--lang <code>] [-o <folder>] [--with-plain-text] <folder>
```

| Write to a folder | |
| --- | --- |
| Input | One folder |
| stdout | The path of each written file, one per line, in no fixed order |
| Files written | One copy per song that has lyrics. The original songs never change |
| Options | All except `--list-languages` |

1. **Match:** `song.mp3` gets the lyrics from `song.lrc`, `song.srt` or `song.vtt` in the same folder. The extension of the lyrics must be all lower or all upper case, such as `.lrc` or `.LRC`. Others, such as `.Lrc`, only work on file systems that ignore case, as on macOS and Windows.
2. **Ask:** `go-sylt` counts the matches and asks before it writes. Enter means no, and the exit code is then 1. `--yes` skips the question.
3. **Write:** if a song fails, the others are still written, and the exit code is 4. If no song can be written, it is 1.

```
Add lyrics to 214 songs in Album? This writes 214 new files (about 1.7 GB). [y/N]
```

| Case | Result |
| --- | --- |
| The song has no lyrics file, or an empty one | Skipped |
| The song has several lyrics files | Fails, because `go-sylt` cannot know which one is right |
| The song name ends in ` - sylt` or ` - sylt-<number>` | Skipped, because it is the result of an earlier run |
| No song has a lyrics file | No question, exit code 3 |
| The folder contains links to other folders | Not followed |
| `-r` finds subfolders below the default depth | Left out, exit code 4. If there are no lyrics in the other folders, it is 1 |
| stdout cannot be written | The run stops after the songs that are in progress, exit code 4 |
| The same folder is processed again | Writes new copies with the next free number. The question says how many songs already have a first copy, such as `song - sylt.mp3` |

To repeat only the songs that failed, write to them one by one. The errors name them.

Memory use does not grow with the number of songs.

To change the original songs, write to them one by one:

```bash
for song in Album/*.mp3; do
  go-sylt -o "$song" "$song" "${song%.mp3}.lrc"
done
```

## Reference

### Options

| Option | Value | Default | Works with | Meaning |
| --- | --- | --- | --- | --- |
| `--lang` | 3-letter [ISO 639-2](https://www.loc.gov/standards/iso639-2/php/code_list.php) code, such as `eng` or `zho` | Write, Folder: `und`. Read: the only language | Read, Write, Folder | Write, Folder: the language label for the lyrics. Read: the language to print |
| `--list-languages` | | Off | Read | Print the languages of the lyrics instead of the lyrics |
| `-o`, `--output` | File, folder or `-` | Automatic name next to the song | Write, Folder | Where to write, see [Output](#output) |
| `--with-plain-text` | | Off | Write, Folder | Also store the lyrics without times, for players that ignore synced lyrics |
| `-r`, `--recursive` | | Off | Folder | Include subfolders |
| `--max-depth` | 1 or more | 10 | Folder with `-r` | Levels of subfolders to include. Only the default limit causes exit code 4 if it leaves out deeper ones |
| `--parallel` | 1 to 64 | 4, or the number of CPU cores if that is lower | Folder | Songs to process at the same time |
| `-y`, `--yes` | | Off | Folder | Write without asking |
| `--logging` | `none`, `error`, `warning`, `info` | `info` | Read, Write, Folder | How much to report, see [Messages](#messages) |
| `--version` | | | Everything | Show the version and do nothing else |
| `-h`, `--help` | | | Everything | Show the help and do nothing else |

- Options can stand before, between or after the paths.
- `--lang eng` and `--lang=eng` are the same.
- Short options cannot be joined: use `-r -y`, not `-ry`.
- For a path that starts with `-`, add `./` in front, or put `--` before the paths.

### Output

| `-o` | Write | Folder |
| --- | --- | --- |
| Not given | New file next to the song, automatic name | New file next to each song, automatic name |
| `-o <folder>` | New file in that folder, automatic name | The same. With `-r`, the subfolders are kept |
| `-o <file>` | That file. **An existing MP3 file is overwritten** | Error |
| `-o -` | The MP3 goes to stdout | Error |

- **Automatic names** never overwrite a file, and they always end in `.mp3`. They use the first free name: `song - sylt.mp3`, `song - sylt-1.mp3`, `song - sylt-2.mp3`.
- **A new file** must have a name that ends in `.mp3`, in a folder that exists. `go-sylt` refuses other new names, because `Tagged` can be a file or a missing folder.
- **An output folder** must exist. `go-sylt` creates only the subfolders for `-r`.
- **An existing file** is overwritten without a question if it is an MP3 file or empty. `go-sylt` refuses to overwrite anything else, such as a lyrics file.

If `-o` is the song itself, `go-sylt` first writes the complete new version to `song.mp3.go-sylt.tmp`, then copies it into the song. The song keeps its permissions, links and Finder tags. If the computer crashes during the copy, the `.tmp` file is complete. Every later run with this song reports that, and an update says what to do.

### Pipes

The file name `-` means "use the pipe instead of a file".

| Place | Meaning | Example |
| --- | --- | --- |
| `<mp3>` | Read the song from stdin | `go-sylt - < song.mp3` |
| `<lyrics>` | Read the lyrics from stdin | `go-sylt song.mp3 - < song.lrc` |
| `-o -` | Write the new MP3 to stdout | `go-sylt -o - song.mp3 song.lrc > new.mp3` |

```bash
# Copy the English lyrics from one song to another
go-sylt --lang eng a.mp3 | go-sylt --lang eng b.mp3 -

# Use go-sylt as a filter
curl -s https://example.com/song.mp3 | go-sylt -o - - song.lrc > new.mp3
```

- When writing, a song from stdin has no name, so it needs `-o <file>` or `-o -`.
- There is only one stdin, so the song and the lyrics cannot both be `-`.
- Do not use `>` with the song itself: `go-sylt -o - song.mp3 song.lrc > song.mp3` empties it before `go-sylt` starts. Use `-o song.mp3`.
- On Windows, use PowerShell 7.4 or newer, or `cmd`. Older PowerShell versions change the data in `|` and `>`. No PowerShell version supports `<`, so give the file name instead, or use `cmd`.

### Messages

stdout contains only results: lyrics, paths or the MP3. All messages go to stderr. An error is anything that makes the exit code other than 0. A warning does not change the exit code.

| `--logging` | Errors | Warnings | Progress and summary |
| --- | --- | --- | --- |
| `info` | yes | yes | yes |
| `warning` | yes | yes | no |
| `error` | yes | no | no |
| `none` | no | no | no |

The question before a folder run always appears on stderr, whatever the level.

Some programs mark a tag as encoded (unsynchronised) without encoding it, so a few texts can be read in two ways. If the rest of the tag does not settle it, `go-sylt` prints one line with both readings and the one it uses:

```
Warning: TIT2 can be "N" or "一", using "N"
```

Check the new file, and correct the text with a tag editor if needed. To check before the song itself changes, write to a new file first. Reading prints the line only for the lyrics that it prints.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success. The result is complete |
| 1 | Error or wrong usage. There is no usable result. This includes answering the question with no |
| 3 | No lyrics found: none in the song, in the lyrics file or in the language from `--lang`, or no song in the folder has a lyrics file. If something cannot be read or is left out, the code is 1 instead, because the lyrics can be there |
| 4 | Incomplete. There is a result, but something is missing: lyrics that cannot be read, other lyrics in the same language, songs in a folder that failed, subfolders below the default depth, or the path of a new file, because stdout cannot be written |
| 141 | Stopped, because the reader of a pipe closed it, as in `go-sylt -y Album \| head -1`. No half-written song stays behind. A script cannot turn this off by ignoring SIGPIPE |
| 129, 130, 143 | Stopped by a closed terminal, Ctrl-C or a termination signal. No half-written song stays behind, and a shell loop around `go-sylt` stops too |

### Invalid combinations

`go-sylt` exits with 1 before it writes anything if the command line is invalid, for example:

| Combination | Reason |
| --- | --- |
| No path, or more than two | `go-sylt` needs one or two |
| The same option with two different values | `go-sylt` cannot know which one is right |
| An option without its value, or with an empty one, such as `-o ""` | `go-sylt` cannot know what is meant |
| `--list-languages` with `--lang`, a second path or a folder | It lists all languages of one song |
| Read with `-o` or `--with-plain-text` | They only apply to writing. Use `>` to save the lyrics |
| `-r`, `--max-depth`, `--parallel` or `--yes` without a folder | They only apply to folders |
| `--max-depth` without `-r` | There are no subfolders to limit |
| A folder with `-o <file>` or `-o -` | Many songs cannot go to one place |
| `-o` with a new path that does not end in `.mp3` | It can be a file or a missing folder |
| A folder and a second path | The lyrics are matched by name |
| `-` as the song and as the lyrics | There is only one stdin |
| Write with `-` as the song, and no `-o <file>` or `-o -` | An automatic name needs a file name |
| A folder without `--yes`, and no terminal to ask on | Nobody can answer the question |

### Supported files

`go-sylt` checks the content of a file, not its extension. Names only matter for [matching files in a folder](#folder) and for a [new output file](#output).

**Songs:** MP3 files with an ID3v2.3 tag, an ID3v2.4 tag or no tag. Convert ID3v2.2 tags first, for example with [Kid3](https://kid3.kde.org). Free-format MP3 files are only recognized if they have a tag. If a tag is damaged, reading prints what it can find and ends with exit code 4, and writing is refused.

**Lyrics:** UTF-8, or UTF-16 with a BOM.

| Format | Recognized by |
| --- | --- |
| LRC | `[00:12.00]text` |
| SRT | `00:00:12,000 --> 00:00:15,000`, with a comma or a dot |
| WebVTT | The header `WEBVTT` in the first line with text, or times without hours: `00:12.000 --> 00:15.000` |

Without a `WEBVTT` header, `go-sylt` counts the lines with a time in brackets and the lines with an SRT or WebVTT time, and the larger number decides whether the file is LRC. In a tie, a valid SRT or WebVTT time wins. Between SRT and WebVTT, the first valid time decides. End times and formatting tags such as `<i>` or `{\an8}` are left out. The LRC `[offset:]` tag is applied, and its other tags, such as `[ti:]`, are ignored. Only background vocals, such as `[bg:<00:01.20>oh]`, are reported, because they are lyrics that are left out.

The same rule applies to all three formats: lyrics without a valid start time are left out, stderr names their line numbers, and the exit code is 4. If an SRT or WebVTT time is not valid, stderr names the line of the time. This is also the case if `-o` overwrites the song itself. If nothing can be read, `go-sylt` writes nothing and exits with 1. An empty file counts as no lyrics, so the exit code is 3.

### What is stored

| | ID3v2.3 | ID3v2.4, or no tag before |
| --- | --- | --- |
| Synced lyrics | SYLT frame, UTF-16 with BOM | SYLT frame, UTF-8 |
| With `--with-plain-text` | Also a USLT frame, UTF-16 with BOM | Also a USLT frame, UTF-8 |

- Times are in milliseconds.
- Each synced line except the first starts with a line break, as in the example of the ID3 standard. Without it, some players show all lines as one.
- The tag version stays the same. A song without a tag gets an ID3v2.4 tag.

## Scripts and agents

1. Pass `--yes` for folders. Without a terminal, `go-sylt` cannot ask.
2. Check the exit code: 0 is a complete result, 4 an incomplete one, 3 means no lyrics, and any other code means no usable result. In a pipe, bash only reports the last command unless `set -o pipefail` is on.
3. Take the path of a new file from stdout. The number in an automatic name cannot be predicted.
4. Do not parse stderr, because its text can change in any version. Use `--logging error` to keep it short.
5. Use `--list-languages` to find the languages of a song.

```bash
new=$(go-sylt --logging error song.mp3 song.lrc) || exit 1
```

## Changes from 0.3

`go-sylt song.mp3` and `go-sylt --lang eng song.mp3 song.lrc` still work. `--lang`, `--version` and `--help` already exist in 0.3, and all other options are new.

| Case | 0.3 | 1.x |
| --- | --- | --- |
| Writing the same song again | Replaces `song - sylt.mp3` | Writes `song - sylt-1.mp3` |
| Lyrics in the same language | Kept next to the new ones | Replaced |
| stdout when writing | A success message | The path of the new file |
| stdout when reading | `Language: eng`, then `[00:01.000] text` | `[00:01.000]text`. `--list-languages` prints the language |
| Reading a song with several languages | Shows all of them | Needs `--lang` |
| Reading a song with several lyrics in the same language | Shows all of them | Prints one of them, with exit code 4 |
| `--lang` when reading | Ignored | Selects the language |
| Lyrics format | Decided by the extension | Decided by the content |
| Exit code if the song has no lyrics | 1 | 3 |
| Exit code if the lyrics cannot be read | 0 | 1 |
| Exit code if only a part of the lyrics can be read | 0 | 4 |
| Exit code for an unknown option | 2 | 1 |
