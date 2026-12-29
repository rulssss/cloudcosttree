// Package textwidth measures, pads, cuts and wraps text by the columns it
// takes in a terminal. Japanese characters take two columns and have no
// spaces between words, so counting characters breaks every table.
package textwidth

import (
	"strings"
	"unicode"

	"golang.org/x/text/width"
)

func runeWidth(r rune) int {
	if isCJK(r) {
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			return 2
		}
	}
	return 1
}

// isCJK is a Japanese or Chinese character, their punctuation included.
// Other wide characters (emoji) keep counting as one column, as the reports
// always have.
func isCJK(r rune) bool {
	switch {
	case r < 0x2E80:
		return false
	case r >= 0x3000 && r <= 0x303F, r >= 0xFF00 && r <= 0xFFEF, r == 'ー':
		return true
	}
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// Of is the number of columns s takes.
func Of(s string) int {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

// PadRight fills s with spaces on the right up to w columns.
func PadRight(s string, w int) string {
	if n := w - Of(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// PadLeft fills s with spaces on the left up to w columns.
func PadLeft(s string, w int) string {
	if n := w - Of(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}

// Truncate cuts s to at most w columns, ending in "..." when it doesn't fit.
func Truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if Of(s) <= w {
		return s
	}
	if w <= 3 {
		return strings.Repeat(".", w)
	}
	used := 0
	for i, r := range s {
		if used += runeWidth(r); used > w-3 {
			return s[:i] + "..."
		}
	}
	return s
}

// Japanese typesetting (kinsoku): these can't start a line...
const noLineStart = "、。，．・：；？！゛゜ヽヾゝゞ々ー）］｝〕〉》」』】〟ぁぃぅぇぉっゃゅょゎァィゥェォッャュョヮヵヶ％"

// ...and these can't end one.
const noLineEnd = "（［｛〔〈《「『【〝"

// Wrap packs text into lines of at most w columns, breaking at spaces and
// between Japanese characters. A longer single word keeps its own line. Nil
// for a blank text.
func Wrap(text string, w int) []string {
	var lines []string
	cur, curW := "", 0
	for _, word := range strings.Fields(text) {
		for i, piece := range breakable(word) {
			gap := ""
			if i == 0 && cur != "" {
				gap = " "
			}
			pw := Of(piece)
			if cur != "" && curW+len(gap)+pw > w {
				lines = append(lines, cur)
				cur, curW, gap = "", 0, ""
			}
			cur += gap + piece
			curW += len(gap) + pw
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// breakable splits a word where a line may break inside it: around each
// Japanese character. A word without any is returned whole.
func breakable(word string) []string {
	runes := []rune(word)
	var out []string
	start := 0
	for i := 1; i < len(runes); i++ {
		a, b := runes[i-1], runes[i]
		if !isCJK(a) && !isCJK(b) {
			continue
		}
		if strings.ContainsRune(noLineStart, b) || strings.ContainsRune(noLineEnd, a) {
			continue
		}
		// ASCII punctuation closing or opening Japanese text stays with it.
		if strings.ContainsRune(".,:;!?)]}%", b) || strings.ContainsRune("([{$", a) {
			continue
		}
		out = append(out, string(runes[start:i]))
		start = i
	}
	return append(out, string(runes[start:]))
}
