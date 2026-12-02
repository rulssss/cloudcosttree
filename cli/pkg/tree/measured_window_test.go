package tree

import (
	"strings"
	"testing"
)

func TestMeasurementWindowLineSaysWhenItIsAnEarlyEstimate(t *testing.T) {
	if got := measurementWindowLine(14); got != "Window: last 14 days, scaled to a monthly run-rate" {
		t.Fatalf("full window line = %q", got)
	}
	if got := measurementWindowLine(3.25); !strings.Contains(got, "3.2 days") || !strings.Contains(got, "early estimate") {
		t.Fatalf("3-day line = %q", got)
	}
	if got := measurementWindowLine(1.0 / 24); !strings.Contains(got, "1.0 hours") || !strings.Contains(got, "early estimate") {
		t.Fatalf("1-hour line = %q", got)
	}
}
