package parser

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCFNParamsFileFormats(t *testing.T) {
	write := func(body string) string {
		p := filepath.Join(t.TempDir(), "p.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	object := write(`{"Size": "m5.large", "Disk": "200"}`)
	list := write("\n [{\"ParameterKey\": \"Size\", \"ParameterValue\": \"m5.large\"}, {\"ParameterKey\": \"Disk\", \"ParameterValue\": \"200\", \"UsePreviousValue\": false}]")
	a, errA := loadCFNParamsFile(object)
	b, errB := loadCFNParamsFile(list)
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) || a["Size"] != "m5.large" {
		t.Errorf("object = %v (%v), list = %v (%v)", a, errA, b, errB)
	}

	previous := write(`[{"ParameterKey": "Size", "UsePreviousValue": true}, {"ParameterKey": "Disk", "ParameterValue": ""}]`)
	v, err := loadCFNParamsFile(previous)
	names, errN := PreviousValueParams(previous)
	if _, has := v["Size"]; err != nil || errN != nil || has || v["Disk"] != "" || !reflect.DeepEqual(names, []string{"Size"}) {
		t.Errorf("previous value: %v, %v, %v, %v", v, names, err, errN)
	}
	if names, err := PreviousValueParams(""); names != nil || err != nil {
		t.Errorf("no file: %v, %v", names, err)
	}

	for body, want := range map[string]string{
		`[{"ParameterValue": "x"}]`:  "entry 1 has no ParameterKey",
		`[{"ParameterKey": "Size"}]`: "Size has no ParameterValue",
		`["Size=m5.large"]`:          "could not parse",
		`"Size"`:                     "could not parse",
	} {
		if _, err := loadCFNParamsFile(write(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}
