package main

import (
	"html"
	"regexp"
	"strings"
)

// Only tags that the format defines are matched, so lyrics such as "I <3 you" survive.
var (
	srtTagRegex = regexp.MustCompile(`(?i)</?(?:[bius]|font(?:\s[^<>]*)?)\s*>`)
	vttTagRegex = regexp.MustCompile(`(?i)</?(?:[biucv]|lang|ruby|rt)(?:[.\s][^<>]*)?>|<(?:\d+:)?\d{2}:\d{2}\.\d{3}>`)
)

// removeTags removes every match of tag, and the extra space left when a tag had a space on both sides.
func removeTags(text string, tag *regexp.Regexp) string {
	out := ""
	for _, part := range tag.Split(text, -1) {
		if out == "" || strings.HasSuffix(out, " ") {
			part = strings.TrimLeft(part, " ")
		}
		out += part
	}
	return strings.TrimSpace(out)
}

// cleanSRTText joins the lines of an SRT cue and removes its markup. SRT defines no entities, so "&amp;" is kept.
func cleanSRTText(lines []string) string {
	trimmed := make([]string, len(lines))
	for i, line := range lines {
		trimmed[i] = strings.TrimSpace(line)
	}
	return removeTags(strings.Join(trimmed, " "), srtTagRegex)
}

// cleanVTTText decodes entities after the tags are removed, so "&lt;i&gt;" stays as the visible text "<i>".
func cleanVTTText(text string) string {
	return strings.TrimSpace(html.UnescapeString(removeTags(text, vttTagRegex)))
}
