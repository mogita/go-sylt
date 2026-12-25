package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// invisible matches white space and characters without a width, such as a BOM in the middle of joined files or the marks around right-to-left text.
const invisible = `[\s\p{Z}\p{Cf}]*`

const lineStart = `^` + invisible

var (
	invisibleRegex = regexp.MustCompile(lineStart + `$`)

	// The hours are optional, a cue number can stand before them, and the end time is not checked, because it is not stored.
	cueTimeRegex = regexp.MustCompile(lineStart + `(?:(?:\d+\s+)?(\d+):)?(\d{1,2}):([0-5]\d)[,.](\d{3})\s*-->`)
	// A number before a time without hours can also be the hours of a damaged time, unless the end time has no hours either.
	cueNumberedTimeRegex = regexp.MustCompile(lineStart + `\d+\s+(\d{1,2}:\d{2}[,.]\d{3}\s*-->\s*\d{1,2}:\d{2}[,.]\d{3}\b)`)
	// A line that is meant as a cue time, even if the time or the arrow is not valid.
	cueArrowRegex = regexp.MustCompile(lineStart + `(?:-?[^\d\[]?\d[^-]*(?::|[;.,]\d)[^-]*-->|(?:\d+\s+)?\d+:\d{2}:\d{2}[,.]\d{3})`)
	// After the end time, only WebVTT settings such as align:start, SRT positions such as X1:100 and parts of a damaged time are expected.
	cueTimeEndRegex = regexp.MustCompile(`-->\s*\S*(?:\s+(?:[A-Za-z]\w*:\S+|\d*[:;.,][\d:;.,]*))*` + invisible + `$`)
	cueNumberRegex  = regexp.MustCompile(lineStart + `\d+` + invisible + `$`)
	vttHeaderRegex  = regexp.MustCompile(lineStart + `WEBVTT(?:\s|$)`)
	vttSectionRegex = regexp.MustCompile(lineStart + `(?:NOTE|STYLE|REGION)\b`)
)

// matchCueTime returns the groups of cueTimeRegex, or nil if the line has no valid time.
func matchCueTime(line string) []string {
	return cueTimeRegex.FindStringSubmatch(cueNumberedTimeRegex.ReplaceAllString(line, "$1"))
}

// cueFormat reports whether the lines are SRT or WebVTT, going by the WebVTT header or by whether more lines have a cue time than an LRC time, or neither if they are LRC.
func cueFormat(lines []string) (srt, vtt bool) {
	first := slices.IndexFunc(lines, func(line string) bool { return !invisibleRegex.MatchString(line) })
	if first >= 0 && vttHeaderRegex.MatchString(lines[first]) {
		return false, true
	}
	cueTimes, lrcTimes, valid := 0, 0, false
	for _, line := range lines {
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

// cueMilliseconds returns the start time of a cue. ok is false if the line has no valid time.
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
	var entries []LyricEntry
	for start := 0; start < len(lines); start++ {
		if invisibleRegex.MatchString(lines[start]) {
			continue
		}
		// An empty line ends the block, but not one with a zero width space, which keeps an empty line in the text.
		end := start
		var times []int
		for ; end < len(lines) && strings.TrimSpace(lines[end]) != ""; end++ {
			if cueArrowRegex.MatchString(lines[end]) {
				times = append(times, end)
			}
		}

		textEnd, timed := end, len(times) > 0
		if timed {
			textEnd = times[0]
		}
		header, section := vtt && vttHeaderRegex.MatchString(lines[start]), vtt && vttSectionRegex.MatchString(lines[start])
		for i := start; i < textEnd && !section; i++ {
			// The line before a time can be the number of the cue, or in WebVTT its name.
			beforeTime := i == textEnd-1 && (vtt && timed || cueNumberRegex.MatchString(lines[i]) && (timed || timeFollows(lines[end:])))
			if !header && !beforeTime && !invisibleRegex.MatchString(lines[i]) || lrcLeadingRegex.MatchString(lines[i]) {
				leftOut(i + 1)
			}
		}

		// Usually there is one time per block, but an empty line between two cues can be missing.
		for i, time := range times {
			textEnd := end
			if i+1 < len(times) {
				textEnd = times[i+1]
				if textEnd-1 > time && cueNumberRegex.MatchString(lines[textEnd-1]) {
					textEnd--
				}
			}
			ms, ok := cueMilliseconds(lines[time])
			if !ok || !cueTimeEndRegex.MatchString(lines[time]) {
				leftOut(time + 1)
			}
			if !ok {
				continue
			}
			if text := clean(joinLines(lines[time+1 : textEnd])); text != "" {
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
		if !invisibleRegex.MatchString(line) {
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
