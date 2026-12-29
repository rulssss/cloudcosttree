package i18n

import "testing"

func TestSystemLanguage(t *testing.T) {
	fromOS := func() string { return "ja-JP" }
	for _, c := range []struct {
		env  map[string]string
		want Lang
	}{
		{nil, Japanese}, // no locale set: the system's own setting
		{map[string]string{"LANG": "es_AR.UTF-8"}, Spanish},
		{map[string]string{"LANG": "es_AR.UTF-8", "LC_MESSAGES": "de_DE"}, German},
		{map[string]string{"LANG": "es_AR.UTF-8", "LC_MESSAGES": "de_DE", "LC_ALL": "pt_BR"}, Portuguese},
		{map[string]string{"LANG": "C.UTF-8"}, English},
		{map[string]string{"LANG": "es_AR", "LC_ALL": "POSIX", "LANGUAGE": "es"}, English},
		{map[string]string{"LANG": "fr_FR.UTF-8"}, English},
		{map[string]string{"LANG": "fr_FR.UTF-8", "LANGUAGE": "fr:pt:es"}, Portuguese},
		{map[string]string{"LANGUAGE": "es"}, Japanese},
	} {
		got, _ := Parse(systemLanguage(func(k string) string { return c.env[k] }, fromOS))
		if got != c.want {
			t.Errorf("%v = %q, want %q", c.env, got, c.want)
		}
	}
}
