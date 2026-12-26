package finops

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestScenarioTarget(t *testing.T) {
	if got := scenarioTarget(model.Resource{Name: "web", Address: "aws_instance.web"}); got != "aws_instance.web" {
		t.Errorf("scenarioTarget with Address set = %q, want the Address", got)
	}
	if got := scenarioTarget(model.Resource{Name: "web"}); got != "web" {
		t.Errorf("scenarioTarget with no Address = %q, want the Name", got)
	}
}

func TestSingleFlagFix(t *testing.T) {
	r := model.Resource{Type: "ebs", Name: "data"}
	fix := singleFlagFix(r, "volume-type", "gp3")
	if fix == nil {
		t.Fatal("expected a Fix for a valid (flag, type) pair, got nil")
	}
	if fix.Target != "data" || fix.Flags["volume-type"] != "gp3" || fix.Remove || fix.NeedsReview {
		t.Errorf("fix = %+v, want Target=data Flags={volume-type:gp3} Remove=false NeedsReview=false", fix)
	}

	// instance-class targets database and cache types — not a valid pairing for
	// "ebs", so this must stay nil rather than emit a scenario entry the
	// what-if engine would reject.
	if got := singleFlagFix(r, "instance-class", "db.t3.large"); got != nil {
		t.Errorf("expected nil for a (flag, type) pair resourcespec doesn't support, got %+v", got)
	}
}

// TestRuleFixSafeMechanicalRules covers every declared-config rule that
// gets a Fix with NeedsReview:false — the set --optimize auto-applies. Each
// case asserts the exact target/flag/value tree.BuildOptimizeChanges (and a
// hand-written --scenario file) would also produce.
func TestRuleFixSafeMechanicalRules(t *testing.T) {
	catalog := testCatalog(t)

	cases := []struct {
		name     string
		resource model.Resource
		rule     resourceRule
		wantFlag string
		wantVal  string
	}{
		{
			name:     "ruleGP2ToGP3 on ebs",
			resource: model.Resource{Type: "ebs", Name: "data", VolumeType: "gp2", SizeGB: 500},
			rule:     ruleGP2ToGP3,
			wantFlag: "volume-type",
			wantVal:  "gp3",
		},
		{
			name:     "ruleProvisionedIOPSToGP3 on ebs",
			resource: model.Resource{Type: "ebs", Name: "data", VolumeType: "io1", SizeGB: 500, IOPS: 4000},
			rule:     ruleProvisionedIOPSToGP3,
			wantFlag: "volume-type",
			wantVal:  "gp3",
		},
		{
			name:     "ruleOldGenerationInstance on ec2",
			resource: model.Resource{Type: "ec2", Name: "web", InstanceType: "t2.large"},
			rule:     ruleOldGenerationInstance,
			wantFlag: "instance-type",
			wantVal:  "t3.large",
		},
		{
			name:     "ruleOldGenerationInstance on rds",
			resource: model.Resource{Type: "rds", Name: "db", InstanceType: "db.m4.large"},
			rule:     ruleOldGenerationInstance,
			wantFlag: "instance-class",
			wantVal:  "db.m5.large",
		},
		{
			name: "ruleRDSBackupRetention",
			// Needs a measured BackupStorage above the free allocation (the
			// DB's own storage) for there to be a real, retention-driven
			// backup cost to reclaim -- see the rule's doc comment.
			resource: model.Resource{Type: "rds", Name: "db", InstanceType: "db.m5.large", BackupDays: 45, SizeGB: 100, BackupStorage: 400},
			rule:     ruleRDSBackupRetention,
			wantFlag: "rds-backup-retention",
			wantVal:  "30",
		},
		{
			name:     "ruleNonProdAlwaysOn",
			resource: model.Resource{Type: "ec2", Name: "staging-worker", InstanceType: "m5.large"},
			rule:     ruleNonProdAlwaysOn,
			wantFlag: "hours-per-month",
			wantVal:  "173",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rm := resourceMonthly{Resource: c.resource, Monthly: monthlyCost(c.resource, catalog)}
			rec := c.rule(rm, catalog)
			if rec == nil {
				t.Fatal("expected a recommendation, got nil")
			}
			if rec.Fix == nil {
				t.Fatal("expected a non-nil Fix")
			}
			if rec.Fix.Remove {
				t.Error("expected Remove=false for a same-resource attribute fix")
			}
			if rec.Fix.NeedsReview {
				t.Error("expected NeedsReview=false — this rule's fix should be auto-applied by --optimize")
			}
			wantTarget := scenarioTarget(c.resource)
			if rec.Fix.Target != wantTarget {
				t.Errorf("Fix.Target = %q, want %q", rec.Fix.Target, wantTarget)
			}
			if got := rec.Fix.Flags[c.wantFlag]; got != c.wantVal {
				t.Errorf("Fix.Flags[%q] = %q, want %q (flags: %+v)", c.wantFlag, got, c.wantVal, rec.Fix.Flags)
			}
			if len(rec.Fix.Flags) != 1 {
				t.Errorf("Fix.Flags = %+v, want exactly one entry", rec.Fix.Flags)
			}
		})
	}
}

// TestRuleGP2ToGP3NoRecommendationForRDS confirms ruleGP2ToGP3 correctly
// produces no recommendation for RDS storage: RDS's own real per-GB rate
// (unlike EC2 EBS's) genuinely prices gp2 and gp3 identically (confirmed
// against the real bulk offer file — see pkg/pricing.rdsStoragePerGBMonthPrices'
// doc comment), so there's no real savings to recommend. Before RDS storage
// was priced against its own real rate, this rule wrongly reused EC2 EBS's
// gp2/gp3 price gap and always recommended switching.
func TestRuleGP2ToGP3NoRecommendationForRDS(t *testing.T) {
	catalog := testCatalog(t)
	r := model.Resource{Type: "rds", Name: "db", InstanceType: "db.t3.medium", VolumeType: "gp2", SizeGB: 200}
	rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
	if rec := ruleGP2ToGP3(rm, catalog); rec != nil {
		t.Errorf("ruleGP2ToGP3(rds gp2) = %+v, want nil (RDS prices gp2/gp3 storage identically)", rec)
	}
}

// TestRuleFixNeedsReviewRules covers the rules whose Fix is well-defined but
// requires human confirmation first — --optimize must never auto-apply
// these, only offer them.
func TestRuleFixNeedsReviewRules(t *testing.T) {
	catalog := testCatalog(t)

	t.Run("ruleGravitonMigration", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "web", InstanceType: "m5.xlarge"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleGravitonMigration(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.Fix == nil {
			t.Fatal("expected a non-nil Fix (Graviton is a well-defined change, just one that needs review)")
		}
		if !rec.Fix.NeedsReview {
			t.Error("expected NeedsReview=true — an architecture change must never be auto-applied by --optimize")
		}
		if rec.Fix.Flags["instance-type"] != "m6g.xlarge" {
			t.Errorf("Fix.Flags[instance-type] = %q, want m6g.xlarge", rec.Fix.Flags["instance-type"])
		}
	})

	t.Run("ruleRDSMultiAZ", func(t *testing.T) {
		r := model.Resource{Type: "rds", Name: "db", InstanceType: "db.m5.large", MultiAZ: true}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleRDSMultiAZ(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.Fix == nil || !rec.Fix.NeedsReview {
			t.Fatalf("Fix = %+v, want non-nil with NeedsReview=true (an HA change must never be auto-applied)", rec.Fix)
		}
		if rec.Fix.Flags["no-multi-az"] == "" {
			t.Errorf("Fix.Flags = %+v, want a no-multi-az entry", rec.Fix.Flags)
		}
	})

	t.Run("ruleDynamoProvisionedHighCapacity", func(t *testing.T) {
		r := model.Resource{Type: "dynamodb_table", Name: "orders", DynamoMode: "provisioned", DynamoRCU: 30, DynamoWCU: 30}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleDynamoProvisionedHighCapacity(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.Fix == nil || !rec.Fix.NeedsReview {
			t.Fatalf("Fix = %+v, want non-nil with NeedsReview=true (compares against an assumed-low-capacity baseline, not real on-demand pricing — a busy table can cost more on-demand)", rec.Fix)
		}
		if rec.Fix.Flags["dynamo-mode"] != "on-demand" {
			t.Errorf("Fix.Flags[dynamo-mode] = %q, want on-demand", rec.Fix.Flags["dynamo-mode"])
		}
	})
}

// TestRuleFixNotRepresentableRulesStayNil covers recommendations this
// project's what-if model genuinely can't express as a single change — a
// purchase decision, a resource-type swap, or a field with no what-if flag
// at all. These must keep Fix nil, exactly as before Fix existed.
func TestRuleFixNotRepresentableRulesStayNil(t *testing.T) {
	catalog := testCatalog(t)

	t.Run("ruleReservedCapacityCandidate", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "steady", InstanceType: "m5.xlarge"}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleReservedCapacityCandidate(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.Fix != nil {
			t.Errorf("expected nil Fix for a Reserved Instance purchase decision, got %+v", rec.Fix)
		}
	})

	t.Run("ruleEC2FleetWithoutASG", func(t *testing.T) {
		r := model.Resource{Type: "ec2", Name: "worker", InstanceType: "t3.medium", Count: 5}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleEC2FleetWithoutASG(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.Fix != nil {
			t.Errorf("expected nil Fix for an elasticity nudge, got %+v", rec.Fix)
		}
	})

	t.Run("ruleNATGatewayLowTraffic", func(t *testing.T) {
		r := model.Resource{Type: "nat_gateway", Name: "nat", NATDataGB: 5}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleNATGatewayLowTraffic(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.Fix != nil {
			t.Errorf("expected nil Fix for a resource-type swap, got %+v", rec.Fix)
		}
	})

	// TestRuleNATGatewayLowTrafficSavingsRespectsHoursPerMonth is a
	// regression test for a bug where the savings figure was always scaled
	// by the flat cost.HoursPerMonth constant instead of monthlyHours(r),
	// so a NAT Gateway with a real HoursPerMonth override (e.g. a dev
	// environment scheduled off nights/weekends) could show a claimed
	// savings figure bigger than the resource's own total monthly cost --
	// a mathematically impossible, immediately-suspicious number.
	t.Run("ruleNATGatewayLowTraffic savings never exceeds the resource's own monthly cost under an HoursPerMonth override", func(t *testing.T) {
		r := model.Resource{Type: "nat_gateway", Name: "nat", NATDataGB: 5, HoursPerMonth: 200}
		rm := resourceMonthly{Resource: r, Monthly: monthlyCost(r, catalog)}
		rec := ruleNATGatewayLowTraffic(rm, catalog)
		if rec == nil {
			t.Fatal("expected a recommendation, got nil")
		}
		if rec.EstimatedSavings > rm.Monthly {
			t.Errorf("EstimatedSavings = %v, want <= the resource's own Monthly cost %v (a NAT Gateway can't save more than it costs)", rec.EstimatedSavings, rm.Monthly)
		}
	})

	// ruleOldGenerationInstance's own old-gen-ElastiCache case can't be
	// exercised at the rule level: ElastiCache is priced from a flat
	// representative rate (see ruleGravitonMigration's doc comment), so an
	// instance-family swap there always reprices to the same monthly cost —
	// the rule returns nil (savings <= 0) before Fix construction is ever
	// reached, the same as it would for any other zero-savings resource.
	// singleFlagFix's own type-rejection path (an "instance-class"-shaped
	// flag that doesn't list a given type) is covered directly by
	// TestSingleFlagFix above.
}

// The fix's flag must be one the what-if engine accepts for the type.
func TestInstanceFlagFor(t *testing.T) {
	for typ, want := range map[string]string{
		"ec2":                      "instance-type",
		"opensearch_domain":        "instance-type",
		"redshift":                 "instance-type",
		"dax_cluster":              "instance-type",
		"rds":                      "instance-class",
		"elasticache_cluster":      "instance-class",
		"memorydb_cluster":         "instance-class",
		"dms_replication_instance": "instance-class",
	} {
		if got := instanceFlagFor(typ); got != want {
			t.Errorf("instanceFlagFor(%s) = %s, want %s", typ, got, want)
		}
		if singleFlagFix(model.Resource{Name: "x", Type: typ}, want, "v") == nil {
			t.Errorf("singleFlagFix(%s, %s) = nil, want a fix the what-if engine accepts", typ, want)
		}
	}
	if fix := singleFlagFix(model.Resource{Name: "x", Type: "lambda_function"}, instanceFlagFor("lambda_function"), "v"); fix != nil {
		t.Errorf("lambda_function: fix = %+v, want nil", fix)
	}
}
