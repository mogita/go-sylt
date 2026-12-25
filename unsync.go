package main

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// flaggedFrames are frames that are marked as unsynchronised, although some writers set the flag without encoding the data.
type flaggedFrames struct {
	start, end int    // position of the decoded frames
	plain      []byte // the frames as they are stored
}

// unclearText is a text of a flagged frame that is valid with and without decoding.
type unclearText struct {
	id, used, other string
}

// chooseReadings replaces the flagged frames that were never encoded with their plain reading, and returns the texts for which that is unclear, where plainTag tells that another part of the tag is certainly not encoded.
func chooseReadings(frames []byte, flagged []flaggedFrames, version byte, plainTag bool) (chosen []byte, unclear []unclearText) {
	encodedTag := false
	fits := make([]readingFit, len(flagged))
	for i, part := range flagged {
		fits[i] = compareReadings(part.plain, frames[part.start:part.end], version)
		plainTag = plainTag || fits[i].onlyPlain()
		encodedTag = encodedTag || fits[i].onlyDecoded()
	}

	pos := 0
	for i, part := range flagged {
		fit, usePlain := fits[i], false
		switch {
		case fit.onlyPlain() || fit.onlyDecoded():
			usePlain = fit.plain
		case plainTag != encodedTag: // the same program wrote the other frames
			usePlain = plainTag
		default:
			usePlain = countGoodText(part.plain, version) > countGoodText(frames[part.start:part.end], version)
			if fit.plain && fit.plainText != fit.decodedText {
				used, other := aroundDifference(fit.plainText, fit.decodedText)
				if !usePlain {
					used, other = other, used
				}
				unclear = append(unclear, unclearText{fit.id, used, other})
			}
		}
		if usePlain {
			chosen = append(append(chosen, frames[pos:part.start]...), part.plain...)
			pos = part.end
		}
	}
	if pos == 0 {
		return frames, unclear
	}
	return append(chosen, frames[pos:]...), unclear
}

// readingFit tells in which readings the texts of a frame are valid.
type readingFit struct {
	id                     string
	plain, decoded         bool
	damaged                bool // the frame can also be a correctly encoded one with a damaged text
	plainText, decodedText string
}

func (f readingFit) onlyPlain() bool   { return f.plain && !f.decoded && !f.damaged }
func (f readingFit) onlyDecoded() bool { return f.decoded && !f.plain }

// compareReadings compares the first frame that differs between two readings of the same frames.
func compareReadings(plain, decoded []byte, version byte) (fit readingFit) {
	for {
		var a, b []byte
		a, plain = nextFrame(plain, version)
		b, decoded = nextFrame(decoded, version)
		if a == nil || b == nil {
			return fit
		}
		if bytes.Equal(a, b) {
			continue
		}
		var halfChar bool
		fit.id = string(a[:4])
		fit.plainText, fit.plain, _ = frameText(a, version)
		fit.decodedText, fit.decoded, halfChar = frameText(b, version)
		fit.damaged = halfChar && canFollowSpec(a[id3HeaderSize:])
		return fit
	}
}

// canFollowSpec reports whether b can be the result of the encoding in the specification, which adds 0x00 after 0xFF only before 0x00 and before 0xE0 or more.
func canFollowSpec(b []byte) bool {
	for i := 2; i < len(b); i++ {
		if b[i-2] == 0xFF && b[i-1] == 0 && b[i] != 0 && b[i] < 0xE0 {
			return false
		}
	}
	return true
}

// invalidText finds characters that do not exist, and a BOM that is read one byte too early.
var invalidText = regexp.MustCompile("[\uFF00\uFFFE\uFFFF]|\u00FE[\uFF00-\uFFFF]")

// frameText returns the texts of a frame, one per line, whether they are valid and followed by what belongs there, and whether half a character is the only problem.
func frameText(frame []byte, version byte) (text string, ok, halfChar bool) {
	data, err := frameData(frame, version)
	if err != nil || len(data) == 0 || data[0] > encodingUTF8 {
		return "", false, false
	}
	r := textReader{encoding: data[0], rest: data[1:]}
	switch id := string(frame[:4]); {
	case id == "COMM", id == "USLT":
		r.skip(3) // language
		r.next(true)
		r.next(false)
	case id == "TXXX":
		r.next(true)
		r.next(false)
	case id == "WXXX":
		r.next(true)
		url := bytes.TrimRight(r.rest, "\x00")
		r.invalid = r.invalid || bytes.ContainsFunc(url, func(c rune) bool { return c <= ' ' || c > '~' })
		r.rest = nil
	case id == "APIC":
		r.skip(bytes.IndexByte(r.rest, 0) + 2) // MIME type and picture type
		r.next(true)
		r.invalid = r.invalid || !slices.ContainsFunc(imageStarts, func(start string) bool { return bytes.HasPrefix(r.rest, []byte(start)) })
		r.rest = nil
	case id == "GEOB":
		r.skip(bytes.IndexByte(r.rest, 0) + 1) // MIME type
		r.next(true)
		r.next(true)
		r.rest = nil
	case id == "SYLT":
		r.skip(5) // language, format of the times and content type
		r.next(true)
		entries, _, complete, err := parseSYLT(data)
		inOrder := slices.IsSortedFunc(entries, func(a, b LyricEntry) int { return cmp.Compare(a.Ms, b.Ms) })
		r.invalid = r.invalid || err != nil || !complete || !inOrder
		lrc, _ := formatLRC(entries)
		r.texts = append(r.texts, lrc)
		r.rest = nil
	case id[0] == 'T', id == "IPLS":
		for first := true; first || len(r.rest) > 0; first = false {
			r.next(false)
		}
	default:
		return "", false, false
	}
	text = strings.TrimRight(strings.Join(r.texts, "\n"), "\n")
	valid := !r.invalid && len(bytes.Trim(r.rest, "\x00")) == 0 && !invalidText.MatchString(text)
	halfChar = r.halfChar || len(r.rest)%len(getTextTerminator(r.encoding)) != 0 || !utf8.ValidString(text) || strings.Contains(text, "\uFFFD")
	return text, valid && !halfChar, valid && halfChar
}

// imageStarts are the first bytes of the image formats in covers.
var imageStarts = []string{"\xff\xd8", "\x89PNG", "GIF8", "BM", "RIFF"}

// textReader reads the texts of a frame one after the other.
type textReader struct {
	encoding          byte
	order             binary.ByteOrder // of the text before, if that was not empty
	rest              []byte
	texts             []string
	invalid, halfChar bool
}

func (r *textReader) skip(n int) {
	r.invalid = r.invalid || n > len(r.rest)
	r.rest = r.rest[min(n, len(r.rest)):]
}

// next reads the next text, which must have a terminator or can end with the frame.
func (r *textReader) next(terminated bool) {
	start, end := findTerminator(r.rest, 0, getTextTerminator(r.encoding))
	data := r.rest[:start]
	r.invalid = r.invalid || terminated && start == end
	r.rest = r.rest[end:]

	text := ""
	switch r.encoding {
	case encodingUTF16BOM, encodingUTF16BE:
		var order binary.ByteOrder = binary.BigEndian
		if r.encoding == encodingUTF16BOM && len(data) > 0 {
			// Some writers put a BOM only on the first text.
			if order = bomByteOrder(data); order != nil {
				data = data[2:]
			} else {
				order = r.order
			}
			if len(data) > 0 {
				r.order = order
			}
		}
		if order == nil {
			r.invalid, order = true, binary.LittleEndian
		}
		r.halfChar = r.halfChar || len(data)%2 != 0
		text, _ = decodeUTF16(data[:len(data)/2*2], order)
	default:
		text, _ = decodeText(data, r.encoding)
	}
	r.texts = append(r.texts, text)
}

const (
	shownBefore = 20 // characters before the first difference
	shownText   = 40
)

// aroundDifference returns the line of both texts with the first difference, or a part of it.
func aroundDifference(a, b string) (partA, partB string) {
	x, y := []rune(a), []rune(b)
	same := 0
	for same < min(len(x), len(y)) && x[same] == y[same] {
		same++
	}
	from := same
	for from > 0 && x[from-1] != '\n' && same-from < shownBefore {
		from--
	}
	part := func(text []rune) string {
		end := min(len(text), from+shownText)
		for i := same + 1; i < end; i++ {
			if text[i] == '\n' {
				end = i
			}
		}
		shown := string(text[from:end])
		if from > 0 && text[from-1] != '\n' {
			shown = "..." + shown
		}
		if end < len(text) && text[end] != '\n' {
			shown += "..."
		}
		return shown
	}
	return part(x), part(y)
}
