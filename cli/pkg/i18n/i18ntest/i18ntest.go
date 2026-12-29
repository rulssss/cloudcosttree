// Package i18ntest checks the translations: every text the source passes to
// i18n.T, i18n.N, i18n.Plural, i18n.Errorf or one of their wrappers is
// translated into every language, keeping its numbers, names and format
// verbs. Only tests use it.
package i18ntest

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/helptext"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// Wrappers are the functions besides those of i18n whose argument at
// that index is a format for them.
type Wrappers map[string]int

// Source reads the Go files (tests excluded) and the HTML templates (.tmpl)
// under root and returns every text to translate, with where it is, plus the calls whose text isn't a
// constant and so can't be checked.
func Source(root string, wrappers Wrappers) (texts map[string]string, dynamic []string, err error) {
	texts = map[string]string{}
	byDir := map[string][]*ast.File{}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "testdata" || n == "node_modules" || n == "i18n" && p != root {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".tmpl") {
			data, err := os.ReadFile(p)
			for _, text := range templateTexts(string(data)) {
				if hasWords(text) {
					texts[text] = p
				}
			}
			return err
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		byDir[filepath.Dir(p)] = append(byDir[filepath.Dir(p)], f)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for _, files := range byDir {
		consts := constants(files)
		for _, f := range files {
			var inWrapper string // a wrapper passes its own parameter on
			ast.Inspect(f, func(n ast.Node) bool {
				if fd, ok := n.(*ast.FuncDecl); ok {
					inWrapper = ""
					if _, ok := wrappers[fd.Name.Name]; ok {
						inWrapper = fd.Name.Name
					}
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "writeHelp" && len(call.Args) == 2 {
					pos := fset.Position(call.Pos()).String()
					page, ok := eval(call.Args[1], consts)
					if !ok {
						dynamic = append(dynamic, pos)
					}
					for _, text := range helptext.Texts(page) {
						texts[text] = pos
					}
					return true
				}
				pos := fset.Position(call.Pos()).String()
				if fn, ok := call.Fun.(*ast.SelectorExpr); ok && fn.Sel.Name == "FilePage" && len(call.Args) == 1 {
					page, ok := eval(call.Args[0], consts)
					if !ok {
						dynamic = append(dynamic, pos)
					}
					for _, text := range helptext.FileTexts(page) {
						if hasWords(text) {
							texts[text] = pos
						}
					}
					return true
				}
				for _, arg := range formatArgs(call, wrappers) {
					if arg >= len(call.Args) {
						continue
					}
					s, ok := eval(call.Args[arg], consts)
					switch {
					case !ok && inWrapper == "":
						dynamic = append(dynamic, pos)
					case ok && hasWords(s):
						texts[s] = pos
					}
				}
				return true
			})
		}
	}
	sort.Strings(dynamic)
	return texts, dynamic, nil
}

var (
	actionRE = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	stringRE = `("(?:[^"\\]|\\.)*")`
	tmplRE   = regexp.MustCompile(`[\s({-](?:TH?|Plural (?:\([^)]*\)|\S+) ` + stringRE + `) ` + stringRE)
)

// templateTexts are the texts an html/template passes to its functions T, TH
// and Plural.
func templateTexts(tmpl string) []string {
	var out []string
	for _, action := range actionRE.FindAllString(tmpl, -1) {
		for _, m := range tmplRE.FindAllStringSubmatch(action, -1) {
			for _, q := range m[1:] {
				if s, err := strconv.Unquote(q); err == nil {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// formatArgs are the indexes of a call's formats to translate.
func formatArgs(call *ast.CallExpr, wrappers Wrappers) []int {
	name := ""
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		if fn.Sel.Name == "Say" { // i18n.Printer's
			return []int{0}
		}
		if x, ok := fn.X.(*ast.Ident); ok && x.Name == "i18n" {
			switch fn.Sel.Name {
			case "T", "N", "Errorf", "Mark":
				return []int{0}
			case "Plural", "NPlural":
				return []int{1, 2}
			}
			return nil
		}
		name = fn.Sel.Name
	case *ast.Ident:
		name = fn.Name
	}
	if i, ok := wrappers[name]; ok {
		return []int{i}
	}
	return nil
}

func constants(files []*ast.File) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			gd, ok := n.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				return true
			}
			for _, sp := range gd.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						out[name.Name] = vs.Values[i]
					}
				}
			}
			return true
		})
	}
	return out
}

func eval(e ast.Expr, consts map[string]ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		return constant.StringVal(constant.MakeFromLiteral(x.Value, x.Kind, 0)), true
	case *ast.ParenExpr:
		return eval(x.X, consts)
	case *ast.BinaryExpr:
		a, ok1 := eval(x.X, consts)
		b, ok2 := eval(x.Y, consts)
		return a + b, x.Op == token.ADD && ok1 && ok2
	case *ast.Ident:
		if v, ok := consts[x.Name]; ok {
			return eval(v, consts)
		}
	}
	return "", false
}

var (
	// No space flag ("% d"): help pages write "a flat % per type".
	verbRE = regexp.MustCompile(`%([-+#0]*)(?:\[(\d+)\])?(\*|\d+)?(?:\.(\d+))?([a-zA-Z%])`)
	// Bold marks and "<path>" placeholders of a help page.
	markerRE = regexp.MustCompile(`\{[BR]\}|<[^<>\s]+>`)
	letterRE = regexp.MustCompile(`\p{L}`)
	flagRE   = regexp.MustCompile(`(?:^|[\s("'/])(--?[a-z][a-z0-9-]*)`)
	numberRE = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	// What can't change, besides flags: snake_case and dotted names, CamelCase,
	// acronyms and names with digits, variables, commands.
	nameRE = regexp.MustCompile(`\b\w+_\w+\b|\b[A-Z]?[a-z]+[A-Z]\w*|\b[A-Z]{2,}[A-Za-z0-9]*\b|\b[A-Z]\d+\b|\bcloudcosttree\b|\b(?:Lambda|Aurora|Kinesis|Fargate|Terraform|Glue|Neptune|Windows|Linux|Spot|Savings Plan|Slack|Kendra)\b`)
)

// capitalWords are English words that nameRE takes for names: emphasis, and
// acronyms that have their own form in other languages.
var capitalWords = map[string]bool{
	"DB": true, "OS": true, "AI": true, "POSTs": true,
	"EXISTING": true, "INCREASED": true, "NEW": true, "NO": true, "SEVERAL": true, "TYPE": true, "DIRECTORY": true,
	"MEASURED": true, "DATA": true, "TRANSFER": true, "ANALYSIS": true, "RECONCILIATION": true,
	"NOT": true, "SET": true, "NAME": true, "NAMES": true, "ACTIVATED": true, "HIGH": true, "NOTABLE": true,
	"WARNING": true, "BLOCKED": true, "THREE": true, "COMPLY": true, "OVER": true, "POLICY": true, "VIOLATIONS": true,
}

var pluralRE = regexp.MustCompile(`^[A-Z]{2,}s$`) // IDs, ARNs: many languages say "los ID"

// hasWords is false for a format that only puts arguments together
// ("%s: %s"): it needs no translation, though it may have one.
func hasWords(s string) bool { return letterRE.MatchString(verbRE.ReplaceAllString(s, "")) }

// verbs lists a format's verbs with the argument each one takes.
func verbs(s string) []string {
	var out []string
	next := 1
	for _, m := range verbRE.FindAllStringSubmatch(s, -1) {
		if m[5] == "%" {
			out = append(out, "%%")
			continue
		}
		if m[2] != "" {
			next, _ = strconv.Atoi(m[2])
		}
		out = append(out, fmt.Sprintf("%d:%s%s.%s%s", next, m[1], m[3], m[4], m[5]))
		next++
	}
	sort.Strings(out)
	return out
}

func names(s string) []string {
	s = verbRE.ReplaceAllString(s, "0")
	if head, _, _ := strings.Cut(s, "("); strings.ToUpper(head) == head && strings.Contains(strings.TrimSpace(head), " ") {
		return nil // a heading in capitals: no way to tell its names
	}
	var out []string
	for _, m := range flagRE.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	out = append(out, markerRE.FindAllString(s, -1)...)
	for _, n := range nameRE.FindAllString(s, -1) {
		if capitalWords[n] {
			continue
		}
		if pluralRE.MatchString(n) {
			n = strings.TrimSuffix(n, "s")
		}
		out = append(out, n)
	}
	return out
}

func numbers(s string) []string {
	out := numberRE.FindAllString(verbRE.ReplaceAllString(s, " "), -1)
	sort.Strings(out)
	return out
}

// sameNumbers allows a translation to add 0, 1, 2 or 3: counts that English
// spells out ("two files") and Japanese writes as digits.
func sameNumbers(en, tr []string) bool {
	left := map[string]int{}
	for _, n := range en {
		left[n]++
	}
	for _, n := range tr {
		if left[n] > 0 {
			left[n]--
		} else if len(n) != 1 || n > "3" {
			return false
		}
	}
	for _, n := range left {
		if n > 0 {
			return false
		}
	}
	return true
}

// Problems compares a translation with its English text.
func Problems(en, tr string) []string {
	var out []string
	if strings.TrimSpace(tr) == "" {
		return []string{"missing"}
	}
	if a, b := verbs(en), verbs(tr); strings.Join(a, " ") != strings.Join(b, " ") {
		out = append(out, fmt.Sprintf("format verbs %v became %v", a, b))
	}
	if a, b := numbers(en), numbers(tr); !sameNumbers(a, b) {
		out = append(out, fmt.Sprintf("numbers %v became %v", a, b))
	}
	for _, n := range names(en) {
		if !strings.Contains(tr, n) {
			out = append(out, fmt.Sprintf("lost the name %q", n))
		}
	}
	lead := func(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " \t\n"))] }
	trail := func(s string) string { return s[len(strings.TrimRight(s, " \t\n")):] }
	if lead(en) != lead(tr) || trail(en) != trail(tr) {
		out = append(out, "leading or trailing spaces changed")
	}
	return out
}

// Check fails for every text under root missing a language or losing
// something in translation, for a text that isn't a constant, and for a
// translation nothing uses. also lists where else its texts may come from:
// more source folders whose use keeps a translation alive.
func Check(t *testing.T, root string, wrappers Wrappers, catalog i18n.Catalog, also ...string) {
	t.Helper()
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
	texts, dynamic, err := Source(root, wrappers)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dynamic {
		t.Errorf("%s: the text isn't a constant, so its translation can't be checked", d)
	}
	for en, pos := range texts {
		if catalog[en] == nil {
			t.Errorf("%s: no translations for %q", pos, en)
		}
	}
	used := map[string]string{}
	for _, dir := range also {
		more, _, err := Source(dir, wrappers)
		if err != nil {
			t.Fatal(err)
		}
		for en, pos := range more {
			used[en] = pos
		}
	}
	for en, tr := range catalog {
		if _, ok := texts[en]; !ok && used[en] == "" && hasWords(en) {
			t.Errorf("unused translation: %q", en)
		}
		for _, l := range i18n.Langs[1:] {
			for _, p := range Problems(en, tr[l]) {
				t.Errorf("%s: %s: %q -> %q", l, p, en, tr[l])
			}
		}
		if len(tr) != len(i18n.Langs)-1 {
			t.Errorf("%q has %d languages, want %d", en, len(tr), len(i18n.Langs)-1)
		}
	}
}
