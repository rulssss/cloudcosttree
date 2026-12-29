package app

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// TestChooseLanguage: --lang works anywhere on any command and never reaches
// the command's own parser; without it, output that isn't a terminal (here,
// a test's) stays in English whatever the computer's language is.
func TestChooseLanguage(t *testing.T) {
	args := os.Args
	t.Cleanup(func() { os.Args = args; i18n.Set(i18n.English) })
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	t.Setenv(i18n.EnvVar, "")
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = out
	t.Cleanup(func() { os.Stdout = stdout; out.Close() })

	for _, c := range []struct {
		line, rest string
		want       i18n.Lang
	}{
		{"cloudcosttree main.tf", "cloudcosttree main.tf", "en"},
		{"cloudcosttree main.tf --lang es", "cloudcosttree main.tf", "es"},
		{"cloudcosttree --lang=pt iam ./infra", "cloudcosttree iam ./infra", "pt"},
	} {
		os.Args = strings.Fields(c.line)
		if err := chooseLanguage(); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(os.Args, " "); got != c.rest || i18n.Current() != c.want {
			t.Errorf("%q: args %q, language %q; want %q, %q", c.line, got, i18n.Current(), c.rest, c.want)
		}
	}
	os.Args = []string{"cloudcosttree", "main.tf", "--lang", "fr"}
	if err := chooseLanguage(); err == nil || !strings.Contains(err.Error(), "fr") {
		t.Errorf("--lang fr: err = %v, want one naming it", err)
	}
}

func TestJapaneseNoticeWraps(t *testing.T) {
	for _, line := range wrapWithHangingIndent("注: ", strings.Repeat("料金", 60), 62) {
		if w := len([]rune(line)); w > 33 {
			t.Errorf("line of %d characters (two columns each): %q", w, line)
		}
	}
}

// TestHelpPagesInEveryLanguage: a translated page keeps every command line
// and option of the English one, and shows no layout marker.
func TestHelpPagesInEveryLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.Set(i18n.English) })
	pages := map[string]func(){
		"cloudcosttree": printUsage, "tree": printTreeUsage, "analyze": printAnalyzeUsage, "diff": printDiffUsage,
		"update-prices": printUpdatePricesUsage, "ci": printCIUsage, "ci comment": printCICommentUsage,
		"history": printHistoryUsage, "usage": printUsageFileHelp, "iam": printIAMUsage, "mcp": printMCPHelp,
		"precommit": printPrecommitUsage, "demo": printDemoHelp,
	}
	kept := func(page string) []string {
		var out []string
		for _, line := range strings.Split(page, "\n") {
			line = strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(line, "cloudcosttree "):
				out = append(out, line)
			case strings.HasPrefix(line, "-"):
				out = append(out, strings.TrimRight(strings.Fields(line)[0], ".,"))
			}
		}
		return out
	}
	for name, print := range pages {
		i18n.Set(i18n.English)
		english := captureStdout(t, print)
		for _, l := range i18n.Langs[1:] {
			i18n.Set(l)
			page := captureStdout(t, print)
			if page == english {
				t.Errorf("%s --help isn't translated to %s", name, l)
			}
			for _, k := range kept(english) {
				if !strings.Contains(page, k) {
					t.Errorf("%s --help in %s lost %q", name, l, k)
				}
			}
			for _, marker := range []string{"{B}", "{R}", "{=}"} {
				if strings.Contains(page, marker) {
					t.Errorf("%s --help in %s shows %s", name, l, marker)
				}
			}
		}
	}
}

func TestNoticesAndErrorsInSpanish(t *testing.T) {
	i18n.Set(i18n.Spanish)
	t.Cleanup(func() { i18n.Set(i18n.English) })
	var b strings.Builder
	printNotice(io.Writer(&b), "warning", "could not generate the export: %v", os.ErrNotExist)
	if got := b.String(); !strings.Contains(got, "aviso:") || !strings.Contains(got, "no se pudo generar la exportación") {
		t.Errorf("printNotice = %q", got)
	}
	if got := errorLines("x", 62)[0]; got != "Error: x" {
		t.Errorf("errorLines = %q", got)
	}
}
