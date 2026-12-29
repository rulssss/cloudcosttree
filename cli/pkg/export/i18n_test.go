package export

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

func policyDoc() Document {
	return Document{
		Title:   i18n.N("Infrastructure Cost Tree — %s", "shop"),
		Summary: []KV{{Key: i18n.Mark("Provider"), Value: "Provider", Name: true}},
		Tables: []Table{{
			Title: i18n.Mark("Policy Violations"), Headers: []string{i18n.Mark("Severity"), i18n.Mark("Resource"), i18n.Mark("Detail")},
			Rows: []Row{{Cells: []string{"CRITICAL", i18n.N("none found"), i18n.N("none found")}, Names: []int{1}, Severity: "critical"}},
		}},
		JSON: map[string]string{"title": "shop"},
		CSV:  []CSVTable{{Title: "Policy Violations", Headers: []string{"severity"}, Rows: [][]string{{"critical"}}}},
	}
}

func renderIn(t *testing.T, l i18n.Lang, f Format) string {
	t.Helper()
	i18n.Set(l)
	defer i18n.Set(i18n.English)
	var b bytes.Buffer
	if err := Render(policyDoc(), f, &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestRenderInEveryLanguage: people's formats speak the language and keep the
// user's names, the hidden marker and the severity's color; data formats are
// the same in every language.
func TestRenderInEveryLanguage(t *testing.T) {
	i18n.SetAsked(true)
	t.Cleanup(func() { i18n.SetAsked(false) })
	for _, l := range i18n.Langs[1:] {
		for _, f := range []Format{FormatJSON, FormatCSV} {
			if got, en := renderIn(t, l, f), renderIn(t, i18n.English, f); got != en {
				t.Errorf("%s: the %s changed:\n%s", l, f, got)
			}
		}
		i18n.Set(l)
		title, none := i18n.Text("Policy Violations"), i18n.Text("none found")
		i18n.Set(i18n.English)
		for _, f := range []Format{FormatMarkdown, FormatHTML, FormatPRComment, FormatSlack} {
			got := renderIn(t, l, f)
			if !strings.Contains(got, title) || strings.Contains(got, "Policy Violations") {
				t.Errorf("%s: the %s isn't in the language:\n%s", l, f, got)
			}
			if !strings.Contains(got, none) || !strings.Contains(got, "none found") {
				t.Errorf("%s: %s: the detail must be translated and the resource's name kept:\n%s", l, f, got)
			}
		}
		if got := renderIn(t, l, FormatHTML); !strings.Contains(got, `<html lang="`+string(l)+`">`) || !strings.Contains(got, `<tr class="sev-critical">`) {
			t.Errorf("%s: HTML without its language or severity color:\n%s", l, got)
		}
		if got := renderIn(t, l, FormatPRComment); !strings.HasPrefix(got, "<!-- cloudcosttree-report -->") {
			t.Errorf("%s: the comment lost its marker:\n%s", l, got)
		}
	}
}

// TestTeamFormatsNeedTheLanguageAsked: what a team reads doesn't follow the
// language of whoever's computer wrote it.
func TestTeamFormatsNeedTheLanguageAsked(t *testing.T) {
	for _, f := range []Format{FormatPRComment, FormatSlack} {
		if got, en := renderIn(t, i18n.German, f), renderIn(t, i18n.English, f); got != en {
			t.Errorf("%s changed without --lang:\n%s", f, got)
		}
	}
	if renderIn(t, i18n.German, FormatMarkdown) == renderIn(t, i18n.English, FormatMarkdown) {
		t.Error("Markdown must follow the run's language")
	}
}
