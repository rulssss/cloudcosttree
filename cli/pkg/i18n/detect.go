package i18n

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// EnvVar picks the language when --lang isn't given.
const EnvVar = "CLOUDCOSTTREE_LANG"

// ErrNoValue: --lang was the last argument.
var ErrNoValue = errors.New("--lang needs a language: en, es, pt, de or ja")

// FromArgs takes --lang <code> (or --lang=<code>) out of a command line, so
// it works on every command and in any position. lang is "" when it isn't
// there. An unsupported language is an error: the user asked for it by name.
func FromArgs(args []string) (rest []string, lang Lang, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(rest, args[i:]...), lang, nil
		}
		name, value, hasValue := strings.Cut(arg, "=")
		if name != "--lang" && name != "-lang" {
			rest = append(rest, arg)
			continue
		}
		if !hasValue {
			i++
			if i >= len(args) {
				return rest, lang, ErrNoValue
			}
			value = args[i]
		}
		l, ok := Parse(value)
		if !ok {
			return rest, lang, fmt.Errorf("--lang %q isn't available: use en, es, pt, de or ja", value)
		}
		lang = l
	}
	return rest, lang, nil
}

// Asked reports whether the language was asked for by name: --lang, or
// CLOUDCOSTTREE_LANG.
func Asked(flag Lang) bool {
	return flag != "" || strings.TrimSpace(os.Getenv(EnvVar)) != ""
}

// Choose is the language to use: the --lang one, then CLOUDCOSTTREE_LANG,
// then the computer's when a person is looking at a terminal, else English.
// Without a terminal the output may be read by a program (the VS Code
// extension, a script, a CI step), which expects the English texts.
func Choose(flag Lang, terminal bool) Lang {
	if flag != "" {
		return flag
	}
	if v := strings.TrimSpace(os.Getenv(EnvVar)); v != "" {
		l, _ := Parse(v)
		return l
	}
	if !terminal {
		return English
	}
	l, _ := Parse(systemLanguage(os.Getenv, osLanguage))
	return l
}

// systemLanguage is the computer's language: the locale variables when one
// is set, in the order POSIX and GNU gettext give them, else what the
// operating system says (macOS and Windows have their own setting).
func systemLanguage(getenv func(string) string, fromOS func() string) string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(getenv(name))
		if v == "" {
			continue
		}
		if base, _, _ := strings.Cut(v, "."); base == "C" || base == "POSIX" {
			return "en" // asks for untranslated programs
		}
		// LANGUAGE is a list of preferences ("fr:es"), read only when a
		// locale is set.
		for _, pref := range strings.Split(getenv("LANGUAGE"), ":") {
			if _, ok := Parse(pref); ok {
				return pref
			}
		}
		return v
	}
	return fromOS()
}
