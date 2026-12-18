package buildinfo

import "testing"

func TestReadable(t *testing.T) {
	cases := map[string]string{
		"v0.2.44":       "v0.2.44",
		"v0.2.44+dirty": "v0.2.44+dirty",
		"v0.0.0-20261216172245-baff7f48684f+dirty":  "dev (commit baff7f48684f)",
		"v0.0.0-20261216172245-baff7f48684f":        "dev (commit baff7f48684f)",
		"v0.2.45-0.20261216172245-baff7f48684f":     "dev (commit baff7f48684f)",
		"v0.3.0-rc.1.0.20261216172245-baff7f48684f": "dev (commit baff7f48684f)",
	}
	for in, want := range cases {
		if got := readable(in); got != want {
			t.Errorf("readable(%q) = %q, want %q", in, got, want)
		}
	}
}
