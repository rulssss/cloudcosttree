package i18n_test

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

func writeData(t *testing.T, doc string) string {
	t.Helper()
	var out strings.Builder
	if err := i18n.WriteData(&out, func(w io.Writer) error { _, err := io.WriteString(w, doc); return err }); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestWriteData(t *testing.T) {
	speak(t, i18n.Spanish)
	doc := "{\n  \"reasons\": [\n    \"" + i18n.N("%s requests/month", "3M") + "\"\n  ],\n  \"name\": \"Week\"\n}\n"
	if got := writeData(t, doc); got != doc {
		t.Errorf("not asked for, but the document changed: %s", got)
	}

	t.Setenv(i18n.DataEnvVar, "1")
	got := writeData(t, doc)
	if !strings.HasPrefix(got, strings.TrimSuffix(doc, "\n}\n")) {
		t.Errorf("the data itself changed: %s", got)
	}
	var parsed struct {
		Translations map[string]string `json:"translations"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("%v in %s", err, got)
	}
	// "Week" is a text of ours, but here it is the name of something.
	if len(parsed.Translations) != 1 || parsed.Translations["3M requests/month"] != "3M solicitudes/mes" {
		t.Errorf("translations = %v", parsed.Translations)
	}

	for _, same := range []string{"{}\n", "[\n  \"3M requests/month\"\n]\n", "{\"a\": \"nothing of ours\"}\n", "not JSON"} {
		if got := writeData(t, same); got != same {
			t.Errorf("%q became %q", same, got)
		}
	}
	i18n.Set(i18n.English)
	if got := writeData(t, doc); got != doc {
		t.Errorf("English has nothing to translate: %s", got)
	}
}
