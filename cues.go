package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// These patterns are for lines from visible.
var (
	// The hours are optional, a cue number can stand before them, and the end time is not checked, because it is not stored.
	cueTimeRegex = regexp.MustCompile(`^(?:(?:\d+\s+)?(\d+):)?(\d{1,2}):([0-5]\d)[,.](\d{3})\s*-->`)
	// A number before a time without hours can also be the hours of a damaged time, unless the end time has no hours either.
	cueNumberedTimeRegex = regexp.MustCompile(`^\d+\s+(\d{1,2}:\d{2}[,.]\d{3}\s*-->\s*\d{1,2}:\d{2}[,.]\d{3}\b)`)
	// A line that is meant as a cue time, even if the time or the arrow is not valid.
	cueArrowRegex = regexp.MustCompile(`^(?:-?\d+:[^-]*-->|-?[^\d\[]?\d[^-]*[:;.,]\d[^-]*-->|(?:\d+\s+)?\d+:\d{2}:\d{2}[,.]\d{3}(?:[^\p{L}\d]*(?:\d|$)|.*:\d{2}[,.]\d{3}))`)
	// The end time can be damaged, and only WebVTT settings such as align:start or SRT positions such as X1:100 can follow it.
	cueTimeEndRegex = regexp.MustCompile(`-->\s*(?:[\d:;.,]*[,.]\s+\d{3}|[\d:;.,-]*\p{L}?[\d:;.,-]*)(?:\s+(?:(?i:align|position|line|size|vertical|region|[xy][12]):\s*\S+|\d*[:;.,][\d:;.,]*\d))*$`)
	cueNumberRegex  = regexp.MustCompile(`^\d+$`)
	vttHeaderRegex  = regexp.MustCompile(`^WEBVTT(?:\s|$)`)
	vttSectionRegex = regexp.MustCompile(`^(?:NOTE|STYLE|REGION)\b`)
)

// visible returns the line without characters that have no width, such as a BOM or the marks around right-to-left text, and with ordinary spaces, which is good for comparing but not for lyrics.
func visible(line string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if unicode.Is(unicode.Z, r) {
			return ' '
		}
		return r
	}, line))
}

// matchCueTime returns the groups of cueTimeRegex, or nil if the line has no valid time.
func matchCueTime(line string) []string {
	return cueTimeRegex.FindStringSubmatch(cueNumberedTimeRegex.ReplaceAllString(line, "$1"))
}

// cueFormat reports whether the lines are SRT or WebVTT, going by the WebVTT header or by whether more lines have a cue time than an LRC time, or neither if they are LRC.
func cueFormat(lines []string) (srt, vtt bool) {
	cueTimes, lrcTimes, valid, empty := 0, 0, false, true
	for _, line := range lines {
		line = visible(line)
		if empty && vttHeaderRegex.MatchString(line) {
			return false, true
		}
		empty = empty && line == ""
		if lrcLeadingRegex.MatchString(line) {
			lrcTimes++
		}
		if !cueArrowRegex.MatchString(line) {
			continue
		}
		cueTimes++
		if m := matchCueTime(line); m != nil && !valid {
			valid, vtt = true, m[1] == ""
		}
	}
	if cueTimes < lrcTimes || cueTimes == lrcTimes && !valid {
		return false, false
	}
	return !vtt, vtt
}

// cueMilliseconds returns the start time of a cue, or false if the line has no valid time.
func cueMilliseconds(line string) (ms uint32, ok bool) {
	m := matchCueTime(line)
	if m == nil {
		return 0, false
	}
	var hours int64
	if m[1] != "" {
		var err error
		if hours, err = strconv.ParseInt(m[1], 10, 32); err != nil {
			return 0, false
		}
	}
	minutes, _ := strconv.ParseInt(m[2], 10, 64)
	seconds, _ := strconv.ParseInt(m[3], 10, 64)
	fraction, _ := strconv.ParseInt(m[4], 10, 64)
	total := ((hours*60+minutes)*60+seconds)*1000 + fraction
	return uint32(total), total <= 1<<32-1
}

// parseCues parses SRT, or WebVTT if vtt is set, and calls leftOut with the number of each line without a time, and of each time that is not valid.
func parseCues(lines []string, vtt bool, leftOut func(line int)) []LyricEntry {
	clean := cleanSRTText
	if vtt {
		clean = cleanVTTText
	}
	seen := make([]string, len(lines))
	for i, line := range lines {
		seen[i] = visible(line)
	}
	var entries []LyricEntry
	for start := 0; start < len(lines); start++ {
		if seen[start] == "" {
			continue
		}
		// An empty line ends the block, but not one with a zero width space, which keeps an empty line in the text.
		end := start
		var times []int
		for ; end < len(lines) && strings.TrimSpace(lines[end]) != ""; end++ {
			if cueArrowRegex.MatchString(seen[end]) {
				times = append(times, end)
			}
		}

		textEnd, timed := end, len(times) > 0
		if timed {
			textEnd = times[0]
		}
		header, section := vttHeaderRegex.MatchString(seen[start]), vtt && vttSectionRegex.MatchString(seen[start])
		for i := start; i < textEnd && !section; i++ {
			// The line before a time can be the number of the cue, or in WebVTT its name.
			beforeTime := i == textEnd-1 && (vtt && timed || cueNumberRegex.MatchString(seen[i]) && (timed || timeFollows(seen[end:])))
			if !header && !beforeTime && seen[i] != "" || lrcLeadingRegex.MatchString(seen[i]) {
				leftOut(i + 1)
			}
		}

		// Usually there is one time per block, but an empty line between two cues can be missing.
		for i, time := range times {
			textEnd := end
			if i+1 < len(times) {
				textEnd = times[i+1]
				if textEnd-1 > time && cueNumberRegex.MatchString(seen[textEnd-1]) {
					textEnd--
				}
			}
			ms, ok := cueMilliseconds(seen[time])
			if !ok || !cueTimeEndRegex.MatchString(seen[time]) {
				leftOut(time + 1)
			}
			if !ok {
				continue
			}
			if text := clean(joinLines(lines[time+1 : textEnd])); visible(text) != "" {
				entries = append(entries, LyricEntry{Text: text, Ms: ms})
			}
		}
		start = end
	}
	return entries
}

// timeFollows reports whether the next text is the time of a cue, or whether there is none.
func timeFollows(lines []string) bool {
	for _, line := range lines {
		if line != "" {
			return cueArrowRegex.MatchString(line)
		}
	}
	return true
}

func joinLines(lines []string) string {
	trimmed := make([]string, len(lines))
	for i, line := range lines {
		trimmed[i] = strings.TrimSpace(line)
	}
	return strings.Join(trimmed, " ")
}
