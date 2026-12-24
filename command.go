package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// option is a command line option that refuses an empty value, and a second value that differs from the first.
type option struct {
	value  string
	set    bool
	toggle bool                               // the option needs no value
	check  func(value string) (string, error) // returns the value in its normal form
}

func (o *option) String() string   { return o.value }
func (o *option) IsBoolFlag() bool { return o.toggle }
func (o *option) on() bool         { return o.value == "true" }

func (o *option) Set(value string) error {
	if value == "" {
		return errors.New("the value is empty")
	}
	if o.toggle {
		on, err := strconv.ParseBool(value)
		if err != nil {
			return errors.New("it takes no value")
		}
		value = strconv.FormatBool(on)
	} else if o.check != nil {
		var err error
		if value, err = o.check(value); err != nil {
			return err
		}
	}
	if o.set && o.value != value {
		return fmt.Errorf("the option already has the value %q", o.value)
	}
	o.value, o.set = value, true
	return nil
}

// command is a parsed command line.
type command struct {
	paths []string

	// options with a value
	lang, output, logging, maxDepth, parallel option
	// options without one
	listLanguages, plainText, recursive, yes, help, version option
}

// parseCommand reads the arguments, where options can stand anywhere before "--".
func parseCommand(args []string) (*command, error) {
	c := &command{}
	c.lang.check = normalizeLanguageCode
	c.logging.check = func(name string) (string, error) {
		_, err := parseLogLevel(name)
		return name, err
	}
	c.maxDepth.check = numberFrom(1, 0)
	c.parallel.check = numberFrom(1, maxParallel)
	for _, o := range []*option{&c.listLanguages, &c.plainText, &c.recursive, &c.yes, &c.help, &c.version} {
		o.toggle = true
	}

	flags := flag.NewFlagSet("go-sylt", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	for name, o := range map[string]*option{
		"lang": &c.lang, "o": &c.output, "output": &c.output, "logging": &c.logging,
		"list-languages": &c.listLanguages, "with-plain-text": &c.plainText,
		"r": &c.recursive, "recursive": &c.recursive, "max-depth": &c.maxDepth, "parallel": &c.parallel, "y": &c.yes, "yes": &c.yes,
		"version": &c.version, "h": &c.help, "help": &c.help,
	} {
		flags.Var(o, name, "")
	}

	for {
		if err := flags.Parse(args); err != nil {
			return nil, optionError(err)
		}
		rest := flags.Args()
		if len(rest) == 0 {
			return c, nil
		}
		if n := len(args) - len(rest); n > 0 && args[n-1] == "--" {
			c.paths = append(c.paths, rest...)
			return c, nil
		}
		c.paths = append(c.paths, rest[0])
		args = rest[1:]
	}
}

// numberFrom returns a check for a whole number. If high is 0, there is no upper limit.
func numberFrom(low, high int) func(string) (string, error) {
	return func(value string) (string, error) {
		n, err := strconv.Atoi(value)
		if high == 0 && (err != nil || n < low) {
			return "", fmt.Errorf("must be a number of at least %d", low)
		}
		if err != nil || n < low || high > 0 && n > high {
			return "", fmt.Errorf("must be a number from %d to %d", low, high)
		}
		return strconv.Itoa(n), nil
	}
}

var longOptionRegex = regexp.MustCompile(`(: |flag |for )-([a-z][a-z-]{2,})`)

// optionError rewrites an error of the flag package, which always names options with a single hyphen.
func optionError(err error) error {
	text := longOptionRegex.ReplaceAllString(err.Error(), "$1--$2")
	return errors.New(strings.NewReplacer(
		"flag provided but not defined", "unknown option",
		"flag needs an argument", "missing value for option",
		"for flag", "for option",
		"invalid boolean value", "invalid value",
	).Replace(text))
}

// wants reports whether one of the options is given, even if the rest of the command line is invalid.
func wants(args []string, names ...string) bool {
	if end := slices.Index(args, "--"); end >= 0 {
		args = args[:end]
	}
	return slices.ContainsFunc(args, func(arg string) bool { return slices.Contains(names, arg) })
}

// folder reports whether the command is about a folder.
func (c *command) folder() bool {
	return len(c.paths) > 0 && isFolder(c.paths[0])
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return path != stdio && err == nil && info.IsDir()
}

// validate returns an error if the paths and options do not fit together.
func (c *command) validate() error {
	folder := c.folder()
	reading := len(c.paths) == 1 && !folder
	switch {
	case len(c.paths) == 0:
		return errors.New("no file or folder given")
	case len(c.paths) > 2:
		return fmt.Errorf("at most two paths are possible, got %d", len(c.paths))
	case folder && len(c.paths) == 2:
		return errors.New("a folder cannot have a second path, because the lyrics are matched by name")

	case c.listLanguages.on() && !reading:
		return errors.New("--list-languages only works with one MP3 file")
	case c.listLanguages.on() && c.lang.set:
		return errors.New("--list-languages and --lang cannot be used together")
	case !folder && (c.recursive.on() || c.maxDepth.set || c.parallel.set || c.yes.on()):
		if _, err := os.Stat(c.paths[0]); c.paths[0] != stdio && errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("folder not found: %s", c.paths[0])
		}
		return errors.New("-r, --max-depth, --parallel and --yes only work with a folder")
	case c.maxDepth.set && !c.recursive.on():
		return errors.New("--max-depth needs -r")
	case reading && c.output.set:
		return errors.New("-o only applies to writing, use > to save the lyrics")
	case reading && c.plainText.on():
		return errors.New("--with-plain-text only applies to writing")
	case reading:
		return nil

	case folder && c.output.set && !isFolder(c.output.value):
		return fmt.Errorf("-o must be an existing folder when the songs are in a folder: %s", c.output.value)
	case folder:
		return nil

	case c.paths[0] == stdio && c.paths[1] == stdio:
		return errors.New("the song and the lyrics cannot both come from stdin")
	case c.paths[0] == stdio && (!c.output.set || isFolder(c.output.value)):
		return errors.New("a song from stdin has no name, so it needs -o with a file name or -o -")
	}
	return checkOutput(c.output.value)
}

// checkOutput returns an error if -o is a path that cannot be written, or that something else than an MP3 file uses.
func checkOutput(path string) error {
	if path == "" || path == stdio || isFolder(path) {
		return nil
	}
	if _, err := os.Lstat(path); err != nil {
		if dir := filepath.Dir(path); !isFolder(dir) {
			return fmt.Errorf("output folder not found: %s", dir)
		}
		if !strings.EqualFold(filepath.Ext(path), ".mp3") {
			return fmt.Errorf("output folder not found: %s (the name of a new file must end in .mp3)", path)
		}
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode()&specialFile != 0 {
		return fmt.Errorf("the output is not a regular file: %s", path)
	}
	if info.Size() == 0 {
		return nil
	}
	err = checkMP3(path)
	if errors.Is(err, errTagSize) {
		return fmt.Errorf("the output exists, but its ID3 tag is damaged, so go-sylt cannot tell whether it is an MP3 file: %s (%v)", path, err)
	}
	var accessErr *fs.PathError
	if errors.As(err, &accessErr) {
		return fmt.Errorf("the output exists, but cannot be read: %w", err)
	}
	if err != nil {
		return fmt.Errorf("the output exists and is not an MP3 file: %s", path)
	}
	return nil
}
