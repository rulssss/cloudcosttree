package pricing

import "testing"

func TestRDSExtendedSupportKey(t *testing.T) {
	cases := []struct {
		usageType, want string
		ok              bool
	}{
		{"ExtendedSupport:Yr1-Yr2:MySQL5.7", "Yr1-Yr2:MySQL5.7", true},
		{"EU-ExtendedSupport:Yr3:PostgreSQL11", "Yr3:PostgreSQL11", true},
		{"USE2-ExtendedSupport:Yr1-Yr2:ASv2:AuroraMySQL3", "Yr1-Yr2:ASv2:AuroraMySQL3", true},
		{"ASv2-ExtendedSupport:Yr3:AuroraPostgreSQL13", "Yr3:ASv2:AuroraPostgreSQL13", true},
		{"APN1-ASv2-ExtendedSupport:Yr3:AuroraPostgreSQL13", "Yr3:ASv2:AuroraPostgreSQL13", true},
		{"Outpost-ExtendedSupport:Yr3:MySQL5.7", "", false},
		{"ExtendedSupport:Yr3", "", false},
		{"InstanceUsage:db.r5.large", "", false},
	}
	for _, c := range cases {
		got, ok := rdsExtendedSupportKey(c.usageType)
		if got != c.want || ok != c.ok {
			t.Errorf("%q = %q, %v; want %q, %v", c.usageType, got, ok, c.want, c.ok)
		}
	}
}

func TestElastiCacheExtendedSupportKey(t *testing.T) {
	cases := []struct {
		usageType, want string
		ok              bool
	}{
		{"USE1-ExtendedSupportYr1_Yr2-NodeUsage:cache.m5.large", "Yr1_Yr2:cache.m5.large", true},
		{"EU-ExtendedSupportYr3-NodeUsage:cache.R7G.xlarge", "Yr3:cache.r7g.xlarge", true},
		{"ExtendedSupportYr3-NodeUsage:cache.t4g.micro", "Yr3:cache.t4g.micro", true},
		{"USE1-ExtendedSupportYr4-NodeUsage:cache.m5.large", "", false},
		{"USE1-NodeUsage:cache.m5.large", "", false},
		{"USE1-Outpost-ExtendedSupportYr3-NodeUsage:cache.m5.large", "", false},
	}
	for _, c := range cases {
		got, ok := elastiCacheExtendedSupportKey(c.usageType)
		if got != c.want || ok != c.ok {
			t.Errorf("%q = %q, %v; want %q, %v", c.usageType, got, ok, c.want, c.ok)
		}
	}
}
