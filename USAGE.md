# go-sylt usage guide

> **Status:** this guide describes version 1.0, which is not released yet. Earlier versions work differently, see [Changes from 0.3.0](#changes-from-030). `go-sylt --version` shows the installed version.

go-sylt reads and writes synced lyrics (SYLT) in MP3 files.

- **Start here:** [Choose a command](#choose-a-command)
- **Operations:** [Read](#read), [Write](#write), [Folder](#folder)
- **Reference:** [Options](#options), [Output](#output), [Pipes](#pipes), [Messages](#messages), [Exit codes](#exit-codes), [Invalid combinations](#invalid-combinations), [Supported files](#supported-files), [What is stored](#what-is-stored)
- **Automation:** [Scripts and agents](#scripts-and-agents), [Stability](#stability)

## Choose a command

```
go-sylt [options] <mp3>             Read
go-sylt [options] <mp3> <lyrics>    Write
go-sylt [options] <folder>          Folder
```

The paths decide the operation. Options only change the details.

| Goal | Command | Original song |
| --- | --- | --- |
| Show the lyrics | `go-sylt song.mp3` | unchanged |
| Save the lyrics to a file | `go-sylt song.mp3 > song.lrc` | unchanged |
| Add lyrics to a copy of the song | `go-sylt song.mp3 song.lrc` | unchanged |
| Add lyrics to the song itself | `go-sylt -o song.mp3 song.mp3 song.lrc` | **changed** |
| Add lyrics to a copy of each song in a folder | `go-sylt Album` | unchanged |
| The same with subfolders, without a question | `go-sylt -r -y Music` | unchanged |

## Operations

### Read

```
go-sylt [--lang <code>] <mp3>
```

| | |
| --- | --- |
| Input | One MP3 file, or `-` |
| stdout | The lyrics as LRC, one `[mm:ss.mmm]text` line per lyric line |
| Files written | None |
| Options | `--lang`, `--logging` |

- If the song has lyrics in several languages, `--lang` is required. Without it, go-sylt lists the languages and exits with 1.
- If the song has no lyrics, or none in the language from `--lang`, the exit code is 3.
- Lyrics that are timed by word become whole lines. Each line keeps its start time.

### Write

```
go-sylt [--lang <code>] [-o <path>] [--with-plain-text] <mp3> <lyrics>
```

| | |
| --- | --- |
| Input | The MP3 file, then the lyrics file. One of them can be `-` |
| stdout | The path of the written file |
| Files written | One, see [Output](#output) |
| Options | `--lang`, `-o`, `--with-plain-text`, `--logging` |

The new lyrics replace the lyrics that the song has in the same language. Other languages, all other tags, the cover and the audio stay the same.

### Folder

```
go-sylt [-r] [-y] [--max-depth <n>] [--parallel <n>] [--lang <code>] [-o <folder>] [--with-plain-text] <folder>
```

| | |
| --- | --- |
| Input | One folder |
| stdout | The path of each written file, one per line, in no fixed order |
| Files written | One copy per song that has lyrics. The original songs never change |
| Options | All |

1. **Match:** `song.mp3` gets the lyrics from `song.lrc`, `song.srt` or `song.vtt` in the same folder. The extensions can be in upper or lower case.
2. **Ask:** go-sylt counts the matches and asks before it writes. Enter means no, and the exit code is then 1. `--yes` skips the question.
3. **Write:** a song that fails does not stop the others. The exit code is 1 if any song failed.

```
Add lyrics to 214 songs in Album? This writes 214 new files (about 1.7 GB). [y/N]
```

| Case | Result |
| --- | --- |
| The song has no lyrics file | Skipped |
| The song has several lyrics files | Fails, because go-sylt cannot know which one is right |
| The song name ends in ` - sylt` or ` - sylt-<number>` | Skipped, because it is the result of an earlier run |
| No song has a lyrics file | No question, exit code 3 |
| The folder contains links to other folders | Not followed |
| The same folder is processed again | Writes new copies with the next free number |

Memory use does not grow with the number of songs.

To change the original songs, run Write on each of them:

```bash
for song in Album/*.mp3; do
  go-sylt -o "$song" "$song" "${song%.mp3}.lrc"
done
```

## Options

| Option | Value | Default | Works with | Meaning |
| --- | --- | --- | --- | --- |
| `--lang` | 3-letter [ISO 639-2](https://www.loc.gov/standards/iso639-2/php/code_list.php) code, such as `eng` or `zho` | Write, Folder: `und`. Read: the only language | Read, Write, Folder | Write, Folder: the language label for the lyrics. Read: the language to print |
| `-o`, `--output` | File, folder, `-` or no value | No value | Write, Folder | Where to write, see [Output](#output) |
| `--with-plain-text` | | Off | Write, Folder | Also store the lyrics without times, for players that ignore synced lyrics |
| `-r`, `--recursive` | | Off | Folder | Include subfolders |
| `--max-depth` | 1 or more | 10 | Folder with `-r` | Levels of subfolders to include. go-sylt warns if it leaves out deeper ones |
| `--parallel` | 1 to 64 | 4, or the number of CPU cores if that is lower | Folder | Songs to process at the same time |
| `-y`, `--yes` | | Off | Folder | Write without asking |
| `--logging` | `none`, `error`, `warning`, `info` | `info` | Read, Write, Folder | How much to report, see [Messages](#messages) |
| `--version` | | | Everything | Show the version and do nothing else |
| `-h`, `--help` | | | Everything | Show the help and do nothing else |

- Options can stand before, between or after the paths.
- `--lang eng` and `--lang=eng` are the same.
- Short options cannot be joined: use `-r -y`, not `-ry`.
- For a path that starts with `-`, add `./` in front, or put `--` before the paths.

## Output

| `-o` | Write | Folder |
| --- | --- | --- |
| Not given, or without a value | New file next to the song, automatic name | New file next to each song, automatic name |
| `-o <folder>` | New file in that folder, automatic name | The same. With `-r`, the subfolders are kept |
| `-o <file>` | That file. **An existing MP3 file is overwritten** | Error |
| `-o -` | The MP3 goes to stdout | Error |

- **Automatic names** never overwrite a file. They use the first free name: `song - sylt.mp3`, `song - sylt-1.mp3`, `song - sylt-2.mp3`.
- **`-o` without a value** works only as the last word or directly before another option. Otherwise the next word is its value.
- **A path that does not exist** is taken as a file name. go-sylt creates only the subfolders for `-r`, so the output folder itself must exist.
- **An existing file** must be an MP3 file or empty. go-sylt refuses to overwrite anything else, such as a lyrics file.

If `-o` is the song itself, go-sylt first writes the complete new version to `song.mp3.go-sylt.tmp`, then copies it into the song. The song keeps its permissions, links and Finder tags. If the computer crashes during the copy, the `.tmp` file is complete, and the next run says what to do.

## Pipes

The file name `-` means "use the pipe instead of a file".

| Place | Meaning | Example |
| --- | --- | --- |
| `<mp3>` | Read the song from stdin | `go-sylt - < song.mp3` |
| `<lyrics>` | Read the lyrics from stdin | `go-sylt song.mp3 - < song.lrc` |
| `-o -` | Write the new MP3 to stdout | `go-sylt -o - song.mp3 song.lrc > new.mp3` |

```bash
# Copy the lyrics from one song to another
go-sylt a.mp3 | go-sylt b.mp3 -

# Use go-sylt as a filter
curl -s https://example.com/song.mp3 | go-sylt -o - - song.lrc > new.mp3
```

- When writing, a song from stdin has no name, so it needs `-o <file>` or `-o -`.
- There is only one stdin, so the song and the lyrics cannot both be `-`.
- On Windows, use PowerShell 7.4 or newer, or `cmd`. Older PowerShell versions change the data in `|` and `>`.

## Messages

stdout contains only results: lyrics, paths or the MP3. All messages go to stderr.

| `--logging` | Errors | Warnings | Progress and summary |
| --- | --- | --- | --- |
| `info` | yes | yes | yes |
| `warning` | yes | yes | no |
| `error` | yes | no | no |
| `none` | no | no | no |

The question before a folder run always appears on stderr, whatever the level.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Error, wrong usage, a song in the folder failed, or the question was answered with no |
| 3 | No lyrics found: none in the song, or no song in the folder has a lyrics file |
| 130 | Interrupted, for example with Ctrl-C. No half-written song stays behind |

## Invalid combinations

go-sylt exits with 1 before it writes anything:

| Combination | Reason |
| --- | --- |
| No path, or more than two | go-sylt needs one or two |
| The same option with two different values | go-sylt cannot know which one is right |
| Read with `-o` or `--with-plain-text` | They only apply to writing. Use `>` to save the lyrics |
| `-r`, `--max-depth`, `--parallel` or `--yes` without a folder | They only apply to folders |
| `--max-depth` without `-r` | There are no subfolders to limit |
| A folder with `-o <file>` or `-o -` | Many songs cannot go to one place |
| A folder and a second path | The lyrics are matched by name |
| `-` as the song and as the lyrics | There is only one stdin |
| Write with `-` as the song, and no `-o <file>` or `-o -` | An automatic name needs a file name |
| A folder without `--yes`, and no terminal to ask on | Nobody can answer the question |

## Supported files

go-sylt checks the content of a file, not its extension. The only exception is [matching files in a folder](#folder), which goes by name.

**Songs:** MP3 files with an ID3v2.3 tag, an ID3v2.4 tag or no tag. Convert ID3v2.2 tags first, for example with [Kid3](https://kid3.kde.org). If a tag is damaged, reading shows what it can find and warns, and writing is refused.

**Lyrics:** UTF-8, or UTF-16 with a BOM.

| Format | Recognized by |
| --- | --- |
| LRC | `[00:12.00]text` |
| SRT | `00:00:12,000 --> 00:00:15,000` |
| WebVTT | `WEBVTT` in the first line, or `00:12.000 --> 00:15.000` |

End times and formatting tags such as `<i>` are left out. The LRC `[offset:]` tag is applied, and its other tags, such as `[ti:]`, are ignored.

## What is stored

| | ID3v2.3 | ID3v2.4, or no tag before |
| --- | --- | --- |
| Synced lyrics | SYLT frame, UTF-16 with BOM | SYLT frame, UTF-8 |
| With `--with-plain-text` | Also a USLT frame, UTF-16 with BOM | Also a USLT frame, UTF-8 |

- Times are in milliseconds.
- The tag version stays the same. A song without a tag gets an ID3v2.4 tag.
- Lyrics that have a description are kept, even in the same language.

## Scripts and agents

1. Pass `--yes` for folders. Without a terminal, go-sylt cannot ask.
2. Check the exit code: 0 is success, 3 means no lyrics.
3. Take the path of a new file from stdout. The number in an automatic name cannot be predicted.
4. Do not parse stderr. Use `--logging error` to keep it short.

```bash
new=$(go-sylt --logging error song.mp3 song.lrc) || exit 1
```

## Stability

From 1.0 on, the commands, options, defaults, exit codes and stdout stay compatible until 2.0. The text on stderr can change in any version.

## Changes from 0.3.0

`go-sylt song.mp3` and `go-sylt --lang eng song.mp3 song.lrc` still work. `--lang`, `--version` and `--help` already exist in 0.3.0, and all other options are new.

| Case | 0.3.0 | 1.0 |
| --- | --- | --- |
| Writing the same song again | Replaces `song - sylt.mp3` | Writes `song - sylt-1.mp3` |
| Lyrics in the same language | Kept next to the new ones | Replaced |
| stdout when writing | A success message | The path of the new file |
| stdout when reading | `Language: eng`, then `[00:01.000] text` | `[00:01.000]text` |
| Reading a song with several languages | Shows all of them | Needs `--lang` |
| `--lang` when reading | Ignored | Selects the language |
| Lyrics format | Decided by the extension | Decided by the content |
| Exit code if the song has no lyrics | 1 | 3 |
| Exit code if the lyrics cannot be read | 0 | 1 |
| Exit code for an unknown option | 2 | 1 |
