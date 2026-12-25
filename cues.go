package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	// The hours are optional, as in WebVTT. The end time is not checked, because it is not stored.
	cueTimeRegex = regexp.MustCompile(`^\s*(?:(\d+):)?(\d{1,2}):([0-5]\d)[,.](\d{3})\s*-->`)
	// A line that is meant as a cue time, even if the time is not valid.
	cueArrowRegex   = regexp.MustCompile(`^\s*-?\d[^-]*-->`)
	cueNumberRegex  = regexp.MustCompile(`^\s*\d+\s*$`)
	vttSectionRegex = regexp.MustCompile(`^\s*(?:WEBVTT|NOTE|STYLE|REGION)\b`)
)

// cueFormat reports whether the lines are SRT or WebVTT, which the first valid cue time decides, because LRC has no such line. If both are false, there are no cues.
func cueFormat(lines []string) (srt, vtt bool) {
	first := slices.IndexFunc(lines, func(line string) bool { return strings.TrimSpace(line) != "" })
	if first >= 0 && strings.HasPrefix(strings.TrimSpace(lines[first]), "WEBVTT") {
		return false, true
	}
	for _, line := range lines {
		if m := cueTimeRegex.FindStringSubmatch(line); m != nil {
			vtt = m[1] == ""
			return !vtt, vtt
		}
	}
	isLRC := slices.ContainsFunc(lines, func(line string) bool { return lrcLeadingRegex.MatchString(strings.TrimSpace(line)) })
	return !isLRC && slices.ContainsFunc(lines, cueArrowRegex.MatchString), false
}

// cueMilliseconds returns the start time of a cue. ok is false if the line has no valid time.
func cueMilliseconds(line string) (ms uint32, ok bool) {
	m := cueTimeRegex.FindStringSubmatch(line)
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

// parseCues parses SRT, or WebVTT if vtt is set, and calls leftOut with the number of each line that starts text without a valid time.
func parseCues(lines []string, vtt bool, leftOut func(line int)) []LyricEntry {
	clean := cleanSRTText
	if vtt {
		clean = cleanVTTText
	}
	var entries []LyricEntry
	for start := 0; start < len(lines); start++ {
		if strings.TrimSpace(lines[start]) == "" {
			continue
		}
		// An empty line ends the block.
		end := start
		var times []int
		for ; end < len(lines) && strings.TrimSpace(lines[end]) != ""; end++ {
			if cueArrowRegex.MatchString(lines[end]) {
				times = append(times, end)
			}
		}

		// One line before the first time is the number or the name of the cue.
		before := end - start
		if len(times) > 0 {
			before = times[0] - start - 1
		}
		section := vtt && vttSectionRegex.MatchString(lines[start])
		number := before == 1 && len(times) == 0 && cueNumberRegex.MatchString(lines[start]) && timeFollows(lines[end:])
		if before > 0 && !section && !number {
			leftOut(start + 1)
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
			if !ok {
				leftOut(time + 1)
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
		if strings.TrimSpace(line) != "" {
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
