package app

import "testing"

func TestParseUsageInitFor(t *testing.T) {
	cfg, ok := parseUsageFileCLI([]string{"init", "u.yaml", "--for", "template.json", "--force"})
	if !ok || cfg.usageFilePath != "u.yaml" || cfg.usageFileFor != "template.json" || !cfg.usageFileForce {
		t.Fatalf("cfg = %+v, ok = %v", cfg, ok)
	}
	cfg, ok = parseUsageFileCLI([]string{"init", "--for=./infra", "--prices=p.json"})
	if !ok || cfg.pricesPath != "p.json" || cfg.usageFilePath != "usage.yaml" || cfg.usageFileFor != "./infra" {
		t.Fatalf("cfg = %+v, ok = %v", cfg, ok)
	}
	if _, ok := parseUsageFileCLI([]string{"init", "--for"}); ok {
		t.Fatal("--for without a value must be rejected")
	}
}

// analyze's own legend says "Use -d or --detailed", so analyze must accept it.
func TestAnalyzeAcceptsDetailed(t *testing.T) {
	for _, flag := range []string{"-d", "--detailed"} {
		cfg, ok := parseAnalyzeCLI(normalizeLongFlags([]string{"infra.yaml", flag}))
		if !ok || !cfg.detailed {
			t.Errorf("analyze %s: ok = %v, detailed = %v", flag, ok, cfg.detailed)
		}
	}
}
