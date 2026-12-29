package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// What the VS Code extension gets when it sets i18n.DataEnvVar.

func TestNoticeForTheExtensionIsOneLine(t *testing.T) {
	long := strings.Repeat("word ", 60) + "end"
	var out bytes.Buffer
	printNotice(&out, "note", "%s", long)
	if strings.Count(out.String(), "\n") < 2 {
		t.Fatalf("a terminal gets it wrapped: %q", out.String())
	}
	out.Reset()
	t.Setenv(i18n.DataEnvVar, "1")
	printNotice(&out, "note", "%s", long)
	if strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), long) {
		t.Errorf("got %q", out.String())
	}
}

func TestRenderToStdoutTranslatesOnlyJSON(t *testing.T) {
	i18n.Set(i18n.Spanish)
	t.Cleanup(func() { i18n.Set(i18n.English) })
	t.Setenv(i18n.DataEnvVar, "1")
	doc := export.Document{
		JSON: map[string]string{"reason": i18n.N("%s requests/month", "3M")},
		CSV:  []export.CSVTable{{Headers: []string{"reason"}, Rows: [][]string{{i18n.N("%s requests/month", "3M")}}}},
	}
	print := func(f export.Format) string {
		return captureStdout(t, func() {
			if err := renderToStdout(doc, f); err != nil {
				t.Error(err)
			}
		})
	}
	if out := print(export.FormatJSON); !strings.Contains(out, `"translations"`) {
		t.Errorf("JSON has no translations: %s", out)
	}
	if out := print(export.FormatCSV); strings.Contains(out, "translations") {
		t.Errorf("CSV changed: %s", out)
	}
}
