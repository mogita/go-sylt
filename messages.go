package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// logLevels are the values of --logging, in the order of the levels.
var logLevels = []string{"none", "error", "warning", "info"}

const (
	levelError = iota + 1
	levelWarning
	levelInfo
)

// parseLogLevel returns the level for a value of --logging.
func parseLogLevel(name string) (int, error) {
	level := slices.Index(logLevels, name)
	if level < 0 {
		return 0, fmt.Errorf("must be one of %s", strings.Join(logLevels, ", "))
	}
	return level, nil
}

const (
	exitError      = 1
	exitNoLyrics   = 3
	exitIncomplete = 4
)

// errNoLyrics is wrapped by errors that say where no lyrics were found.
var errNoLyrics = errors.New("no lyrics found")

// messages writes results to stdout and the rest to stderr as far as --logging allows it, and nothing at all if it is nil.
type messages struct {
	stdout, stderr io.Writer
	level          int
	song           string // the song in a folder that the messages are about
	incomplete     bool   // something is missing in the result
	stdoutFailed   bool   // a result could not be written
}

// result writes one line to stdout.
func (m *messages) result(line string) error {
	if m == nil {
		return nil
	}
	_, err := io.WriteString(m.stdout, line+"\n")
	m.stdoutFailed = m.stdoutFailed || err != nil
	return err
}

func (m *messages) print(level int, label, format string, args []any) {
	if m == nil || m.level < level {
		return
	}
	if m.song != "" {
		label += m.song + ": "
	}
	// One call writes the whole line, so lines from several songs cannot mix.
	_, _ = io.WriteString(m.stderr, label+fmt.Sprintf(format, args...)+"\n")
}

func (m *messages) info(format string, args ...any) { m.print(levelInfo, "", format, args) }
func (m *messages) warn(format string, args ...any) { m.print(levelWarning, "Warning: ", format, args) }
func (m *messages) fail(err error)                  { m.print(levelError, "Error: ", "%v", []any{err}) }

// leaveOut reports a part that is missing in the result.
func (m *messages) leaveOut(format string, args ...any) {
	m.print(levelError, "Error: ", format, args)
	if m != nil {
		m.incomplete = true
	}
}

// warnUnclear reports a text that can be wrong.
func (m *messages) warnUnclear(text unclearText) {
	hint := map[string]string{
		"APIC": ", so please check the picture, too",
		"GEOB": ", so please check the attached file, too",
	}[text.id]
	m.warn("%s can be %q or %q, using %q%s", text.name, text.used, text.other, text.used, hint)
}

// exitCode reports err and returns the exit code of the program.
func (m *messages) exitCode(err error) int {
	if err != nil {
		m.fail(err)
	}
	switch {
	case errors.Is(err, errNoLyrics) && !m.incomplete: // the missing part can have lyrics
		return exitNoLyrics
	case err != nil:
		return exitError
	case m.incomplete:
		return exitIncomplete
	}
	return 0
}
