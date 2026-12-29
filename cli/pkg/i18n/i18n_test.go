package i18n_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n/i18ntest"
)

func speak(t *testing.T, l i18n.Lang) {
	t.Helper()
	i18n.Set(l)
	t.Cleanup(func() { i18n.Set(i18n.English) })
}

// TestTranslations: every text of the open core is in the five languages,
// with its numbers, names and %s kept.
func TestTranslations(t *testing.T) {
	catalog, err := i18n.OwnCatalog()
	if err != nil {
		t.Fatal(err)
	}
	i18ntest.Check(t, "../..", i18ntest.Wrappers{"unpricedf": 0, "printError": 0, "printNotice": 2, "warnf": 0, "PrintError": 0, "PrintNotice": 2, "note": 0, "errAt": 1}, catalog)
}

func TestProblems(t *testing.T) {
	for _, c := range []struct{ en, tr, want string }{
		{"%s has %d items", "%s tiene %d elementos", ""},
		{"%s has %d items", "%[2]d elementos en %[1]s", ""},
		{"%s has %d items", "%d elementos en %s", "verbs"},
		{"%s has %d items", "tiene %d elementos", "verbs"},
		{"100%% of %s", "todo %s", "verbs"},
		{"costs 0.25 vCPU", "cuesta 0.52 vCPU", "numbers"},
		{"pass --with-usage", "usa --con-uso", "--with-usage"},
		{"set monthly_gb", "define gb_mensual", "monthly_gb"},
		{"priced by CloudFormation", "calculado por la nube", "CloudFormation"},
		{"a flat % per type", "un % fijo por tipo", ""},
		{"the two files", "2 つのファイル", ""},
		{"at least 2", "3 件以上", "numbers"},
		{"the IDs", "los ID", ""},
		{"set {B}this{R}", "define {B}esto", "{R}"},
		{"over <n>", "más de n", "<n>"},
		{"Week", "", "missing"},
		{"Range: ", "Rango:", "spaces"},
		{"COST DISTRIBUTION (Full)", "DISTRIBUCIÓN DE COSTOS (completa)", ""},
	} {
		got := strings.Join(i18ntest.Problems(c.en, c.tr), "; ")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("Problems(%q, %q) = %q, want %q", c.en, c.tr, got, c.want)
		}
	}
}

func TestTextsFollowTheLanguage(t *testing.T) {
	if got := i18n.T("%s/month", "$5.00"); got != "$5.00/month" {
		t.Errorf("English by default, got %q", got)
	}
	speak(t, i18n.Spanish)
	if got := i18n.T("%s/month", "$5.00"); got != "$5.00/mes" {
		t.Errorf("T = %q", got)
	}
	// Not translated: English, never empty.
	if got := i18n.T("nobody translated %d", 3); got != "nobody translated 3" {
		t.Errorf("untranslated T = %q", got)
	}
	// N keeps English for the data; Tr says it, nested texts included.
	reason := i18n.N("%s requests/month", "1M")
	if reason != "1M requests/month" {
		t.Errorf("N = %q, want the English text", reason)
	}
	if got := i18n.Tr(reason); got != "1M solicitudes/mes" {
		t.Errorf("Tr = %q", got)
	}
	if got := i18n.T("assumed %s.", reason); got != "se supone: 1M solicitudes/mes." {
		t.Errorf("T with a text made by N = %q", got)
	}
	if got := i18n.T("assumed %s.", errors.New(reason)); got != "se supone: 1M solicitudes/mes." {
		t.Errorf("T with an error of ours = %q", got)
	}
	// A resource's own name is never translated.
	if got := i18n.Tr("others"); got != "others" {
		t.Errorf("Tr of a text N didn't make = %q", got)
	}
}

// TestErrorsFollowTheLanguage: Error() stays in English (code and tests read
// it, and errors.Is finds what it wraps); only Err and T translate it.
func TestErrorsFollowTheLanguage(t *testing.T) {
	speak(t, i18n.Spanish)
	inner := i18n.Errorf("no supported resources")
	err := i18n.Errorf("terraform plan contains %w", inner)
	if got := err.Error(); got != "terraform plan contains no supported resources" {
		t.Errorf("Error() = %q, want English", got)
	}
	if !errors.Is(err, inner) {
		t.Error("errors.Is doesn't find the wrapped error")
	}
	const es = "en el plan de Terraform no hay recursos compatibles"
	if got := i18n.Err(err); got != es {
		t.Errorf("Err = %q", got)
	}
	if got := i18n.T("could not read the configuration: %v", err); got != "no se pudo leer la configuración: "+es {
		t.Errorf("T with the error = %q", got)
	}
	// An error from elsewhere keeps its text.
	if got := i18n.Err(errors.New("exit status 1")); got != "exit status 1" {
		t.Errorf("Err of a foreign error = %q", got)
	}
}

func TestJoinAndPrinters(t *testing.T) {
	speak(t, i18n.Spanish)
	list := i18n.Join([]string{i18n.N("%d resources", 3), i18n.N("%d snapshots", 2)}, ", ")
	if list != "3 resources, 2 snapshots" {
		t.Errorf("Join = %q, want English", list)
	}
	if got := i18n.Tr(list); got != "3 recursos, 2 snapshots" {
		t.Errorf("Tr of the list = %q", got)
	}
	if en, es := i18n.Source.Say("How to continue:"), i18n.Here.Say("How to continue:"); en != "How to continue:" || es != "Cómo seguir:" {
		t.Errorf("Source says %q, Here says %q", en, es)
	}
}

// TestOnePartTexts: a Join of one part, or a format that only repeats its
// argument, still says what that part says (and doesn't loop on itself).
func TestOnePartTexts(t *testing.T) {
	speak(t, i18n.Spanish)
	part := i18n.N("%d resources", 7)
	for name, got := range map[string]string{
		"Join":   i18n.Join([]string{part}, ", "),
		"N":      i18n.N("%s", part),
		"Errorf": i18n.Errorf("%s", part).Error(),
		"%v":     i18n.N("%v", errors.New(part)),
	} {
		if got != part || i18n.Tr(got) != "7 recursos" {
			t.Errorf("%s: %q says %q", name, got, i18n.Tr(got))
		}
	}
	if got := i18n.Err(i18n.Errorf("%w", errors.New(part))); got != "7 recursos" {
		t.Errorf("an error that only wraps says %q", got)
	}
}

// TestKnown: a text translated somewhere else is said that way here.
func TestPlural(t *testing.T) {
	for n, want := range map[int]string{0: "0 files", 1: "1 file", 2: "2 files"} {
		if got := i18n.Plural(n, "%d file", "%d files", n); got != want {
			t.Errorf("Plural(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestKnown(t *testing.T) {
	speak(t, i18n.Spanish)
	i18n.Known("said by a worker", "dicho por otro proceso")
	i18n.Known("nothing", "")
	if a, b := i18n.Tr("said by a worker"), i18n.Tr("nothing"); a != "dicho por otro proceso" || b != "nothing" {
		t.Errorf("Known: %q, %q", a, b)
	}
	if got := i18n.T("could not read the configuration: %v", "said by a worker"); got != "no se pudo leer la configuración: dicho por otro proceso" {
		t.Errorf("inside another text: %q", got)
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]i18n.Lang{
		"es": "es", "es-AR": "es", "es_AR.UTF-8": "es", "PT-br": "pt", "de_DE@euro": "de", " ja ": "ja", "en_US": "en",
	} {
		if got, ok := i18n.Parse(in); !ok || got != want {
			t.Errorf("Parse(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "fr", "espanol", "C"} {
		if got, ok := i18n.Parse(in); ok || got != i18n.English {
			t.Errorf("Parse(%q) = %q, %v, want English and false", in, got, ok)
		}
	}
}

func TestFromArgs(t *testing.T) {
	for _, c := range []struct {
		in, rest string
		lang     i18n.Lang
		fails    bool
	}{
		{"main.tf -d", "main.tf -d", "", false},
		{"--lang es main.tf", "main.tf", "es", false},
		{"analyze main.tf --lang=pt-BR --optimize", "analyze main.tf --optimize", "pt", false},
		{"main.tf -lang ja", "main.tf", "ja", false},
		{"main.tf --lang", "", "", true},
		{"main.tf --lang fr", "", "", true},
		{"main.tf --lang=", "", "", true},
		{"guard -- --lang es", "guard -- --lang es", "", false},
	} {
		rest, lang, err := i18n.FromArgs(strings.Fields(c.in))
		if (err != nil) != c.fails {
			t.Errorf("%q: err = %v", c.in, err)
			continue
		}
		if !c.fails && (lang != c.lang || !reflect.DeepEqual(rest, strings.Fields(c.rest))) {
			t.Errorf("%q = %q, %q", c.in, rest, lang)
		}
	}
}

func TestChoose(t *testing.T) {
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	for _, c := range []struct {
		flag     i18n.Lang
		env      string
		terminal bool
		want     i18n.Lang
	}{
		{"es", "ja", true, "es"},
		{"", "ja", false, "ja"},
		{"", "fr", true, "en"},
		{"", "", true, "de"},
		{"", "", false, "en"}, // the extension, a script or CI reads English
	} {
		t.Setenv(i18n.EnvVar, c.env)
		if got := i18n.Choose(c.flag, c.terminal); got != c.want {
			t.Errorf("Choose(%q, %v) with %s=%q = %q, want %q", c.flag, c.terminal, i18n.EnvVar, c.env, got, c.want)
		}
	}
}

// TestWord: a word of ours inside a text is translated there, and a
// resource with the same name keeps it.
func TestWord(t *testing.T) {
	speak(t, i18n.Spanish)
	text := i18n.N("Cost Trend: %s", i18n.Word("Cost Trend"))
	if text != "Cost Trend: Cost Trend" {
		t.Errorf("N = %q, want English", text)
	}
	if got := i18n.T("Generated: %s", i18n.Word("Cost Trend")); got != "Generado: Tendencia de costos" {
		t.Errorf("T = %q", got)
	}
	if got := i18n.Tr("Cost Trend"); got != "Cost Trend" {
		t.Errorf("Tr of a name = %q, want it as it is", got)
	}
}

func TestNPlural(t *testing.T) {
	speak(t, i18n.Spanish)
	for n, want := range map[int][2]string{1: {"1 recommendation", "1 recomendación"}, 2: {"2 recommendations", "2 recomendaciones"}} {
		en := i18n.NPlural(n, "%d recommendation", "%d recommendations", n)
		if got := i18n.Tr(en); en != want[0] || got != want[1] {
			t.Errorf("%d: %q, %q; want %q", n, en, got, want)
		}
	}
}

// TestForTeam: English unless the language was asked for by name, and the
// run's language is back afterwards.
func TestForTeam(t *testing.T) {
	speak(t, i18n.Spanish)
	t.Cleanup(func() { i18n.SetAsked(false) })
	for _, c := range []struct {
		asked bool
		want  i18n.Lang
	}{{false, i18n.English}, {true, i18n.Spanish}} {
		i18n.SetAsked(c.asked)
		failed := errors.New("x")
		var in i18n.Lang
		if err := i18n.ForTeam(func() error { in = i18n.Current(); return failed }); !errors.Is(err, failed) {
			t.Errorf("error = %v", err)
		}
		if in != c.want || i18n.Current() != i18n.Spanish {
			t.Errorf("asked %v: wrote in %s and left %s", c.asked, in, i18n.Current())
		}
	}
}

// TestSourceReadsTemplates: the texts of an HTML template and of a file's
// template are checked too.
func TestSourceReadsTemplates(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"a.tmpl": `<p title="Not this">{{T "One %s" .Name}} {{if .X}}{{TH "Two %s" (code .Y)}}{{end}} {{Plural (len .A) "%d dog" "%d dogs" (len .A)}} {{Plural .N "%d \"cat\"" "%d cats" .N}} {{label "nor this"}}</p>`,
		"a.go":   "package a\n\nconst page = `# Three.\nkey: value\n`\n\nvar _ = helptext.FilePage(page)\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	texts, dynamic, err := i18ntest.Source(dir, nil)
	if err != nil || len(dynamic) > 0 {
		t.Fatal(err, dynamic)
	}
	want := []string{`%d "cat"`, "%d cats", "%d dog", "%d dogs", "One %s", "Three.", "Two %s"}
	if got := slices.Sorted(maps.Keys(texts)); !slices.Equal(got, want) {
		t.Errorf("texts = %q, want %q", got, want)
	}
}

func ExampleT() {
	fmt.Println(i18n.T("Please wait..."))
	// Output: Please wait...
}
