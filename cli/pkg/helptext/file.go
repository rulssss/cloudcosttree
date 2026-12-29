package helptext

import (
	"regexp"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// A file CloudCostTree writes for the user to edit (a usage file, a policy
// file) is a template too: its comments are laid out as a help page is, with
// the same {=} marker after the "# ", and its description: values are texts.
// Every other line (keys, values, names) is the same in every language.

const commentWidth = 76

var descriptionRE = regexp.MustCompile(`^(\s*description: )"((?:[^"\\]|\\.)*)"$`)

// FilePage points out a constant that is a file's template, so i18ntest
// finds its texts. It returns template as it is.
func FilePage(template string) string { return template }

// File is a file's template in the current language.
func File(template string) string {
	if i18n.Current() == i18n.English {
		return strings.ReplaceAll(template, verbatim, "")
	}
	var b strings.Builder
	eachBlock(template, func(comment []piece, line string) {
		if comment == nil {
			if m := descriptionRE.FindStringSubmatch(line); m != nil {
				line = m[1] + `"` + escaper.Replace(i18n.Text(unescaper.Replace(m[2]))) + `"`
			}
			b.WriteString(line + "\n")
			return
		}
		for _, l := range strings.Split(strings.TrimSuffix(layOut(comment, commentWidth), "\n"), "\n") {
			b.WriteString(strings.TrimRight("# "+l, " ") + "\n")
		}
	})
	return strings.TrimSuffix(b.String(), "\n")
}

// FileTexts lists what a file's template has to translate.
func FileTexts(template string) []string {
	var out []string
	eachBlock(template, func(comment []piece, line string) {
		if m := descriptionRE.FindStringSubmatch(line); m != nil {
			out = append(out, unescaper.Replace(m[2]))
		}
		out = append(out, texts(comment)...)
	})
	return out
}

var (
	unescaper = strings.NewReplacer(`\"`, `"`, `\\`, `\`)
	escaper   = strings.NewReplacer(`"`, `\"`, `\`, `\\`)
)

// eachBlock calls visit with every run of comment lines, parsed, and with
// every other line.
func eachBlock(template string, visit func(comment []piece, line string)) {
	lines := strings.Split(template, "\n")
	for i := 0; i < len(lines); {
		if !strings.HasPrefix(lines[i], "#") {
			visit(nil, lines[i])
			i++
			continue
		}
		var block []string
		for ; i < len(lines) && strings.HasPrefix(lines[i], "#"); i++ {
			block = append(block, strings.TrimPrefix(strings.TrimPrefix(lines[i], "#"), " "))
		}
		visit(parse(strings.Join(block, "\n"), true), "")
	}
}
