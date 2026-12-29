// Package i18n shows CloudCostTree's own texts in the website's five
// languages: English, Spanish, Portuguese, German and Japanese.
//
// The English text is the source and the key: a text with no translation
// comes out in English, never empty or as an identifier. Data (JSON,
// snapshots, the MCP server) always keeps the English text; only what is
// printed for a person is translated, at the moment it is printed:
//
//   - T formats a text in the current language. For a line being printed.
//   - N formats a text in English and remembers how it was made, so that Tr
//     can say it in the current language when it is finally printed. For a
//     text built far from where it is shown (why a resource has no price).
//   - Errorf is fmt.Errorf the same way: Error() stays in English, so code
//     and data can rely on it, and T or Tr say it in the current language.
//
// All take a format string that must be a constant: i18ntest reads them
// from the source and fails when one has no translation.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
	"sync/atomic"
)

// Lang is a language code: "en", "es", "pt", "de" or "ja".
type Lang string

const (
	English    Lang = "en"
	Spanish    Lang = "es"
	Portuguese Lang = "pt"
	German     Lang = "de"
	Japanese   Lang = "ja"
)

// Langs are the supported languages, English first.
var Langs = []Lang{English, Spanish, Portuguese, German, Japanese}

// Parse reads a language as people and systems write it ("es", "es-AR",
// "pt_BR.UTF-8", "JA"). ok is false when it isn't one of Langs.
func Parse(s string) (lang Lang, ok bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(s, "-_.@"); i >= 0 {
		s = s[:i]
	}
	for _, l := range Langs {
		if s == string(l) {
			return l, true
		}
	}
	return English, false
}

// Catalog maps an English text to its translations.
type Catalog map[string]map[Lang]string

//go:embed locales/*.json
var locales embed.FS

var (
	current atomic.Value // Lang
	asked   atomic.Bool

	mu      sync.Mutex
	sources = []fs.FS{locales}
	loaded  atomic.Pointer[Catalog]

	// made remembers, for each English text N built, its format and
	// arguments. Only filled when the language isn't English.
	made sync.Map // string -> madeText
)

type madeText struct {
	format string
	args   []any
}

// Set changes the language of the texts shown from here on.
func Set(l Lang) { current.Store(l) }

// SetAsked says whether the language was asked for by name (--lang or
// CLOUDCOSTTREE_LANG) rather than taken from the computer.
func SetAsked(on bool) { asked.Store(on) }

// ForTeam runs write in the language of what a whole team reads (a pull
// request comment, a Slack message): the current one when it was asked for
// by name, else English, whatever the computer of whoever runs it speaks.
func ForTeam(write func() error) error {
	if l := Current(); l != English && !asked.Load() {
		Set(English)
		defer Set(l)
	}
	return write()
}

// Current is the language texts are shown in; English until Set.
func Current() Lang {
	if l, ok := current.Load().(Lang); ok {
		return l
	}
	return English
}

// Register adds translation files (locales/*.json inside fsys), for a
// package outside this module with texts of its own.
func Register(fsys fs.FS) {
	mu.Lock()
	defer mu.Unlock()
	sources = append(sources, fsys)
	loaded.Store(nil)
}

// LoadCatalog reads every locales/*.json of fsys. The same English text in
// two files is an error unless both translate it the same way.
func LoadCatalog(fsys fs.FS) (Catalog, error) {
	files, err := fs.Glob(fsys, "locales/*.json")
	if err != nil {
		return nil, err
	}
	out := Catalog{}
	for _, name := range files {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		var c Catalog
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", path.Base(name), err)
		}
		for en, tr := range c {
			if prev, dup := out[en]; dup && fmt.Sprint(prev) != fmt.Sprint(tr) {
				return nil, fmt.Errorf("%s: %q is already translated differently in another file", path.Base(name), en)
			}
			out[en] = tr
		}
	}
	return out, nil
}

// OwnCatalog is the open core's own translations.
func OwnCatalog() (Catalog, error) { return LoadCatalog(locales) }

func catalog() Catalog {
	if c := loaded.Load(); c != nil {
		return *c
	}
	mu.Lock()
	defer mu.Unlock()
	if c := loaded.Load(); c != nil {
		return *c
	}
	all := Catalog{}
	for _, src := range sources {
		c, err := LoadCatalog(src)
		if err != nil {
			continue // tests load every file; a user gets English
		}
		for en, tr := range c {
			all[en] = tr
		}
	}
	loaded.Store(&all)
	return all
}

// lookup is format in the current language, or format itself.
func lookup(format string) string {
	l := Current()
	if l == English {
		return format
	}
	if tr := catalog()[format][l]; tr != "" {
		return tr
	}
	return format
}

// T is fmt.Sprintf in the current language. An argument that N made is
// translated too.
func T(format string, args ...any) string {
	if Current() == English {
		return fmt.Sprintf(strings.ReplaceAll(format, "%w", "%v"), args...)
	}
	return sprintf(lookup(format), args)
}

// Plural is T of one when n is 1 and of many otherwise. Both take the same
// arguments, n included when the text says it.
func Plural(n int, one, many string, args ...any) string {
	format := many
	if n == 1 {
		format = one
	}
	return T(format, args...)
}

// NPlural is Plural for a text made by N.
func NPlural(n int, one, many string, args ...any) string {
	format := many
	if n == 1 {
		format = one
	}
	return N(format, args...)
}

// N is fmt.Sprintf in English, remembering the text for Tr.
func N(format string, args ...any) string {
	s := fmt.Sprintf(format, args...)
	remember(s, format, args)
	return s
}

// remember lets Tr find how the English text s was made. A format that only
// repeats one of its arguments ("%s", a Join of one part) would hide how that
// argument was made, so it isn't kept.
func remember(s, format string, args []any) {
	if Current() == English {
		return
	}
	for _, a := range args {
		switch v := a.(type) {
		case string:
			if v == s {
				return
			}
		case error:
			if v != nil && v.Error() == s {
				return
			}
		}
	}
	made.Store(s, madeText{format, args})
}

// Known tells Tr how the current language says the English text en, for a
// text translated elsewhere: by another process, or by hand.
func Known(en, here string) {
	if en != "" && here != "" {
		remember(en, "%s", []any{here})
	}
}

// Join is strings.Join for texts N made, remembered as one.
func Join(parts []string, sep string) string {
	s := strings.Join(parts, sep)
	if Current() != English {
		args := make([]any, len(parts))
		verbs := make([]string, len(parts))
		for i, p := range parts {
			args[i], verbs[i] = p, "%s"
		}
		remember(s, strings.Join(verbs, strings.ReplaceAll(sep, "%", "%%")), args)
	}
	return s
}

// Tr says in the current language a text that N made. Any other text (a
// resource's name, a text read back from a file) is returned as it is.
func Tr(s string) string {
	if Current() == English {
		return s
	}
	m, ok := made.Load(s)
	if !ok {
		return s
	}
	t := m.(madeText)
	return sprintf(lookup(t.format), t.args)
}

// Localizer is an error with a text of its own in each language: Error()
// stays in English and Localized() is in the current one.
type Localizer interface{ Localized() string }

type textError struct {
	error  // what fmt.Errorf made
	format string
	args   []any
}

func (e *textError) Unwrap() error     { return e.error }
func (e *textError) Localized() string { return T(e.format, e.args...) }

// Errorf is fmt.Errorf (%w included) for an error a person may read.
func Errorf(format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	// Its message may end up inside another text as a plain string.
	remember(err.Error(), format, args)
	return &textError{err, format, args}
}

// Err says an error in the current language when it is one of ours; any
// other (the system's, another tool's) keeps its own words.
func Err(err error) string {
	if err == nil {
		return ""
	}
	if Current() != English {
		if l, ok := err.(Localizer); ok {
			return l.Localized()
		}
	}
	return Tr(err.Error())
}

// Mark points out a constant that is shown through Text (a table of labels,
// say), so i18ntest finds it. It returns s as it is.
func Mark(s string) string { return s }

// Word is a Marked text used as an argument of T or N, said in the current
// language there. Unlike a text made by N it leaves nothing for Tr to find, so
// a resource that happens to be called the same ("database") keeps its name.
type Word string

// Text is a Marked text, not a format, in the current language.
func Text(s string) string { return lookup(s) }

// Printer writes a text built of several pieces either in English or in the
// current language. An error with such a message makes Error() with Source
// and Localized() with Here.
type Printer struct{ english bool }

var (
	Source = Printer{english: true}
	Here   = Printer{}
)

// Say is T for this Printer.
func (p Printer) Say(format string, args ...any) string {
	if p.english {
		return fmt.Sprintf(format, args...)
	}
	return T(format, args...)
}

// Text is Text for this Printer.
func (p Printer) Text(s string) string {
	if p.english {
		return s
	}
	return Text(s)
}

// Err is Err for this Printer.
func (p Printer) Err(err error) string {
	if p.english {
		return err.Error()
	}
	return Err(err)
}

// sprintf formats with every argument that is itself a text of ours (made
// by N, or an error whose message is) translated.
func sprintf(format string, args []any) string {
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = a
		switch v := a.(type) {
		case string:
			out[i] = Tr(v)
		case Word:
			out[i] = Text(string(v))
		case error:
			if v != nil {
				out[i] = Err(v)
			}
		}
	}
	return fmt.Sprintf(strings.ReplaceAll(format, "%w", "%v"), out...)
}
