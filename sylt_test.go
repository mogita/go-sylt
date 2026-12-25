package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestValidateLanguageCode(t *testing.T) {
	tests := []struct {
		lang    string
		wantErr bool
	}{
		{"eng", false},
		{"und", false},
		{"zho", false},
		{"EN", true},   // uppercase
		{"en", true},   // too short
		{"engl", true}, // too long
		{"e1g", true},  // contains number
		{"e-g", true},  // contains special char
		{"", true},     // empty
	}

	for _, tt := range tests {
		t.Run(tt.lang, func(t *testing.T) {
			err := validateLanguageCode(tt.lang)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateLanguageCode(%q) error = %v, wantErr %v", tt.lang, err, tt.wantErr)
			}
		})
	}
}

func TestParseLRC(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []LyricEntry
		wantErr bool
	}{
		{
			name: "valid LRC with 2-digit fractions",
			content: `[00:12.34]Line one
[00:25.67]Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
				{Text: "Line two", Ms: 25670},
			},
			wantErr: false,
		},
		{
			name: "valid LRC with 3-digit fractions",
			content: `[00:12.345]Line one
[00:25.678]Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12345},
				{Text: "Line two", Ms: 25678},
			},
			wantErr: false,
		},
		{
			name: "mixed fraction formats",
			content: `[00:12.34]Line one
[00:25.678]Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
				{Text: "Line two", Ms: 25678},
			},
			wantErr: false,
		},
		{
			name: "empty lines ignored",
			content: `[00:12.34]Line one
[00:25.67]
[00:30.00]Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
				{Text: "Line two", Ms: 30000},
			},
			wantErr: false,
		},
		{
			name:    "no valid entries",
			content: `invalid content`,
			want:    nil,
			wantErr: true,
		},
		{
			name:    "multiple timestamps on one line",
			content: `[00:10.00][00:20.00]Chorus line`,
			want: []LyricEntry{
				{Text: "Chorus line", Ms: 10000},
				{Text: "Chorus line", Ms: 20000},
			},
			wantErr: false,
		},
		{
			name: "mixed single and multi-timestamp lines",
			content: `[00:05.00]Intro
[00:10.00][00:20.00][00:30.00]Repeated`,
			want: []LyricEntry{
				{Text: "Intro", Ms: 5000},
				{Text: "Repeated", Ms: 10000},
				{Text: "Repeated", Ms: 20000},
				{Text: "Repeated", Ms: 30000},
			},
			wantErr: false,
		},
		{
			name:    "multiple timestamps with 3-digit fractions",
			content: `[00:01.500][00:02.500]X`,
			want: []LyricEntry{
				{Text: "X", Ms: 1500},
				{Text: "X", Ms: 2500},
			},
			wantErr: false,
		},
		{
			name:    "UTF-8 BOM",
			content: "\ufeff[00:01.00]First\n[00:02.00]Second",
			want:    []LyricEntry{{Text: "First", Ms: 1000}, {Text: "Second", Ms: 2000}},
		},
		{
			name:    "CR and CRLF line endings",
			content: "[00:01.00]A\r[00:02.00]B\r\n[00:03.00]C",
			want:    []LyricEntry{{Text: "A", Ms: 1000}, {Text: "B", Ms: 2000}, {Text: "C", Ms: 3000}},
		},
		{
			name:    "no fraction",
			content: `[00:01]Text`,
			want:    []LyricEntry{{Text: "Text", Ms: 1000}},
		},
		{
			name:    "one minute digit",
			content: `[0:02.00]Text`,
			want:    []LyricEntry{{Text: "Text", Ms: 2000}},
		},
		{
			name:    "one second digit",
			content: `[1:2]Text`,
			want:    []LyricEntry{{Text: "Text", Ms: 62000}},
		},
		{
			name:    "three minute digits",
			content: `[100:06.00]Text`,
			want:    []LyricEntry{{Text: "Text", Ms: 6006000}},
		},
		{
			name:    "one fraction digit",
			content: `[00:04.5]Text`,
			want:    []LyricEntry{{Text: "Text", Ms: 4500}},
		},
		{
			name:    "colon before the fraction",
			content: `[00:05:50]Text`,
			want:    []LyricEntry{{Text: "Text", Ms: 5500}},
		},
		{
			name:    "repeated timestamps separated by whitespace",
			content: "[00:03.00] [00:09.00]\t[00:12.00] Text",
			want:    []LyricEntry{{Text: "Text", Ms: 3000}, {Text: "Text", Ms: 9000}, {Text: "Text", Ms: 12000}},
		},
		{
			name:    "inline square bracket marks",
			content: `[00:03.00]A [00:03.50]B`,
			want:    []LyricEntry{{Text: "A B", Ms: 3000}},
		},
		{
			name:    "inline angle bracket marks",
			content: `[00:01.00]<00:01.00>Hel <00:01.50>lo`,
			want:    []LyricEntry{{Text: "Hel lo", Ms: 1000}},
		},
		{
			name:    "marks with whitespace on both sides",
			content: `[00:01.00] <00:01.00> When <00:01.50> the <00:02.00> <00:02.50> truth <00:03>`,
			want:    []LyricEntry{{Text: "When the truth", Ms: 1000}},
		},
		{
			name:    "marks between syllables",
			content: `[00:01.00]Hel<00:01.50>lo  world`,
			want:    []LyricEntry{{Text: "Hello  world", Ms: 1000}},
		},
		{
			name:    "other brackets are text",
			content: `[00:01.00][Chorus] I <3 you <b>so</b>`,
			want:    []LyricEntry{{Text: "[Chorus] I <3 you <b>so</b>", Ms: 1000}},
		},
		{
			name:    "bracketed time in the text",
			content: "[00:01.00]Meet me at [12:30] tonight\n[00:02]Or at [1:15]",
			want:    []LyricEntry{{Text: "Meet me at [12:30] tonight", Ms: 1000}, {Text: "Or at [1:15]", Ms: 2000}},
		},
		{
			name:    "bracketed time at the start of the text",
			content: `[00:12.00][00:15.00][3:16] John`,
			want:    []LyricEntry{{Text: "[3:16] John", Ms: 12000}, {Text: "[3:16] John", Ms: 15000}},
		},
		{
			name:    "repeated timestamps without fractions",
			content: `[00:01][00:05]Text`,
			want:    []LyricEntry{{Text: "Text", Ms: 1000}, {Text: "Text", Ms: 5000}},
		},
		{
			name:    "marks without text",
			content: "[00:01.00]<00:01.00>\n[00:02.00]Text",
			want:    []LyricEntry{{Text: "Text", Ms: 2000}},
		},
		{
			name:    "positive offset clamped at zero",
			content: "[offset:+500]\n[00:00.20]A\n[00:01.00][00:02.00]B",
			want:    []LyricEntry{{Text: "A", Ms: 0}, {Text: "B", Ms: 500}, {Text: "B", Ms: 1500}},
		},
		{
			name:    "negative offset after the lyrics",
			content: "[00:01.00]A\n[offset:-500]",
			want:    []LyricEntry{{Text: "A", Ms: 1500}},
		},
		{
			name:    "offset without sign, with spaces and capitals",
			content: "[ Offset : 500 ]\n[00:01.00]A",
			want:    []LyricEntry{{Text: "A", Ms: 500}},
		},
		{
			name:    "largest timestamp",
			content: "[71582:47.295]Fits\n[71582:47.296]Too large\n[99999999999999999999:00.00]Too large",
			want:    []LyricEntry{{Text: "Fits", Ms: 4294967295}},
		},
		{
			name:    "one of several timestamps too large",
			content: "[00:01.00][71583:00.00]One\n[00:02.00]Two",
			want:    []LyricEntry{{Text: "One", Ms: 1000}, {Text: "Two", Ms: 2000}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseLyrics(tt.content, func(int) {})
			if (err != nil) != tt.wantErr {
				t.Errorf("parseLyrics() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseLyrics() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseLyrics_LeftOut(t *testing.T) {
	const srt = "1\n00:00:01,000 --> 00:00:02,000\nOne\n\n"
	tests := []struct {
		name    string
		content string
		want    []LyricEntry
		leftOut []int
	}{
		{"LRC", "[00:01.00]A\r\n[0:02]B", []LyricEntry{{"A", 1000}, {"B", 2000}}, nil},
		{"LRC blank and textless lines", "\n[00:01.00]A\n  \n[00:02.00]\n[00:03.00] <00:03.00>\n", []LyricEntry{{"A", 1000}}, nil},
		{"LRC metadata", "\ufeff[ar:Name]\n[length:03:20]\n[ti:Song [Live]]\n[al:A] [by:B]\n[offset:]\n[offset:+500]\n[#:note]\n[00:01.00]A", []LyricEntry{{"A", 500}}, nil},
		{"LRC lines that cannot be read", "[00:01.00]A\n\nplain text\n[Chorus]\n[00:xx]B\n[71583:00.00]C\n[00:01.0000]D\n[ar:Name][00:02.00]E [Live]", []LyricEntry{{"A", 1000}}, []int{3, 4, 5, 6, 7, 8}},
		{"LRC more than 59 seconds", "[00:01.00]A\n[00:75.00]B\n[00:02.00][00:60.00]C", []LyricEntry{{"A", 1000}, {"C", 2000}}, []int{2, 3}},
		{"LRC invalid offset", "[00:01.00]A\n[offset:soon]", []LyricEntry{{"A", 1000}}, []int{2}},
		{"LRC background vocals", "[00:01.00]A\n[bg:<00:01.20>oh]\n[00:02.00]B", []LyricEntry{{"A", 1000}, {"B", 2000}}, []int{2}},
		{"LRC other background vocals", "[00:01.00]A\n[ar:B] [bg: <00:01.20>oh]\n[BG:oh <00:01.20>yeah]\n[bg:oh]\n[bg:]\n[bg:<00:01.20>]", []LyricEntry{{"A", 1000}}, []int{2, 3, 4}},
		{"LRC tags with times", "[ti:John <3:16>]\n[ti:<3:16>]\n[offset:<00:01>]\n[00:01.00]A", []LyricEntry{{"A", 1000}}, []int{3}},
		{"LRC with one cue time", "[00:01.00]A\n00:00:02,000 --> 00:00:03,000\n[00:03.00]B", []LyricEntry{{"A", 1000}, {"B", 3000}}, []int{2}},
		{"LRC title with brackets", "[ti:Song [bg:oh]]\n[00:01.00]A\n\ufeff\n[00:02.00]B", []LyricEntry{{"A", 1000}, {"B", 2000}}, nil},
		{"LRC marks at the end of a line", "\u202b[offset:500]\u202c\n[ti:Title]\u200f\n[00:01.00]\u202bA\u202c", []LyricEntry{{"\u202bA\u202c", 500}}, nil},
		{"LRC files joined without a line break", "[00:03.00]One\ufeff[00:05.00]Two\nlost\ufeff[ti:Title]\n[00:07.00]Three\ufeff7 up\ufeff[Chorus]", []LyricEntry{{"One", 3000}, {"Two", 5000}, {"Three\ufeff7 up\ufeff[Chorus]", 7000}}, []int{2}},
		{"LRC invisible text", "[00:01.00]A\n[00:02.00]\u200f\n[00:03.00] \u200b <00:03.00>", []LyricEntry{{"A", 1000}}, nil},
		{"LRC and an invalid cue time", "00:00:02 --> 00:00:03\n[00:03.00]A", []LyricEntry{{"A", 3000}}, []int{1}},
		{"LRC that only starts like WebVTT", "WEBVTT2LRC by x\n[00:01.00]A", []LyricEntry{{"A", 1000}}, []int{1}},
		{"LRC invisible characters", "[00:01.00]A\n\ufeff[ar:Name]\n\ufeff[00:02.00]B\n\u200b[00:03.00]C", []LyricEntry{{"A", 1000}, {"B", 2000}, {"C", 3000}}, nil},
		{"LRC text with an arrow", "[ti:Title]\n2 --> 3\n[00:01.00]A", []LyricEntry{{"A", 1000}}, []int{2}},
		{"LRC offset pushes a line past the limit", "[offset:-1]\n[00:01.00]A\n[71582:47.295]B", []LyricEntry{{"A", 1001}}, []int{3}},

		{"SRT without numbers", "00:00:01,000 --> 00:00:02,000\nOne\n\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, nil},
		{"SRT cue without text", srt + "2\n00:00:03,000 --> 00:00:04,000\n\n3\n\n", []LyricEntry{{"One", 1000}}, nil},
		{"SRT invalid time", srt + "2\n00:00:0x,000 --> 00:00:04,000\nTwo\n\n3\n00:99:00,000 --> 00:99:04,000\nThree\n\n4\n00:00:60,000 --> 00:01:04,000\nFour", []LyricEntry{{"One", 1000}, {"Three", 5940000}}, []int{6, 14}},
		{"SRT brackets after an invalid time", "00:00:0x,000 --> 00:00:02,000\n[3:16] John\n\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"Two", 3000}}, []int{1}},
		{"SRT invalid end time", "1\n00:00:01,000 --> 00:00:0x,000\nOne\n\n2\n00:00:03,000 -->\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, nil},
		{"SRT negative time", srt + "2\n-00:00:01,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}}, []int{6}},
		{"SRT time that does not fit", srt + "2\n1194:00:00,000 --> 1194:00:01,000\nTwo\n\n3\n99999999999:00:00,000 --> 99999999999:00:01,000\nThree", []LyricEntry{{"One", 1000}}, []int{6, 10}},
		{"SRT text after an empty line", srt + "more text\nand more\n\n2\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, []int{5, 6}},
		{"SRT text before a time", srt + "lost\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, []int{5}},
		{"SRT text before a number and an empty line", srt + "lost\n2\n\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, []int{5}},
		{"SRT number and time in one line", srt + "2 00:00:03,000 --> 00:00:04,000\nTwo\n3 00:00:05,000 --> 00:00:06,000\nThree", []LyricEntry{{"One", 1000}, {"Two", 3000}, {"Three", 5000}}, nil},
		{"SRT with as many LRC times", "00:00:01,000 --> 00:00:02,000\n[00:09.00]One", []LyricEntry{{"[00:09.00]One", 1000}}, nil},
		{"SRT number or hours", srt + "01 05:10,500 --> 01:05:12,000\nTwo\n\n1 05:10,500 --> 1 05:12,000\nThree\n\n4 01:05:10,500 --> 01:05:12,000\nFour", []LyricEntry{{"One", 1000}, {"Four", 3910500}}, []int{5, 8}},
		{"SRT broken times without empty lines", srt + "00;00;05,000 --> 00;00;06,000\nTwo\n3\n00.00.07,000 --> 00.00.08,000\nThree\n9.000 --> 10.000\nFour\nx00:00:11,000 --> 00:00:12,000\nFive\n00:00:13,000 -> 00:00:14,000\nSix\n00:xx:xx,xxx --> 00:00:16,000\nSeven", []LyricEntry{{"One", 1000}}, []int{5, 8, 10, 12, 14, 16}},
		{"SRT text after the time", "1\n00:00:01,000 --> 00:00:02,000 One\n\n2\n00:00:03,000 --> 00:00:04,000 1999\nTwo\n\n3\n00:00:05,000 --> 00:00:06,000 X1:100 X2:200 Y1:10 Y2:20\nThree\n\n4\n00:00:07,000 --> 01 05:12,000\nFour", []LyricEntry{{"Two", 3000}, {"Three", 5000}, {"Four", 7000}}, []int{2, 5}},
		{"SRT text directly after the time", "00:00:01,000 --> 00:00:02,000One\n\n00:00:03,000 --> 00:00:04,000<i>Two</i>\n\n00:00:05,000 --> 00:00:06,000\u00a0Three\n\n00:00:07,000 --> 00:00:08,000 Bob:Four\n\n00:00:09,000 --> 00:00:10,000 ...\n\n00:00:11,000 --> 00:00:12,000\u266a\nSix", []LyricEntry{{"Six", 11000}}, []int{1, 3, 5, 7, 9, 11}},
		{"SRT damaged end times", "00:00:01,000 --> 00:00:02, 000\nOne\n\n00:00:03,000 --> 00:00:0x,000\nTwo\n\n00:00:05,000 --> -00:00:06,000\nThree\n\n00:00:07,000 -->\nFour", []LyricEntry{{"One", 1000}, {"Two", 3000}, {"Three", 5000}, {"Four", 7000}}, nil},
		{"SRT text that looks like a time", srt + "2\n00:00:03,000 --> 00:00:04,000\nA1: this --> that\n12:30:45.123 go\n2 things: this --> that", []LyricEntry{{"One", 1000}, {"A1: this --> that 12:30:45.123 go 2 things: this --> that", 3000}}, nil},
		{"SRT invisible lines and text", srt + "lost\n\u200f\nlost too\n\n2\n00:00:03,000 --> 00:00:04,000\n\u200f\n\n3\n00:00:05,000 --> 00:00:06,000\n\ufeff\nThree", []LyricEntry{{"One", 1000}, {"\ufeff Three", 5000}}, []int{5, 7}},
		{"SRT files joined without a line break", "1\n00:00:01,000 --> 00:00:02,000\nOne\ufeff1\n00:00:03,000 --> 00:00:04,000\nTwo\ufeffWEBVTT\n\n00:05.000 --> 00:06.000\nThree\ufeff00:00:07,000 --> 00:00:08,000\nFour\ufefflost\n\nlost", []LyricEntry{{"One", 1000}, {"Two", 3000}, {"Three", 5000}, {"Four\ufefflost", 7000}}, []int{11}},
		{"SRT and WebVTT joined", srt + "\ufeffWEBVTT - title\n\n00:00:03.000 --> 00:00:04.000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, nil},
		{"SRT direction marks and wide spaces", srt + "\u202a2\u202c\n\u202a00:00:03,000 --> 00:00:04,000\u202c\n\u202bTwo\u202c\n\n\u00a03\n\u300000:00:05,000 --> 00:00:06,000\nThree", []LyricEntry{{"One", 1000}, {"\u202bTwo\u202c", 3000}, {"Three", 5000}}, nil},
		{"SRT file with an empty line after its BOM", srt + "\ufeff\n1\n00:00:03,000 --> 00:00:04,000\nTwo\n\n\ufeff\n\n1\n00:00:05,000 --> 00:00:06,000\nThree", []LyricEntry{{"One", 1000}, {"Two", 3000}, {"Three", 5000}}, nil},
		{"SRT invisible characters", srt + "\ufeff2\n00:00:03,000 --> 00:00:04,000\nTwo\n\n3\n\u200b00:00:05,000 --> 00:00:06,000\nThree\n\u200b\nFour", []LyricEntry{{"One", 1000}, {"Two", 3000}, {"Three \u200b Four", 5000}}, nil},
		{"SRT text before the number", "text\n1\n00:00:01,000 --> 00:00:02,000\nOne", []LyricEntry{{"One", 1000}}, []int{1}},
		{"SRT without empty lines", "1\n00:00:01,000 --> 00:00:02,000\nOne\n2\n00:00:03,000 --> 00:00:04,000\nTwo\n00:00:05,000 --> 00:00:06,000\n7", []LyricEntry{{"One", 1000}, {"Two", 3000}, {"7", 5000}}, nil},
		{"SRT number as text after an empty line", srt + "1999\n\n2\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, []int{5}},
		{"SRT number as text before the number", srt + "1999\n2\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, []int{5}},
		{"SRT empty line after the number", srt + "2\n\n00:00:03,000 --> 00:00:04,000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, nil},
		{"SRT position tags", "1\n00:00:01,000 --> 00:00:02,000\n{\\an8}One {\\i1}two{\\i0} {three}", []LyricEntry{{"One two {three}", 1000}}, nil},
		{"SRT text with an arrow", "1\n00:00:01,000 --> 00:00:02,000\nGo --> there\n1 --> 2 go", []LyricEntry{{"Go --> there 1 --> 2 go", 1000}}, nil},

		{"WebVTT sections", "WEBVTT - title\nKind: captions\n\nNOTE\na comment\n\nSTYLE\n::cue { color: red }\n\nREGION\nid:fred\n\nname\n00:01.000 --> 00:02.000 align:start\nOne", []LyricEntry{{"One", 1000}}, nil},
		{"WebVTT empty line before the header", "\n\nWEBVTT\n\n00:00:01.000 --> 00:00:02.000\n<v Bob>One &amp; two", []LyricEntry{{"One & two", 1000}}, nil},
		{"WebVTT invalid time first", "00:0x.000 --> 00:02.000\nOne\n\n00:03.000 --> 00:04.000\n<v Bob>Two", []LyricEntry{{"Two", 3000}}, []int{1}},
		{"WebVTT marks after the header and before the arrow", "\u202aWEBVTT\u202c\n\n00:00:01.000\u200e --> 00:00:02.000 position: 50% align:start\n<v Bob>One", []LyricEntry{{"One", 1000}}, nil},
		{"WebVTT files joined", "WEBVTT\n\n00:01.000 --> 00:02.000\nOne\n\n\ufeffWEBVTT\n\nname\n00:03.000 --> 00:04.000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, nil},
		{"WebVTT number and time in one line", "WEBVTT\n\n2 00:03.000 --> 00:04.000 align:start position:10%,line-left\nOne\n\n3 00:05.000 --> 00:06.000\u202c\nTwo", []LyricEntry{{"One", 3000}, {"Two", 5000}}, nil},
		{"WebVTT file with an empty line after its BOM", "00:01.000 --> 00:02.000\nOne\n\n\ufeff\nWEBVTT\n\n00:03.000 --> 00:04.000\nTwo", []LyricEntry{{"One", 1000}, {"Two", 3000}}, nil},
		{"WebVTT header with LRC lines", "WEBVTT\ttitle\n[00:01.00]A\n[00:02.00]B\n00:03.000 --> 00:04.000\nThree", []LyricEntry{{"Three", 3000}}, []int{2, 3}},
		{"WebVTT text without a time", "WEBVTT\n\n00:01.000 --> 00:02.000\nOne\n\nlost\n", []LyricEntry{{"One", 1000}}, []int{6}},
		{"WebVTT header before the first cue", "WEBVTT\n00:01.000 --> 00:02.000\nOne", []LyricEntry{{"One", 1000}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var leftOut []int
			got, err := parseLyrics(tt.content, func(line int) { leftOut = append(leftOut, line) })
			if err != nil {
				t.Fatalf("parseLyrics() error = %v", err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("parseLyrics() = %v, want %v", got, tt.want)
			}
			if !slices.Equal(leftOut, tt.leftOut) {
				t.Errorf("lines left out = %v, want %v", leftOut, tt.leftOut)
			}
		})
	}
}

// Text with a tag and an entity shows which rules were used.
func TestParseLyrics_Format(t *testing.T) {
	const text = "\n<c>a</c> &amp; <u>b</u>"
	const lrc, srt, vtt = "<c>a</c> &amp; <u>b</u>", "<c>a</c> &amp; b", "a & b"
	for content, want := range map[string]string{
		"[00:01.00]" + text[1:]:                              lrc,
		"00:00:01,000 --> 00:00:02,000" + text:               srt,
		"00:00:01.000 --> 00:00:02.000" + text:               srt,
		"\r\n 1\r\n0:00:01.000-->0:00:02.000" + text:         srt,
		"00:01.000 --> 00:02.000" + text:                     vtt,
		"WEBVTT\n\n00:00:01.000 --> 00:00:02.000" + text:     vtt,
		"\ufeffWEBVTT\n\n00:00:01.000 --> 00:00:02.0" + text: vtt,
		"WEBVTT\n\n00:00:01.0 --> 00:00:02.000" + text:       "",
	} {
		got, err := parseLyrics(content, func(int) {})
		if want == "" {
			if err == nil {
				t.Errorf("%q: got %v, want an error", content, got)
			}
			continue
		}
		if err != nil || len(got) != 1 || got[0].Text != want || got[0].Ms != 1000 {
			t.Errorf("%q: got %v, %v, want %q", content, got, err, want)
		}
	}
}

func TestParseLyrics_Empty(t *testing.T) {
	for _, content := range []string{"", "\ufeff", " \r\n\n", "[ti:Title]\n[00:01.00]\n", "WEBVTT\n", "1\n00:00:01,000 --> 00:00:02,000\n"} {
		if got, err := parseLyrics(content, func(int) {}); !errors.Is(err, errNoLyrics) {
			t.Errorf("%q: got %v, %v, want %v", content, got, err, errNoLyrics)
		}
	}
	for _, content := range []string{"plain text", "WEBVTT\n[00:01.00]A", "1\n00:00:01 --> 00:00:02\n[3:16] John\n\n2\n00:00:03 --> 00:00:04\nTwo"} {
		if got, err := parseLyrics(content, func(int) {}); err == nil || errors.Is(err, errNoLyrics) {
			t.Errorf("%q: got %v, %v, want an error about the times", content, got, err)
		}
	}
}

func TestParseSRT(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []LyricEntry
		wantErr bool
	}{
		{
			name: "valid SRT",
			content: `1
00:00:12,340 --> 00:00:15,000
Line one

2
00:00:25,670 --> 00:00:28,000
Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
				{Text: "Line two", Ms: 25670},
			},
			wantErr: false,
		},
		{
			name: "multiline text",
			content: `1
00:00:12,340 --> 00:00:15,000
Line one
continues here`,
			want: []LyricEntry{
				{Text: "Line one continues here", Ms: 12340},
			},
			wantErr: false,
		},
		{
			name:    "no valid entries",
			content: `invalid content`,
			want:    nil,
			wantErr: true,
		},
		{
			name: "SRT tags are removed",
			content: `1
00:00:01,000 --> 00:00:02,000
<i>One</i>

2
00:00:02,000 --> 00:00:03,000
<B>Two</B> <u>three</u> <s>four</s> <font color="#ff0000" size="3">five</font>

3
00:00:03,000 --> 00:00:04,000
One <i> two </i> <b> three </b>`,
			want: []LyricEntry{
				{Text: "One", Ms: 1000},
				{Text: "Two three four five", Ms: 2000},
				{Text: "One two three", Ms: 3000},
			},
		},
		{
			name: "SRT text that is not markup is kept",
			content: `1
00:00:01,000 --> 00:00:02,000
<i>I <3 you</i>

2
00:00:02,000 --> 00:00:03,000
<b>a < b > c</b>

3
00:00:03,000 --> 00:00:04,000
<u>Rock &amp; roll</u>

4
00:00:04,000 --> 00:00:05,000
<s><sigh> <b and i> wide  gap</s>`,
			want: []LyricEntry{
				{Text: "I <3 you", Ms: 1000},
				{Text: "a < b > c", Ms: 2000},
				{Text: "Rock &amp; roll", Ms: 3000},
				{Text: "<sigh> <b and i> wide  gap", Ms: 4000},
			},
		},
		{
			name: "SRT with CRLF line endings",
			content: "1\r\n00:00:01,000 --> 00:00:02,000\r\nLine one\r\ncontinues here\r\n\r\n" +
				"2\r\n00:00:02,000 --> 00:00:03,000\r\n<i>\r\nLine <font\r\ncolor=\"red\">two</font>\r\n</i>\r\n",
			want: []LyricEntry{
				{Text: "Line one continues here", Ms: 1000},
				{Text: "Line two", Ms: 2000},
			},
		},
		{
			name: "SRT cue with only markup is skipped",
			content: `1
00:00:01,000 --> 00:00:02,000
<i> </i>

2
00:00:02,000 --> 00:00:03,000
Line two`,
			want: []LyricEntry{
				{Text: "Line two", Ms: 2000},
			},
		},
		{
			name: "SRT timestamps with a dot or one hour digit",
			content: `1
00:00:03.000 --> 00:00:04.000
Dot

2
0:00:05,000 --> 0:00:06,000
One digit

3
1:00:07.250 --> 01:00:08,000
Both`,
			want: []LyricEntry{
				{Text: "Dot", Ms: 3000},
				{Text: "One digit", Ms: 5000},
				{Text: "Both", Ms: 3607250},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseLyrics(tt.content, func(int) {})
			if (err != nil) != tt.wantErr {
				t.Errorf("parseLyrics() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseLyrics() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseVTT(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []LyricEntry
		wantErr bool
	}{
		{
			name: "valid VTT",
			content: `WEBVTT

00:12.340 --> 00:15.000
Line one

00:25.670 --> 00:28.000
Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
				{Text: "Line two", Ms: 25670},
			},
			wantErr: false,
		},
		{
			name:    "no valid entries",
			content: `WEBVTT`,
			want:    nil,
			wantErr: true,
		},
		{
			name: "VTT with hours",
			content: `WEBVTT

01:00:12.340 --> 01:00:15.000
Line one

01:00:25.670 --> 01:00:28.000
Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 3612340},
				{Text: "Line two", Ms: 3625670},
			},
			wantErr: false,
		},
		{
			name: "VTT mixed hours and no-hours",
			content: `WEBVTT

00:12.340 --> 00:15.000
Line one

01:00:25.670 --> 01:00:28.000
Line two`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
				{Text: "Line two", Ms: 3625670},
			},
			wantErr: false,
		},
		{
			name: "VTT with extra whitespace around arrow",
			content: `WEBVTT

00:12.340  -->  00:15.000
Line one`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
			},
			wantErr: false,
		},
		{
			name: "VTT without WEBVTT header",
			content: `00:12.340 --> 00:15.000
Line one`,
			want: []LyricEntry{
				{Text: "Line one", Ms: 12340},
			},
			wantErr: false,
		},
		{
			name: "VTT invalid time is not taken as text",
			content: `WEBVTT

00:01.000 --> 00:02.000
00:99.999 --> 00:50.000
Line one

00:03.000 --> 00:04.000
Line two`,
			want: []LyricEntry{
				{Text: "Line two", Ms: 3000},
			},
			wantErr: false,
		},
		{
			name: "VTT tags are removed",
			content: `WEBVTT

00:01.000 --> 00:02.000
<v Bob>Rock &amp; <b>roll</b>

00:02.000 --> 00:03.000
<v.first Bob>One</v> <c.loud.red>two</c> <I>three</I> <u>four</u> <lang en-GB>five</lang>

00:03.000 --> 00:04.000
<ruby>One<rt> two</rt></ruby>

00:04.000 --> 00:05.000
<00:00:04.000><c> One</c> <00:04.500><c> two</c>`,
			want: []LyricEntry{
				{Text: "Rock & roll", Ms: 1000},
				{Text: "One two three four five", Ms: 2000},
				{Text: "One two", Ms: 3000},
				{Text: "One two", Ms: 4000},
			},
		},
		{
			name: "VTT text that is not markup is kept",
			content: `WEBVTT

00:01.000 --> 00:02.000
<i>I <3 you</i>

00:02.000 --> 00:03.000
<b>a < b > c</b>

00:03.000 --> 00:04.000
&lt;i&gt;R&B&lt;/i&gt;

00:04.000 --> 00:05.000
<c><chorus> wide  gap</c>`,
			want: []LyricEntry{
				{Text: "I <3 you", Ms: 1000},
				{Text: "a < b > c", Ms: 2000},
				{Text: "<i>R&B</i>", Ms: 3000},
				{Text: "<chorus> wide  gap", Ms: 4000},
			},
		},
		{
			name:    "VTT with CRLF line endings and a tag over two lines",
			content: "WEBVTT\r\n\r\n00:01.000 --> 00:02.000\r\n<v\r\nBob>Line one\r\ncontinues here</v>\r\n",
			want: []LyricEntry{
				{Text: "Line one continues here", Ms: 1000},
			},
		},
		{
			name: "VTT cue with only markup is skipped",
			content: `WEBVTT

00:01.000 --> 00:02.000
<v Bob> </v>

00:02.000 --> 00:03.000
<i>&nbsp;</i>

00:03.000 --> 00:04.000
Line three`,
			want: []LyricEntry{
				{Text: "Line three", Ms: 3000},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseLyrics(tt.content, func(int) {})
			if (err != nil) != tt.wantErr {
				t.Errorf("parseLyrics() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseLyrics() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseLyricsSortsByTimestamp(t *testing.T) {
	// Short slices stay in order even with an unstable sort, so this case needs many equal entries.
	equalContent := "[00:20.00]Last\n"
	var equalWant []LyricEntry
	for _, r := range "abcdefghijklmnopqrstuvwxyz" {
		equalContent += "[00:10.00]" + string(r) + "\n"
		equalWant = append(equalWant, LyricEntry{Text: string(r), Ms: 10000})
	}
	equalWant = append(equalWant, LyricEntry{Text: "Last", Ms: 20000})

	tests := []struct {
		name    string
		content string
		want    []LyricEntry
	}{
		{
			name:    "LRC repeated timestamps",
			content: "[00:10.00][00:50.00]Chorus\n[00:20.00]Verse",
			want:    []LyricEntry{{Text: "Chorus", Ms: 10000}, {Text: "Verse", Ms: 20000}, {Text: "Chorus", Ms: 50000}},
		},
		{
			name:    "SRT cues out of order",
			content: "1\n00:00:20,000 --> 00:00:25,000\nSecond\n\n2\n00:00:10,000 --> 00:00:15,000\nFirst",
			want:    []LyricEntry{{Text: "First", Ms: 10000}, {Text: "Second", Ms: 20000}},
		},
		{
			name:    "VTT cues out of order",
			content: "WEBVTT\n\n00:20.000 --> 00:25.000\nSecond\n\n00:10.000 --> 00:15.000\nFirst",
			want:    []LyricEntry{{Text: "First", Ms: 10000}, {Text: "Second", Ms: 20000}},
		},
		{
			name:    "equal timestamps keep file order",
			content: equalContent,
			want:    equalWant,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseLyrics(tt.content, func(int) {})
			if err != nil {
				t.Fatalf("parseLyrics() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseLyrics() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildSYLT(t *testing.T) {
	entries := []LyricEntry{
		{Text: "Line one", Ms: 0},
		{Text: "Line two", Ms: 19680},
	}

	payload := buildSYLT(entries, "eng")

	// Check header
	if payload[0] != 0x03 {
		t.Errorf("Expected encoding 0x03, got 0x%02x", payload[0])
	}
	if string(payload[1:4]) != "eng" {
		t.Errorf("Expected language 'eng', got '%s'", string(payload[1:4]))
	}
	if payload[4] != 0x02 {
		t.Errorf("Expected format 0x02, got 0x%02x", payload[4])
	}
	if payload[5] != 0x01 {
		t.Errorf("Expected type 0x01, got 0x%02x", payload[5])
	}
	if payload[6] != 0x00 {
		t.Errorf("Expected descriptor terminator 0x00, got 0x%02x", payload[6])
	}
}

func TestGetOutputPath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"/path/to/song.mp3", "/path/to/song - sylt.mp3"},
		{"song.mp3", "song - sylt.mp3"},
		{"/path/to/my song.mp3", "/path/to/my song - sylt.mp3"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := getOutputPath(tt.input)
			if got != filepath.FromSlash(tt.want) {
				t.Errorf("getOutputPath(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseSYLTFrame(t *testing.T) {
	tests := []struct {
		name      string
		frameData []byte
		wantErr   bool
		wantLang  string
		wantCount int
	}{
		{
			name: "valid SYLT frame UTF-8",
			frameData: func() []byte {
				// Build a valid SYLT frame
				entries := []LyricEntry{
					{Text: "Line one", Ms: 0},
					{Text: "Line two", Ms: 19680},
				}
				return buildSYLT(entries, "eng")
			}(),
			wantErr:   false,
			wantLang:  "eng",
			wantCount: 2,
		},
		{
			name: "valid SYLT frame UTF-16",
			frameData: func() []byte {
				// Manually build a UTF-16 SYLT frame
				buf := []byte{0x01}                 // UTF-16 encoding
				buf = append(buf, []byte("eng")...) // language
				buf = append(buf, 0x02)             // timestamp format: milliseconds
				buf = append(buf, 0x01)             // content type: lyrics
				buf = append(buf, 0x00, 0x00)       // empty descriptor (UTF-16 terminator)

				// Add UTF-16LE text entries
				buf = append(buf, []byte("L\x00i\x00n\x00e\x00 \x00o\x00n\x00e\x00")...) // "Line one" in UTF-16LE
				buf = append(buf, 0x00, 0x00)                                            // UTF-16 terminator
				buf = append(buf, 0x00, 0x00, 0x00, 0x00)                                // timestamp 0

				buf = append(buf, []byte("L\x00i\x00n\x00e\x00 \x00t\x00w\x00o\x00")...) // "Line two" in UTF-16LE
				buf = append(buf, 0x00, 0x00)                                            // UTF-16 terminator
				buf = append(buf, 0x00, 0x00, 0x4c, 0xe0)                                // timestamp 19680

				return buf
			}(),
			wantErr:   false,
			wantLang:  "eng",
			wantCount: 2,
		},
		{
			name:      "frame too short",
			frameData: []byte{0x03, 0x65, 0x6e},
			wantErr:   true,
		},
		{
			name:      "unsupported timestamp format",
			frameData: []byte{0x03, 0x65, 0x6e, 0x67, 0x01, 0x01, 0x00},
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries, lang, err := parseSYLTFrame(tt.frameData)
			if (err != nil) != tt.wantErr {
				t.Errorf("parseSYLTFrame() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				if lang != tt.wantLang {
					t.Errorf("parseSYLTFrame() lang = %v, want %v", lang, tt.wantLang)
				}
				if len(entries) != tt.wantCount {
					t.Errorf("parseSYLTFrame() entries count = %v, want %v", len(entries), tt.wantCount)
				}
			}
		})
	}
}

func TestParseSYLTFrame_UTF16(t *testing.T) {
	const ts = "\x00\x00\x03\xE8" // 1000 ms
	tests := []struct {
		name  string
		frame string
		want  string
	}{
		{
			name:  "descriptor and emoji, BOM LE",
			frame: "\x01eng\x02\x01" + "\xFF\xFEL\x00y\x00\x00\x00" + "\xFF\xFEH\x00\x3D\xD8\x25\xDD\x00\x00" + ts,
			want:  "H\U0001F525",
		},
		{
			// U+0100 ends in a zero byte, so the next character completes a misaligned pair.
			name:  "descriptor and emoji, BOM BE",
			frame: "\x01eng\x02\x01" + "\xFE\xFF\x01\x00\x00y\x00\x00" + "\xFE\xFF\x00H\xD8\x3D\xDD\x25\x00\x00" + ts,
			want:  "H\U0001F525",
		},
		{
			name:  "descriptor and emoji, UTF-16BE",
			frame: "\x02eng\x02\x01" + "\x01\x00\x00y\x00\x00" + "\x00H\xD8\x3D\xDD\x25\x00\x00" + ts,
			want:  "H\U0001F525",
		},
		{
			name:  "no BOM falls back to LE",
			frame: "\x01eng\x02\x01" + "L\x00y\x00\x00\x00" + "H\x00i\x00\x00\x00" + ts,
			want:  "Hi",
		},
		{
			name:  "BOM BE only on descriptor",
			frame: "\x01eng\x02\x01" + "\xFE\xFF\x00\x00" + "\x00H\x00i\x00\x00" + ts,
			want:  "Hi",
		},
		{
			name:  "text BOM wins over descriptor BOM",
			frame: "\x01eng\x02\x01" + "\xFE\xFF\x00\x00" + "\xFF\xFEH\x00i\x00\x00\x00" + ts,
			want:  "Hi",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := parseSYLTFrame([]byte(tt.frame))
			if err != nil {
				t.Fatalf("parseSYLTFrame() error = %v", err)
			}
			if want := []LyricEntry{{Text: tt.want, Ms: 1000}}; !reflect.DeepEqual(got, want) {
				t.Errorf("parseSYLTFrame() = %q, want %q", got, want)
			}
		})
	}
}

func TestParseSYLTFrame_Truncated(t *testing.T) {
	const ts = "\x00\x00\x03\xE8" // 1000 ms
	tests := []struct {
		name       string
		descriptor string
		entry      string
	}{
		{"Latin1", "\x00eng\x02\x01Ly\x00", "Hi\x00" + ts},
		{"UTF-16 with BOM", "\x01eng\x02\x01\xFF\xFEL\x00y\x00\x00\x00", "\xFF\xFEH\x00i\x00\x00\x00" + ts},
		{"UTF-16BE", "\x02eng\x02\x01\x00L\x00y\x00\x00", "\x00H\x00i\x00\x00" + ts},
		{"UTF-8", "\x03eng\x02\x01Ly\x00", "Hi\x00" + ts},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			frame := []byte(tt.descriptor + tt.entry + tt.entry)
			for n := 0; n <= len(frame); n++ {
				// The capacity limit turns any read past the end into a panic.
				got, _, err := parseSYLTFrame(frame[:n:n])
				if wantErr := n < len(tt.descriptor); (err != nil) != wantErr {
					t.Errorf("%d bytes: error = %v, wantErr %v", n, err, wantErr)
				}
				want := 0
				if n > len(tt.descriptor) {
					want = (n - len(tt.descriptor)) / len(tt.entry)
				}
				if len(got) != want {
					t.Errorf("%d bytes: got %d entries, want %d", n, len(got), want)
				}
			}
		})
	}
}

func FuzzParseSYLTFrame(f *testing.F) {
	f.Add(buildSYLT([]LyricEntry{{Text: "Hi", Ms: 1000}}, "eng"))
	f.Add([]byte("\x01eng\x02\x01\xFE\xFF\x00L\x00\x00\x00H\x00i\x00\x00\x00\x00\x03\xE8"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = parseSYLTFrame(data[:len(data):len(data)])
	})
}

func TestDecodeText(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		encoding byte
		want     string
		wantErr  bool
	}{
		{
			name:     "UTF-8",
			data:     []byte("Hello World"),
			encoding: 0x03,
			want:     "Hello World",
			wantErr:  false,
		},
		{
			name:     "Latin1",
			data:     []byte{0x48, 0x65, 0x6c, 0x6c, 0x6f}, // "Hello"
			encoding: 0x00,
			want:     "Hello",
			wantErr:  false,
		},
		{
			name:     "UTF-16LE",
			data:     []byte{0x48, 0x00, 0x69, 0x00}, // "Hi" in UTF-16LE
			encoding: 0x01,
			want:     "Hi",
			wantErr:  false,
		},
		{
			name:     "UTF-16BE",
			data:     []byte{0x00, 0x48, 0x00, 0x69}, // "Hi" in UTF-16BE
			encoding: 0x02,
			want:     "Hi",
			wantErr:  false,
		},
		{
			name:     "UTF-16 with BOM LE",
			data:     []byte{0xFF, 0xFE, 0x48, 0x00, 0x69, 0x00}, // BOM + "Hi" in UTF-16LE
			encoding: 0x01,
			want:     "Hi",
			wantErr:  false,
		},
		{
			name:     "UTF-16 with BOM BE",
			data:     []byte{0xFE, 0xFF, 0x00, 0x48, 0x00, 0x69}, // BOM + "Hi" in UTF-16BE
			encoding: 0x01,
			want:     "Hi",
			wantErr:  false,
		},
		{
			name:     "UTF-16LE surrogate pair",
			data:     []byte{0xFF, 0xFE, 0x3D, 0xD8, 0x25, 0xDD}, // U+1F525
			encoding: 0x01,
			want:     "\U0001F525",
			wantErr:  false,
		},
		{
			name:     "UTF-16BE surrogate pair",
			data:     []byte{0xD8, 0x3D, 0xDD, 0x25}, // U+1F525
			encoding: 0x02,
			want:     "\U0001F525",
			wantErr:  false,
		},
		{
			name:     "UTF-16BE unpaired surrogate",
			data:     []byte{0xD8, 0x3D, 0x00, 0x48}, // high surrogate + "H"
			encoding: 0x02,
			want:     "\uFFFDH",
			wantErr:  false,
		},
		{
			name:     "UTF-16 too short",
			data:     []byte{0x48}, // Single byte
			encoding: 0x01,
			want:     "",
			wantErr:  true,
		},
		{
			name:     "UTF-16BE odd length",
			data:     []byte{0x00, 0x48, 0x00}, // 3 bytes
			encoding: 0x02,
			want:     "",
			wantErr:  true,
		},
		{
			name:     "Unsupported encoding",
			data:     []byte("test"),
			encoding: 0xFF,
			want:     "",
			wantErr:  true,
		},
		{
			name:     "Empty data UTF-8",
			data:     []byte{},
			encoding: 0x03,
			want:     "",
			wantErr:  false,
		},
		{
			name:     "Empty data UTF-16",
			data:     []byte{},
			encoding: 0x01,
			want:     "",
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeText(tt.data, tt.encoding)
			if (err != nil) != tt.wantErr {
				t.Errorf("decodeText() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("decodeText() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetTextTerminator(t *testing.T) {
	tests := []struct {
		name     string
		encoding byte
		want     []byte
	}{
		{
			name:     "Latin1",
			encoding: 0x00,
			want:     []byte{0x00},
		},
		{
			name:     "UTF-16 with BOM",
			encoding: 0x01,
			want:     []byte{0x00, 0x00},
		},
		{
			name:     "UTF-16BE",
			encoding: 0x02,
			want:     []byte{0x00, 0x00},
		},
		{
			name:     "UTF-8",
			encoding: 0x03,
			want:     []byte{0x00},
		},
		{
			name:     "Unknown encoding",
			encoding: 0xFF,
			want:     []byte{0x00}, // fallback
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getTextTerminator(tt.encoding)
			if !bytes.Equal(got, tt.want) {
				t.Errorf("getTextTerminator(%d) = %v, want %v", tt.encoding, got, tt.want)
			}
		})
	}
}

func TestFindTerminator(t *testing.T) {
	tests := []struct {
		name       string
		data       []byte
		pos        int
		terminator []byte
		want       int
	}{
		{
			name:       "Single byte terminator found",
			data:       []byte{0x48, 0x65, 0x6c, 0x6c, 0x6f, 0x00, 0x57, 0x6f, 0x72, 0x6c, 0x64},
			pos:        0,
			terminator: []byte{0x00},
			want:       6,
		},
		{
			name:       "Double byte terminator found",
			data:       []byte{0x48, 0x00, 0x65, 0x00, 0x00, 0x00, 0x57, 0x00},
			pos:        0,
			terminator: []byte{0x00, 0x00},
			want:       6, // data is H\x00e\x00\x00\x00W\x00. Index 3 also has \x00\x00, but the aligned terminator is at index 4. Returns 4+2=6
		},
		{
			name:       "Terminator not found",
			data:       []byte{0x48, 0x65, 0x6c, 0x6c, 0x6f},
			pos:        0,
			terminator: []byte{0x00},
			want:       5,
		},
		{
			name:       "Start from middle",
			data:       []byte{0x48, 0x65, 0x6c, 0x00, 0x6f},
			pos:        2,
			terminator: []byte{0x00},
			want:       4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got := findTerminator(tt.data, tt.pos, tt.terminator)
			if got != tt.want {
				t.Errorf("findTerminator() ends at %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReadEncodedText(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		pos      int
		encoding byte
		wantText string
		wantPos  int
		wantErr  bool
	}{
		{
			name:     "UTF-8 text with terminator",
			data:     []byte("Hello\x00World"),
			pos:      0,
			encoding: 0x03,
			wantText: "Hello",
			wantPos:  6,
			wantErr:  false,
		},
		{
			name:     "UTF-16 text with terminator",
			data:     []byte{'H', 0x00, 'i', 0x00, 0x00, 0x00, 'W', 'o', 'r', 'l', 'd'},
			pos:      0,
			encoding: 0x01,
			wantText: "Hi",
			wantPos:  6,
			wantErr:  false,
		},
		{
			name:     "UTF-16 text without terminator, odd length",
			data:     []byte{'H', 0x00, 'i'},
			pos:      0,
			encoding: 0x01,
			wantText: "",
			wantPos:  3,
			wantErr:  true,
		},
		{
			name:     "Text without terminator",
			data:     []byte("Hello"),
			pos:      0,
			encoding: 0x03,
			wantText: "Hello",
			wantPos:  5,
			wantErr:  false,
		},
		{
			name:     "Empty data",
			data:     []byte{},
			pos:      0,
			encoding: 0x03,
			wantText: "",
			wantPos:  0,
			wantErr:  true,
		},
		{
			name:     "Position at end of data",
			data:     []byte("Hello"),
			pos:      5,
			encoding: 0x03,
			wantText: "",
			wantPos:  5,
			wantErr:  true,
		},
		{
			name:     "Position beyond data",
			data:     []byte("Hello"),
			pos:      10,
			encoding: 0x03,
			wantText: "",
			wantPos:  10,
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotText, gotPos, err := readEncodedText(tt.data, tt.pos, tt.encoding)
			if (err != nil) != tt.wantErr {
				t.Errorf("readEncodedText() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if gotText != tt.wantText {
				t.Errorf("readEncodedText() text = %v, want %v", gotText, tt.wantText)
			}
			if gotPos != tt.wantPos {
				t.Errorf("readEncodedText() pos = %v, want %v", gotPos, tt.wantPos)
			}
		})
	}
}

func TestNormalizeLanguageCode(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"eng", "eng", false},
		{"ENG", "eng", false},
		{"Eng", "eng", false},
		{"zho", "zho", false},
		{"ZHO", "zho", false},
		{"und", "und", false},
		{"en", "", true},   // too short
		{"engl", "", true}, // too long
		{"e1g", "", true},  // contains digit
		{"e-g", "", true},  // contains hyphen
		{"", "", true},     // empty
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := normalizeLanguageCode(tt.in)
			if (err != nil) != tt.wantErr {
				t.Errorf("normalizeLanguageCode(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("normalizeLanguageCode(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
