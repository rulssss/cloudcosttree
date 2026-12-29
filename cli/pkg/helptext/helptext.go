// Package helptext renders the --help pages. A page is one English template
// laid out by hand; in another language each of its texts (a heading, a
// paragraph, what one option does) is translated on its own and laid out
// again in the same place, so commands, flags and examples stay as they are.
//
// Markers in a template: {B} and {R} turn bold on and off, and a line that
// starts with {=} is printed as it is in every language (a YAML example, a
// list of resource types).
package helptext

import (
	"regexp"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
)

const (
	verbatim = "{=}"
	minWidth = 80
	maxWidth = 104
	tabWidth = 8
)

// Render is the page in the current language, with bold and reset as the
// codes for {B} and {R} ("" for no color).
func Render(template, bold, reset string) string {
	out := strings.ReplaceAll(template, verbatim, "")
	if i18n.Current() != i18n.English {
		out = translate(template)
	}
	return strings.NewReplacer("{B}", bold, "{R}", reset).Replace(out)
}

// Texts lists what a template has to translate.
func Texts(template string) []string { return texts(parse(template, false)) }

func texts(pieces []piece) []string {
	var out []string
	for _, p := range pieces {
		if p.label != "" {
			out = append(out, p.label)
		}
		if p.text != "" {
			out = append(out, p.text)
		}
	}
	return out
}

func translate(template string) string {
	width := minWidth
	for _, line := range strings.Split(template, "\n") {
		w := textwidth.Of(plain(strings.TrimLeft(line, "\t"))) + tabWidth*strings.Count(line, "\t")
		width = max(width, min(w, maxWidth))
	}
	return layOut(parse(template, false), width)
}

func layOut(pieces []piece, width int) string {
	var b strings.Builder
	for _, p := range pieces {
		if p.text == "" {
			b.WriteString(p.head + "\n")
			continue
		}
		if p.label != "" {
			label := textwidth.PadRight(i18n.Text(p.label), textwidth.Of(p.label))
			p.head = strings.Replace(p.head, p.label, label, 1)
			p.head = textwidth.PadRight(strings.TrimRight(p.head, " ")+" ", p.col)
		}
		avail := width - tabWidth*strings.Count(p.head, "\t") - p.col
		tabs := strings.Repeat("\t", strings.Count(p.head, "\t"))
		hang := tabs + strings.Repeat(" ", p.col)
		first := p.head
		if p.ownLine {
			b.WriteString(p.head + "\n")
			first = hang
		}
		text := i18n.Text(p.text)
		if p.bold {
			text = "{B}" + text + "{R}"
		}
		for i, line := range textwidth.Wrap(text, max(avail, 30)) {
			if i == 0 {
				b.WriteString(first + line + "\n")
			} else {
				b.WriteString(hang + line + "\n")
			}
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// piece is a text with where it goes, or lines to print as they are
// (head, with no text).
type piece struct {
	head    string // what precedes the text on its line: tabs, indent, an option
	col     int    // the text's column, after the tabs
	text    string // on one line
	ownLine bool   // head has its own line: the text starts on the next one
	bold    bool   // the text is a heading
	label   string // in a file's comment, the word of ours in head ("Fields:")
}

var (
	entryRE = regexp.MustCompile(`^(\s*\S.*?\s{2,})(\S.*)$`)
	// An option that fills its column: one space before its text.
	tightRE   = regexp.MustCompile(`^(\s*-{1,2}[\w-]+ <[^>]+> )([^\s[<].*)$`)
	labelRE   = regexp.MustCompile(`^(\s+([A-Z][a-z]+:)\s+)(\S.*)$`)
	headingRE = regexp.MustCompile(`^\{B\}([^{}]*)\{R\}$`)
)

// parse splits a template into pieces; file is for a file's comment, where a
// line may start with a label ("Fields:  ...").
func parse(template string, file bool) []piece {
	lines := strings.Split(template, "\n")
	var out []piece
	for i := 0; i < len(lines); {
		line := lines[i]
		body := strings.TrimSpace(line)
		tabs := len(line) - len(strings.TrimLeft(line, "\t"))
		rest := line[tabs:]
		ind := indent(rest)
		i++

		// join appends the lines that continue a text while keep says so.
		join := func(text string, keep func(rest string, ind int) bool) string {
			for i < len(lines) {
				l := lines[i]
				b := strings.TrimSpace(l)
				if b == "" || strings.HasPrefix(l, verbatim) || strings.HasPrefix(b, "{B}") {
					break
				}
				r := strings.TrimLeft(l, "\t")
				if len(l)-len(r) != tabs || !keep(r, indent(r)) {
					break
				}
				text = glue(text, b)
				i++
			}
			return text
		}

		switch {
		case strings.HasPrefix(line, verbatim):
			out = append(out, piece{head: strings.TrimPrefix(line, verbatim)})
		case body == "" || isCommand(body):
			out = append(out, piece{head: line})
		case headingRE.MatchString(body):
			out = append(out, piece{head: line[:tabs+ind], col: ind, text: headingRE.FindStringSubmatch(body)[1], bold: true})
		case strings.HasPrefix(body, "{B}"):
			text := body
			for !strings.HasSuffix(text, ":") && i < len(lines) && strings.TrimSpace(lines[i]) != "" && !strings.HasPrefix(lines[i], verbatim) {
				text = glue(text, strings.TrimSpace(lines[i]))
				i++
			}
			out = append(out, piece{head: line[:tabs+ind], col: ind, text: text})
		case strings.HasPrefix(body, "- "):
			text := join(body[2:], func(_ string, n int) bool { return n == ind+2 })
			out = append(out, piece{head: line[:tabs+ind] + "- ", col: ind + 2, text: text})
		case file && labelRE.MatchString(rest):
			m := labelRE.FindStringSubmatch(rest)
			text := join(m[3], func(_ string, n int) bool { return n >= len(m[1]) })
			out = append(out, piece{head: m[1], col: len(m[1]), text: text, label: m[2]})
		case entryRE.MatchString(rest), tightRE.MatchString(rest):
			m := entryRE.FindStringSubmatch(rest)
			if m == nil {
				m = tightRE.FindStringSubmatch(rest)
			}
			col := len(m[1])
			text := join(m[2], func(_ string, n int) bool { return n >= col-3 && n > ind })
			out = append(out, piece{head: line[:tabs] + m[1], col: col, text: text})
		case strings.HasPrefix(body, "-"):
			// An option too long for its column: its text starts below.
			col := 0
			if i < len(lines) {
				if next := strings.TrimLeft(lines[i], "\t"); strings.TrimSpace(next) != "" && indent(next) > ind+4 {
					col = indent(next)
				}
			}
			if col == 0 {
				out = append(out, piece{head: line})
				continue
			}
			text := join("", func(_ string, n int) bool { return n >= col-3 && n > ind })
			out = append(out, piece{head: line, col: col, text: strings.TrimSpace(text), ownLine: true})
		case file && ind > 0:
			// An entry ("vpc_endpoint -> monthly_gb (on top of the"): it goes
			// on in the deeper lines below, if it is unfinished.
			col := 0
			text := join(body, func(r string, n int) bool {
				if col == 0 && n > ind && unfinished(body, strings.TrimSpace(r)) {
					col = n
				}
				return n == col
			})
			if col == 0 {
				col = ind + 4
			}
			out = append(out, piece{head: line[:tabs+ind], col: col, text: text})
		default:
			text := join(body, func(r string, n int) bool {
				return n == ind && !strings.HasPrefix(strings.TrimSpace(r), "- ") && !isCommand(strings.TrimSpace(r))
			})
			out = append(out, piece{head: line[:tabs+ind], col: ind, text: text})
		}
	}
	return out
}

// unfinished: does next go on with the text line starts?
func unfinished(line, next string) bool {
	return strings.Count(line, "(") > strings.Count(line, ")") ||
		strings.HasSuffix(line, "+") || strings.HasSuffix(line, "->") || strings.HasPrefix(next, "(")
}

// glue joins two lines of a text, a word broken after "-" or "/" too.
func glue(a, b string) string {
	if n := len(a); n > 1 && (a[n-1] == '-' || a[n-1] == '/') && a[n-2] != ' ' && a[n-2] != '-' {
		return a + b
	}
	return a + " " + b
}

func indent(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

// isCommand: a command line, or its continuation ("[--output text|json]").
func isCommand(body string) bool {
	return strings.HasPrefix(body, "cloudcosttree ") || strings.HasPrefix(body, "[")
}

func plain(s string) string {
	return strings.NewReplacer("{B}", "", "{R}", "", verbatim, "").Replace(s)
}
