package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	defaultMaxDepth = 10
	defaultParallel = 4 // or the number of CPU cores if that is lower
	maxParallel     = 64

	namesAtOnce = 1000 // how many names of a folder are in memory at the same time
)

// folderOptions are the command line options for a folder.
type folderOptions struct {
	recursive bool
	maxDepth  int // levels of subfolders, or 0 for the default
	parallel  int
	yes       bool // do not ask
}

// folderRun goes through a folder twice, to count the songs and to write them, so that it does not need to remember them.
type folderRun struct {
	folder string
	folderOptions
	opts options

	mu                     sync.Mutex // guards the other fields while songs are written
	matched, copies        int        // songs with lyrics, and how many of them have a copy already
	size                   int64
	added, skipped, failed int
	stopped                bool            // no other song may be started
	unreadable             map[string]bool // subfolders whose error is reported already
}

func processFolder(folder string, folderOpts folderOptions, opts options) error {
	run := &folderRun{folder: folder, folderOptions: folderOpts, opts: opts, unreadable: map[string]bool{}}
	msg := opts.msg
	msg.info("looking for songs in %s", folder)
	if err := run.walk(folder, 0, true, run.count); err != nil {
		return err
	}
	if run.matched > 0 && !run.yes {
		if err := ask(run.question()); err != nil {
			return err
		}
	}
	return run.finish(run.write())
}

// finish prints the summary and returns an error if the run has no result, where err is what stopped it early.
func (run *folderRun) finish(err error) error {
	msg, folder := run.opts.msg, run.folder
	if err != nil && run.added > 0 {
		msg.leaveOut("%v", err)
	}
	msg.info("added: %d, skipped: %d, failed: %d", run.added, run.skipped, run.failed)
	switch {
	case err != nil && run.added == 0:
		return err
	case run.added == 0 && (run.failed > 0 || msg.incomplete):
		return fmt.Errorf("no song in %s could be processed", folder)
	case run.added == 0:
		return fmt.Errorf("%w for the songs in %s", errNoLyrics, folder)
	case run.failed > 0:
		msg.incomplete = true
	}
	return nil
}

// walk calls visit for each song in the folder and the subfolders that the options include, and reports the others if report is set.
func (run *folderRun) walk(folder string, level int, report bool, visit func(song string)) error {
	f, err := os.Open(folder)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	limit := run.maxDepth
	if limit == 0 {
		limit = defaultMaxDepth
	}
	for {
		entries, readErr := f.ReadDir(namesAtOnce)
		for _, entry := range entries {
			path := filepath.Join(folder, entry.Name())
			switch {
			case !entry.IsDir():
				if isSongName(entry.Name()) {
					visit(path)
				}
			case !run.recursive:
			case level < limit:
				if err := run.walk(path, level+1, report, visit); err != nil {
					run.leaveOutFolder(path, err)
				}
			case report && run.maxDepth == 0:
				run.opts.msg.leaveOut("%s is left out, because it is deeper than %s, see --max-depth", path, plural(limit, "level"))
			case report:
				run.opts.msg.info("%s is left out, because it is deeper than %s", path, plural(limit, "level"))
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// leaveOutFolder reports an error in a subfolder, but only once, because the run goes through each folder twice.
func (run *folderRun) leaveOutFolder(path string, err error) {
	run.mu.Lock()
	defer run.mu.Unlock()
	if !run.unreadable[path] {
		run.unreadable[path] = true
		run.opts.msg.leaveOut("left out a folder: %v", err)
	}
}

// isSongName reports whether the name is that of a song, but not of an earlier result or of a file such as "._song.mp3", which macOS puts on external disks.
func isSongName(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".mp3") && !strings.HasPrefix(name, "._") && !hasAutomaticName(name)
}

// messagesFor returns messages that start with the path of the song in the folder.
func (run *folderRun) messagesFor(song string) *messages {
	if rel, err := filepath.Rel(run.folder, song); err == nil {
		song = rel
	}
	msg := run.opts.msg
	return &messages{stdout: msg.stdout, stderr: msg.stderr, level: msg.level, song: song}
}

// count adds the song to the numbers for the question, or reports why it will not be written, so that the user knows before answering.
func (run *folderRun) count(song string) {
	msg := run.messagesFor(song)
	info, err := os.Stat(song)
	if err == nil && info.Mode()&specialFile != 0 || errors.Is(err, fs.ErrNotExist) {
		msg.info("skipped, not a file")
		run.skipped++
		return
	}
	switch lyrics := lyricsFiles(song); len(lyrics) {
	case 0:
		msg.info("skipped, no lyrics")
		run.skipped++
	case 1:
		run.matched++
		if err == nil {
			run.size += info.Size()
		}
		if _, err := os.Lstat(filepath.Join(run.outputFolder(song), automaticName(song, 0))); err == nil {
			run.copies++
		}
	default:
		for i := range lyrics {
			lyrics[i] = filepath.Base(lyrics[i])
		}
		msg.fail(fmt.Errorf("it has several lyrics files: %s", strings.Join(lyrics, ", ")))
		run.failed++
	}
}

// lyricsFiles asks the file system for each lyrics file with the name of the song, because macOS can store the same name in two Unicode forms.
func lyricsFiles(song string) []string {
	base := strings.TrimSuffix(song, filepath.Ext(song))
	var paths []string
	for _, ext := range []string{".lrc", ".srt", ".vtt"} {
		lower, upper := base+ext, base+strings.ToUpper(ext)
		if isLyricsFile(lower) {
			paths = append(paths, lower)
			if sameEntry(lower, upper) {
				continue
			}
		}
		if isLyricsFile(upper) {
			paths = append(paths, upper)
		}
	}
	return paths
}

// sameEntry reports whether both paths are the same file or link, as on a file system that ignores case.
func sameEntry(a, b string) bool {
	infoA, errA := os.Lstat(a)
	infoB, errB := os.Lstat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// isLyricsFile reports whether path is a file with content, or one that cannot be examined, so that reading it reports the cause.
func isLyricsFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return info.Mode()&specialFile == 0 && info.Size() > 0
}

// outputFolder returns the folder for the new version of the song, which has the same subfolders with -o.
func (run *folderRun) outputFolder(song string) string {
	folder := filepath.Dir(song)
	if run.opts.output == "" {
		return folder
	}
	if rel, err := filepath.Rel(run.folder, folder); err == nil {
		return filepath.Join(run.opts.output, rel)
	}
	return run.opts.output
}

func (run *folderRun) question() string {
	songs := plural(run.matched, "song")
	text := fmt.Sprintf("Add lyrics to %s in %s? This writes %s (about %s).", songs, run.folder, plural(run.matched, "new file"), formatSize(run.size))
	if run.copies > 0 {
		text += fmt.Sprintf(" Songs that already have a copy: %d.", run.copies)
	}
	return text + " [y/N] "
}

// ask returns an error unless the user agrees.
func ask(question string) error {
	if !isTerminal(os.Stdin) || !isTerminal(os.Stderr) {
		return errors.New("there is no terminal to ask on, use --yes to write without a question")
	}
	return readAnswer(question, os.Stdin, os.Stderr)
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

func readAnswer(question string, in io.Reader, out io.Writer) error {
	if _, err := io.WriteString(out, question); err != nil {
		return err
	}
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil { // Ctrl-D leaves the cursor behind the question
		_, _ = io.WriteString(out, "\n")
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("nothing was written")
}

// write adds the lyrics to as many songs as count has found.
func (run *folderRun) write() error {
	if run.matched == 0 {
		return nil
	}
	songs := make(chan string)
	var workers sync.WaitGroup
	for i := 0; i < run.parallel; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for song := range songs {
				if !run.isStopped() { // the song can have waited for a while
					run.writeSong(song)
				}
			}
		}()
	}
	found := 0
	err := run.walk(run.folder, 0, false, func(song string) {
		if run.isStopped() {
			return
		}
		if info, err := os.Stat(song); err == nil && info.Mode()&specialFile != 0 || errors.Is(err, fs.ErrNotExist) {
			return
		}
		if len(lyricsFiles(song)) != 1 {
			return
		}
		if found++; found <= run.matched { // the user has not agreed to more
			songs <- song
		}
	})
	close(songs)
	workers.Wait()
	if run.stopped {
		return errors.New("stopped, because the paths of the new files cannot be printed")
	}
	if err == nil && found != run.matched {
		run.opts.msg.leaveOut("the folder has changed from %s to %d, so not all are processed", plural(run.matched, "song"), found)
	}
	return err
}

func (run *folderRun) isStopped() bool {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.stopped
}

func (run *folderRun) writeSong(song string) {
	opts := run.opts
	opts.msg = run.messagesFor(song)
	opts.folder = run.outputFolder(song)
	err := errors.New("the lyrics file has changed")
	if lyrics := lyricsFiles(song); len(lyrics) == 1 {
		err = processFiles(song, lyrics[0], opts)
	}

	run.mu.Lock()
	defer run.mu.Unlock()
	run.opts.msg.incomplete = run.opts.msg.incomplete || opts.msg.incomplete
	run.stopped = run.stopped || opts.msg.stdoutFailed
	switch {
	case errors.Is(err, errNoLyrics):
		opts.msg.info("skipped, %v", err)
		run.skipped++
	case err != nil:
		opts.msg.fail(err)
		run.failed++
	default:
		run.added++
	}
}

// plural returns the number with the noun in the right form.
func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func formatSize(size int64) string {
	value, units := float64(size)/1000, []string{"KB", "MB", "GB", "TB"}
	for value >= 999.5 && len(units) > 1 {
		value, units = value/1000, units[1:]
	}
	if value < 10 && units[0] != "KB" {
		return fmt.Sprintf("%.1f %s", value, units[0])
	}
	return fmt.Sprintf("%.0f %s", value, units[0])
}
