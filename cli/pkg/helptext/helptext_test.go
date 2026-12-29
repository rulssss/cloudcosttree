package helptext

import (
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/textwidth"
)

const page = `{B}diff{R} - compare the cost of two infrastructure states.

{B}Options:{R}
	-h, --help             Show this help and exit
	--no-diff              Don't compare with the last commit
	--export <format>[:<path>]
	                       Overwrite an existing usage file

{B}Examples:{R}
	cloudcosttree diff a.tf b.tf
{=}	  Options:
`

// TestEnglishIsTheTemplate: English prints the page as written.
func TestEnglishIsTheTemplate(t *testing.T) {
	want := strings.NewReplacer("{B}", "<b>", "{R}", "</b>", "{=}", "").Replace(page)
	if got := Render(page, "<b>", "</b>"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTranslatedPage(t *testing.T) {
	i18n.Set(i18n.Spanish)
	t.Cleanup(func() { i18n.Set(i18n.English) })
	want := `<b>diff</b> - compara el costo de dos estados de la infraestructura.

<b>Opciones:</b>
	-h, --help             Muestra esta ayuda y termina
	--no-diff              No compara con el último commit
	--export <format>[:<path>]
	                       Sobrescribe un archivo de uso existente

<b>Ejemplos:</b>
	cloudcosttree diff a.tf b.tf
	  Options:
`
	if got := Render(page, "<b>", "</b>"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestLongTextsWrapUnderTheirColumn: a text of several lines goes back to
// one paragraph, laid out again under its option.
func TestLongTextsWrapUnderTheirColumn(t *testing.T) {
	const long = "\t--strict               Fail when a root can't be priced (by default it is\n" +
		"\t                       reported and the commit goes on)\n"
	if got := Texts(long); len(got) != 1 || got[0] != "Fail when a root can't be priced (by default it is reported and the commit goes on)" {
		t.Fatalf("Texts = %q", got)
	}
	for _, l := range i18n.Langs[1:] {
		i18n.Set(l)
		out := Render(long, "", "")
		i18n.Set(i18n.English)
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) < 2 {
			t.Errorf("%s: not wrapped:\n%s", l, out)
		}
		for i, line := range lines {
			if w := textwidth.Of(strings.TrimPrefix(line, "\t")) + tabWidth; w > maxWidth {
				t.Errorf("%s: %d columns: %q", l, w, line)
			}
			if i > 0 && !strings.HasPrefix(line, "\t"+strings.Repeat(" ", 23)) {
				t.Errorf("%s: not under its column: %q", l, line)
			}
		}
	}
}

const file = `# A file for the user to edit. Run this command after
# you edit it:
# {=}  cloudcosttree usage init
version: "1"
  - name: "Required tags"
    description: "This page has a \"quote\""
`

// TestFile: comments and descriptions are translated; code, names and keys
// aren't.
func TestFile(t *testing.T) {
	t.Cleanup(func() { i18n.Set(i18n.English) })
	want := []string{"A file for the user to edit. Run this command after you edit it:", `This page has a "quote"`}
	if got := FileTexts(file); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("FileTexts = %q, want %q", got, want)
	}
	if got, want := File(file), strings.ReplaceAll(file, "{=}", ""); got != want {
		t.Errorf("English:\n%s\nwant:\n%s", got, want)
	}
	i18n.Set(i18n.Spanish)
	got := File(file)
	for _, line := range []string{"#   cloudcosttree usage init", `  - name: "Required tags"`, `    description: "This page has a \"quote\""`, `version: "1"`} {
		if !strings.Contains(got, line+"\n") {
			t.Errorf("missing %q:\n%s", line, got)
		}
	}
}
