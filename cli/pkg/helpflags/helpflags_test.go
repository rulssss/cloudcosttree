package helpflags

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParserFlags(t *testing.T) {
	dir := t.TempDir()
	src := `package x

import "strings"

func parseFooCLI(args []string) {
	for _, arg := range args {
		switch {
		case arg == "-alpha", arg == "--alpha":
		case strings.HasPrefix(arg, "-beta="):
		}
	}
	helper(args)
	parseBarCLI(args)
}

func helper(args []string) {
	name := strings.TrimLeft(args[0], "-")
	switch name {
	case "gamma":
	}
	_ = "not a flag"
}

func parseBarCLI(args []string) { _ = args[0] == "--delta" }
`
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ParserFlags(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"parseFooCLI": {"alpha", "beta", "gamma"},
		"parseBarCLI": {"delta"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDocumented(t *testing.T) {
	help := "  -prices <path>  catalog\n  --max-monthly-cost <n>\n"
	for flag, want := range map[string]bool{
		"prices":           true,
		"max-monthly-cost": true,
		"max-monthly":      false,
		"cost":             false,
	} {
		if got := Documented(help, flag); got != want {
			t.Errorf("Documented(%q) = %v, want %v", flag, got, want)
		}
	}
}
