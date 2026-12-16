// Package helpflags lets a test check that every flag a command parses is
// named in that command's --help. The CLI parses its flags by hand
// (arg == "-x", strings.HasPrefix(arg, "-x="), case "--x", or a
// `switch name` on the flag name without its dashes), so the flags are read
// from the parser's source with go/ast rather than from a flag.FlagSet.
// Only tests use it.
package helpflags

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var (
	flagLiteral = regexp.MustCompile(`^--?([a-z][a-z0-9-]*)=?$`)
	bareName    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

// ParserFlags reads the Go package in dir (test files excluded) and returns,
// for every function named parse...CLI, the flag names (without dashes) it
// compares an argument against: its own string literals plus those of the
// package functions it calls, except other parse...CLI functions, which are
// other commands.
func ParserFlags(dir string) (map[string][]string, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		return nil, err
	}

	lits := map[string]map[string]bool{}
	calls := map[string]map[string]bool{}
	for _, p := range pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil || fd.Recv != nil {
					continue
				}
				name := fd.Name.Name
				lits[name] = map[string]bool{}
				calls[name] = map[string]bool{}
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.BasicLit:
						if s, ok := stringLit(x); ok {
							if m := flagLiteral.FindStringSubmatch(s); m != nil {
								lits[name][m[1]] = true
							}
						}
					case *ast.SwitchStmt:
						// `switch name { case "key", ... }` after the dashes
						// were trimmed (org, org diff, license).
						if id, ok := x.Tag.(*ast.Ident); ok && id.Name == "name" {
							for _, st := range x.Body.List {
								for _, e := range st.(*ast.CaseClause).List {
									if bl, ok := e.(*ast.BasicLit); ok {
										if s, ok := stringLit(bl); ok && bareName.MatchString(s) {
											lits[name][s] = true
										}
									}
								}
							}
						}
					case *ast.CallExpr:
						if id, ok := x.Fun.(*ast.Ident); ok {
							calls[name][id.Name] = true
						}
					}
					return true
				})
			}
		}
	}

	out := map[string][]string{}
	for name := range lits {
		if !isParser(name) {
			continue
		}
		flags := map[string]bool{}
		seen := map[string]bool{}
		var walk func(string)
		walk = func(fn string) {
			if seen[fn] {
				return
			}
			seen[fn] = true
			for l := range lits[fn] {
				flags[l] = true
			}
			for c := range calls[fn] {
				// normalizeLongFlags rewrites "--x" to "-x" for every
				// command at once: its literals are not what one parser
				// accepts.
				if c != "normalizeLongFlags" && (c == name || !isParser(c)) {
					walk(c)
				}
			}
		}
		walk(name)
		list := make([]string, 0, len(flags))
		for f := range flags {
			list = append(list, f)
		}
		sort.Strings(list)
		out[name] = list
	}
	return out, nil
}

// Check fails t for every flag a parse...CLI function in dir accepts that
// the help mapped to it in helps doesn't name, for every parser in dir with
// no help mapped, and for every mapped parser that no longer exists.
// capture runs a help printer and returns what it wrote to stdout.
// undocumented lists, per parser, flags left out of its help on purpose,
// each with its reason.
func Check(t *testing.T, dir string, helps map[string]func(), undocumented map[string]map[string]string, capture func(func()) string) {
	t.Helper()
	parsers, err := ParserFlags(dir)
	if err != nil {
		t.Fatal(err)
	}
	for parser := range parsers {
		if _, ok := helps[parser]; !ok {
			t.Errorf("%s has no help mapped in this test: add it", parser)
		}
	}
	for parser, print := range helps {
		flags, ok := parsers[parser]
		if !ok {
			t.Errorf("%s is mapped in this test but no longer exists", parser)
			continue
		}
		help := capture(print)
		for _, flag := range flags {
			if flag == "h" || flag == "help" {
				continue
			}
			if _, skip := undocumented[parser][flag]; skip {
				continue
			}
			if !Documented(help, flag) {
				t.Errorf("%s accepts -%s but its help doesn't name it", parser, flag)
			}
		}
	}
}

// Documented reports whether help names flag as "-flag" or "--flag", as a
// whole word.
func Documented(help, flag string) bool {
	re := regexp.MustCompile(`(^|[^a-zA-Z0-9-])--?` + regexp.QuoteMeta(flag) + `([^a-zA-Z0-9-]|$)`)
	return re.MatchString(help)
}

func isParser(name string) bool {
	return strings.HasPrefix(name, "parse") && strings.HasSuffix(name, "CLI")
}

func stringLit(bl *ast.BasicLit) (string, bool) {
	if bl.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(bl.Value)
	return s, err == nil
}
