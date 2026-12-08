package budget

import (
	"strings"
	"testing"
)

func TestParseIncrease(t *testing.T) {
	cases := map[string]Increase{"200": {Value: 200}, "$200.5": {Value: 200.5}, " 15% ": {Value: 15, Percent: true}, "0": {}}
	for in, want := range cases {
		got, err := ParseIncrease(in)
		if err != nil || got != want {
			t.Errorf("ParseIncrease(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "-5", "abc", "%", "$15%x", "NaN"} {
		if _, err := ParseIncrease(bad); err == nil {
			t.Errorf("ParseIncrease(%q) accepted, want an error", bad)
		}
	}
}

func TestCheckTotal(t *testing.T) {
	if CheckTotal(100, Totals{Monthly: 100.004}) != nil {
		t.Error("within a cent of the limit must pass")
	}
	v := CheckTotal(100, Totals{Monthly: 250.5, SomeUnpriced: true})
	if v == nil || !v.Blocking() || v.Policy.Name != TotalPolicyName {
		t.Fatalf("CheckTotal = %+v, want a blocking violation", v)
	}
	for _, want := range []string{"$250.50/month", "$100.00/month limit", "couldn't be priced"} {
		if !strings.Contains(v.Detail, want) {
			t.Errorf("detail %q missing %q", v.Detail, want)
		}
	}
}

func TestCheckIncreaseDollars(t *testing.T) {
	lim := Increase{Value: 200}
	if v, _ := CheckIncrease(lim, Totals{Monthly: 1000}, Totals{Monthly: 1200}); v != nil {
		t.Error("exactly the limit must pass")
	}
	if v, _ := CheckIncrease(lim, Totals{Monthly: 1000}, Totals{Monthly: 400}); v != nil {
		t.Error("a decrease must never fail")
	}
	v, note := CheckIncrease(lim, Totals{Monthly: 1000}, Totals{Monthly: 1737.86})
	if v == nil || note != "" || !v.Blocking() || v.Policy.Name != IncreasePolicyName {
		t.Fatalf("CheckIncrease = %+v, %q; want a blocking violation", v, note)
	}
	if !strings.Contains(v.Detail, "adds $737.86/month, over the $200.00/month limit") {
		t.Errorf("detail = %q", v.Detail)
	}
}

func TestCheckIncreasePercent(t *testing.T) {
	lim := Increase{Value: 10, Percent: true}
	if v, _ := CheckIncrease(lim, Totals{Monthly: 1000}, Totals{Monthly: 1100}); v != nil {
		t.Error("+10% with a 10% limit must pass")
	}
	v, _ := CheckIncrease(lim, Totals{Monthly: 1000}, Totals{Monthly: 1250})
	if v == nil || !strings.Contains(v.Detail, "(+25.0%), over the 10% limit") || !strings.Contains(v.Detail, "$100.00/month on a $1000.00/month baseline") {
		t.Fatalf("CheckIncrease = %+v", v)
	}
	// New infrastructure: no percentage of $0.
	v, note := CheckIncrease(lim, Totals{}, Totals{Monthly: 50})
	if v != nil || !strings.Contains(note, "Use a dollar limit") {
		t.Errorf("$0 baseline = %+v, %q; want no violation and a note", v, note)
	}
	if v, note := CheckIncrease(lim, Totals{}, Totals{}); v != nil || note != "" {
		t.Errorf("$0 -> $0 = %+v, %q; want nothing", v, note)
	}
}
