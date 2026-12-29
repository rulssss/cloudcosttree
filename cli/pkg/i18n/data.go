package i18n

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// DataEnvVar asks for the translations next to the data: the VS Code
// extension sets it. JSON always holds the English texts; with this set, what
// is printed on stdout also gets a "translations" object at the end (English
// text -> text in the current language), so a program can show them.
const DataEnvVar = "CLOUDCOSTTREE_JSON_TRANSLATIONS"

// WriteData runs write, which prints one JSON document, and adds its
// "translations" when they were asked for. Without DataEnvVar, in English, or
// when nothing in it has a translation, the document isn't touched. Only for
// stdout: a file a person keeps has the same content whatever wrote it.
func WriteData(w io.Writer, write func(io.Writer) error) error {
	if Current() == English || strings.TrimSpace(os.Getenv(DataEnvVar)) == "" {
		return write(w)
	}
	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		return err
	}
	_, err := w.Write(addTranslations(buf.Bytes()))
	return err
}

func addTranslations(doc []byte) []byte {
	var data map[string]any
	if json.Unmarshal(doc, &data) != nil {
		return doc // a list, or not JSON: nowhere to add them
	}
	texts := map[string]string{}
	collectTexts("", data, texts)
	if len(texts) == 0 {
		return doc
	}
	var enc bytes.Buffer
	e := json.NewEncoder(&enc)
	e.SetIndent("  ", "  ")
	if e.Encode(texts) != nil {
		return doc
	}
	// The document stays byte for byte as it was, up to its last brace.
	body := bytes.TrimRight(doc, " \r\n\t")
	body = bytes.TrimRight(body[:len(body)-1], " \r\n\t")
	out := append(bytes.Clone(body), ",\n  \"translations\": "...)
	out = append(out, bytes.TrimSpace(enc.Bytes())...)
	return append(out, "\n}\n"...)
}

// collectTexts finds the strings of v that N made. A score's "label" is a
// Marked constant instead; those are looked up only there, since a resource
// may well be called like one of them ("database").
func collectTexts(key string, v any, texts map[string]string) {
	switch v := v.(type) {
	case map[string]any:
		for k, item := range v {
			collectTexts(k, item, texts)
		}
	case []any:
		for _, item := range v {
			collectTexts(key, item, texts)
		}
	case string:
		here := Tr(v)
		if here == v && key == "label" {
			here = Text(v)
		}
		if here != v {
			texts[v] = here
		}
	}
}
