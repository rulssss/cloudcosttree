package tree

import (
	"strings"
	"testing"
)

func TestMeasurementWindowLineSaysWhenItIsAnEarlyEstimate(t *testing.T) {
	if got := measurementWindowLine(14, 0); got != "Window: last 14 days, scaled to a monthly run-rate" {
		t.Fatalf("full window line = %q", got)
	}
	if got := measurementWindowLine(3.25, 0); !strings.Contains(got, "3.2 days") || !strings.Contains(got, "early estimate") {
		t.Fatalf("3-day line = %q", got)
	}
	if got := measurementWindowLine(1.0/24, 0); !strings.Contains(got, "1.0 hours") || !strings.Contains(got, "early estimate") {
		t.Fatalf("1-hour line = %q", got)
	}
}

// Found in the 2026-12-02 live test: a Flow Log 31 minutes old was scaled from
// the one-hour floor but the line said "1.0 hours (since the Flow Log was
// enabled)", hiding that the monthly figures were understated ~2x.
func TestMeasurementWindowLineStatesRealMinutesWhenFloored(t *testing.T) {
	got := measurementWindowLine(1.0/24, 31.0/(24*60))
	for _, want := range []string{"only 31 minutes of data", "enabled 31 minutes ago", "scaled as if it were 1 hour", "understated"} {
		if !strings.Contains(got, want) {
			t.Fatalf("floored line = %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, "1.0 hours") {
		t.Fatalf("floored line still claims a full hour: %q", got)
	}
}
