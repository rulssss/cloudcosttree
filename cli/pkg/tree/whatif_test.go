package tree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// testPricesPath points at the repo's real bundled catalog, mirroring
// pkg/finops/rules_test.go's testCatalog(t) pattern — RunWhatIf tests
// exercise the same pricing math production runs use.
func testPricesPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "data", "prices.json")
}

func testWhatIfCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	catalog, err := cost.LoadPriceCatalogForRegion(testPricesPath(t), "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return catalog
}

// ---- ValidateWhatIfFlagsSyntax ----

func TestValidateWhatIfFlagsSyntax(t *testing.T) {
	cases := []struct {
		name    string
		flags   map[string]string
		target  string
		wantErr bool
	}{
		{"required-target flag missing target", map[string]string{"iops": "3000"}, "", true},
		{"required-target flag with target is fine", map[string]string{"iops": "3000"}, "db", false},
		{"region conflicts with target", map[string]string{"region": "us-west-2"}, "web", true},
		{"region alone is fine", map[string]string{"region": "us-west-2"}, "", false},
		{"malformed numeric operand", map[string]string{"iops": "not-a-number"}, "db", true},
		{"valid absolute numeric operand", map[string]string{"iops": "3000"}, "db", false},
		{"valid positive relative operand", map[string]string{"iops": "+500"}, "db", false},
		{"valid negative relative operand", map[string]string{"iops": "-500"}, "db", false},
		{"malformed size value", map[string]string{"data-out": "not-a-size"}, "", true},
		{"valid size value with gb suffix", map[string]string{"data-out": "100gb"}, "", false},
		{"valid size value with tb suffix", map[string]string{"data-out": "2tb"}, "", false},
		{"invalid enum value", map[string]string{"volume-type": "bogus", "root-volume-size": "1"}, "web", true},
		{"valid enum value", map[string]string{"volume-type": "gp3"}, "web", false},
		{"invalid os value", map[string]string{"os": "bogus"}, "", true},
		{"valid os value", map[string]string{"os": "windows"}, "", false},
		{"empty instance-type value", map[string]string{"instance-type": "  "}, "", true},
		{"empty region value", map[string]string{"region": "  "}, "", true},
		{"unknown flag key never errors on value syntax", map[string]string{"totally-unknown-flag": "whatever"}, "", false},
		{"multi-az and no-multi-az together is rejected", map[string]string{"multi-az": "true", "no-multi-az": "true"}, "db", true},
		{"multi-az alone is fine", map[string]string{"multi-az": "true"}, "db", false},
		{"no-multi-az alone is fine", map[string]string{"no-multi-az": "true"}, "db", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateWhatIfFlagsSyntax(tc.flags, tc.target)
			if tc.wantErr && err == nil {
				t.Error("expected an error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}

// ---- parseNumericOperand / parseSizeGBOrTB / validateEnum / parseTargetIndex ----

func TestParseNumericOperand(t *testing.T) {
	cases := []struct {
		raw     string
		wantErr bool
		mode    numericMode
		value   float64
	}{
		{"3000", false, numericSet, 3000},
		{"+500", false, numericAdd, 500},
		{"-500", false, numericSub, 500},
		{"", true, 0, 0},
		{"abc", true, 0, 0},
		{"-", true, 0, 0},
		{"-1", false, numericSub, 1}, // leading "-" is the subtract-mode marker, not part of the number
		{"--5", true, 0, 0},          // numPart "-5" parses to a negative value, rejected
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			op, err := parseNumericOperand(tc.raw, "iops")
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error for %q", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if op.mode != tc.mode || op.value != tc.value {
				t.Errorf("parseNumericOperand(%q) = %+v, want mode=%v value=%v", tc.raw, op, tc.mode, tc.value)
			}
		})
	}
}

func TestNumericOperandApplyTo(t *testing.T) {
	cases := []struct {
		name    string
		op      numericOperand
		current float64
		want    float64
	}{
		{"set", numericOperand{mode: numericSet, value: 3000}, 1000, 3000},
		{"add", numericOperand{mode: numericAdd, value: 500}, 1000, 1500},
		{"sub", numericOperand{mode: numericSub, value: 500}, 1000, 500},
		{"sub below zero clamps to zero", numericOperand{mode: numericSub, value: 5000}, 1000, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.op.applyTo(tc.current); got != tc.want {
				t.Errorf("applyTo(%v) = %v, want %v", tc.current, got, tc.want)
			}
		})
	}
}

func TestParseSizeGBOrTB(t *testing.T) {
	cases := []struct {
		raw     string
		wantErr bool
		want    float64
	}{
		{"100", false, 100},
		{"100gb", false, 100},
		{"2tb", false, 2048},
		{"", true, 0},
		{"abc", true, 0},
		{"-5", true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := parseSizeGBOrTB(tc.raw, "data-out")
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error for %q", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("parseSizeGBOrTB(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestValidateEnum(t *testing.T) {
	if _, err := validateEnum("GP3", "volume-type", "gp2", "gp3"); err != nil {
		t.Errorf("expected case-insensitive match to succeed, got %v", err)
	}
	if _, err := validateEnum("bogus", "volume-type", "gp2", "gp3"); err == nil {
		t.Error("expected an error for a value outside the allowed set")
	}
}

func TestParseTargetIndex(t *testing.T) {
	cases := []struct {
		target    string
		wantBase  string
		wantIndex int
		wantHas   bool
	}{
		{"app", "app", 0, false},
		{"app#1", "app", 1, true},
		{"app#3", "app", 3, true},
		{"app#0", "app#0", 0, false},     // index must be >= 1
		{"app#abc", "app#abc", 0, false}, // non-numeric suffix isn't an index
		{"app#", "app#", 0, false},       // trailing # with nothing after it
	}
	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			base, index, hasIndex := parseTargetIndex(tc.target)
			if base != tc.wantBase || index != tc.wantIndex || hasIndex != tc.wantHas {
				t.Errorf("parseTargetIndex(%q) = (%q, %d, %v), want (%q, %d, %v)", tc.target, base, index, hasIndex, tc.wantBase, tc.wantIndex, tc.wantHas)
			}
		})
	}
}

// ---- checkFlagCompatibility ----

func TestCheckFlagCompatibility(t *testing.T) {
	if err := checkFlagCompatibility("iops", "ebs"); err != nil {
		t.Errorf("expected iops on ebs to be compatible, got %v", err)
	}
	if err := checkFlagCompatibility("iops", "elb"); err == nil {
		t.Error("expected an error for iops on an incompatible resource type (elb)")
	}
	if err := checkFlagCompatibility("some-flag-with-no-compat-entry", "anything"); err != nil {
		t.Errorf("expected no error for a flag with no flagCompatibleTypes entry, got %v", err)
	}
}

// ---- cloneInfrastructure ----

func TestCloneInfrastructureIsIndependentOfOriginal(t *testing.T) {
	original := model.Infrastructure{
		Resources: []model.Resource{
			{Name: "web", Type: "ec2", InstanceType: "t3.medium", Children: []model.Resource{
				{Name: "root", Type: "ebs", SizeGB: 50},
			}},
		},
	}

	clone := cloneInfrastructure(original)
	clone.Resources[0].InstanceType = "m5.xlarge"
	clone.Resources[0].Children[0].SizeGB = 999

	if original.Resources[0].InstanceType != "t3.medium" {
		t.Errorf("mutating the clone changed the original's InstanceType: %q", original.Resources[0].InstanceType)
	}
	if original.Resources[0].Children[0].SizeGB != 50 {
		t.Errorf("mutating the clone changed the original's nested child SizeGB: %d", original.Resources[0].Children[0].SizeGB)
	}
}

// ---- RunWhatIf end-to-end ----

func TestRunWhatIfNoFlagsErrors(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}}}
	if _, err := RunWhatIf(infra, map[string]string{}, "", testPricesPath(t), ""); err == nil {
		t.Error("expected an error when no flags are given")
	}
}

func TestRunWhatIfInstanceTypeChangeExplicitTarget(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}

	before, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "t3.medium"})
	if err != nil {
		t.Fatalf("HourlyRate(before): %v", err)
	}
	after, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.xlarge"})
	if err != nil {
		t.Fatalf("HourlyRate(after): %v", err)
	}
	wantDelta := (after - before) * cost.HoursPerMonth

	report, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if diff := report.DeltaTotal - wantDelta; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %v, want ~%v", report.DeltaTotal, wantDelta)
	}
	if len(report.Changes) != 1 || report.Changes[0].Target != "web" {
		t.Errorf("Changes = %+v, want one change targeting %q", report.Changes, "web")
	}
	// The original infra passed in must be untouched.
	if infra.Resources[0].InstanceType != "t3.medium" {
		t.Errorf("RunWhatIf mutated its input: InstanceType = %q", infra.Resources[0].InstanceType)
	}
	if report.SimulatedInfra.Resources[0].InstanceType != "m5.xlarge" {
		t.Errorf("SimulatedInfra InstanceType = %q, want %q", report.SimulatedInfra.Resources[0].InstanceType, "m5.xlarge")
	}
}

func TestRunWhatIfInstanceClassElastiCacheRecomposesEngine(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "sessions", Type: "elasticache_cluster", InstanceType: "cache.r5.large_redis"}},
	}

	before, err := catalog.HourlyRate(model.Resource{Type: "elasticache_cluster", InstanceType: "cache.r5.large_redis"})
	if err != nil {
		t.Fatalf("HourlyRate(before): %v", err)
	}
	after, err := catalog.HourlyRate(model.Resource{Type: "elasticache_cluster", InstanceType: "cache.r6g.large_redis"})
	if err != nil {
		t.Fatalf("HourlyRate(after): %v", err)
	}
	wantDelta := (after - before) * cost.HoursPerMonth

	// The flag value is the BARE node type — RunWhatIf must re-attach the
	// "_redis" engine suffix so the composed key still prices.
	report, err := RunWhatIf(infra, map[string]string{"instance-class": "cache.r6g.large"}, "sessions", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if diff := report.DeltaTotal - wantDelta; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %v, want ~%v", report.DeltaTotal, wantDelta)
	}
	if got := report.SimulatedInfra.Resources[0].InstanceType; got != "cache.r6g.large_redis" {
		t.Errorf("SimulatedInfra InstanceType = %q, want the recomposed %q", got, "cache.r6g.large_redis")
	}
}

func TestRunWhatIfDesiredCapacityZeroPricesAsZeroNotAutoScalingMax(t *testing.T) {
	// Regression: --desired-capacity 0 (or --count 0) only set Count=0
	// without also setting DesiredZero, so cost.PriceCatalog.resourceCount
	// fell through to AutoScalingMax and priced the "scaled to zero" fleet
	// as if it were running at max_size instead of the real $0 — see
	// model.Resource.DesiredZero's doc comment for the same bug the parser
	// already guards against on the initial-parse path.
	catalog := testWhatIfCatalog(t)
	hourly, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "t3.medium"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}

	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{{
			Name: "asg", Type: "ec2", InstanceType: "t3.medium",
			Count: 5, AutoScalingMin: 2, AutoScalingMax: 10,
		}},
	}

	report, err := RunWhatIf(infra, map[string]string{"desired-capacity": "0"}, "asg", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}

	wantNewTotal := 0.0
	if diff := report.NewTotal - wantNewTotal; diff > 0.01 || diff < -0.01 {
		t.Errorf("NewTotal after --desired-capacity 0 = %v, want %v (scaled to zero must price at $0, not AutoScalingMax=10 * %v/hr)", report.NewTotal, wantNewTotal, hourly)
	}
	if !report.SimulatedInfra.Resources[0].DesiredZero {
		t.Error("SimulatedInfra Resources[0].DesiredZero = false, want true after --desired-capacity 0")
	}
}

func TestRunWhatIfAppliesPriceOverrides(t *testing.T) {
	// Regression: --price-overrides silently vanished the moment a what-if
	// change was simulated. RunWhatIf/RunWhatIfScenario built their own
	// fresh catalog internally (whatIfPricer.estimate)
	// without ever applying the override the base `analyze` command already
	// applied — so a -t/--target, --scenario, or --optimize run reported
	// list-price numbers instead of the user's real negotiated rate, with no
	// warning that the flag was being ignored.
	overridesPath := filepath.Join(t.TempDir(), "overrides.yaml")
	overridesYAML := "version: \"1.0\"\noverrides:\n  - service: ec2\n    discount_percent: 50\n"
	if err := os.WriteFile(overridesPath, []byte(overridesYAML), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}

	withoutOverrides, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf (no overrides): %v", err)
	}
	withOverrides, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "web", testPricesPath(t), overridesPath)
	if err != nil {
		t.Fatalf("RunWhatIf (with overrides): %v", err)
	}

	wantNewTotal := withoutOverrides.NewTotal / 2
	if diff := withOverrides.NewTotal - wantNewTotal; diff > 0.01 || diff < -0.01 {
		t.Errorf("NewTotal with a 50%% EC2 override = %v, want ~%v (half of undiscounted %v) — --price-overrides isn't reaching the what-if catalog", withOverrides.NewTotal, wantNewTotal, withoutOverrides.NewTotal)
	}
}

func TestRunWhatIfInstanceTypeNoTargetAppliesToAllEC2(t *testing.T) {
	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{Name: "web1", Type: "ec2", InstanceType: "t3.medium"},
			{Name: "web2", Type: "ec2", InstanceType: "t3.medium"},
			{Name: "db", Type: "rds", InstanceType: "db.t3.medium"},
		},
	}

	report, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if report.Changes[0].Target != "all_ec2" || !report.Changes[0].Global {
		t.Errorf("Changes[0] = %+v, want Target=all_ec2 Global=true (2 ec2 resources matched)", report.Changes[0])
	}
	for _, r := range report.SimulatedInfra.Resources {
		if r.Type == "ec2" && r.InstanceType != "m5.xlarge" {
			t.Errorf("resource %q InstanceType = %q, want m5.xlarge applied to every ec2 resource", r.Name, r.InstanceType)
		}
		if r.Type == "rds" && r.InstanceType != "db.t3.medium" {
			t.Errorf("rds resource InstanceType changed unexpectedly: %q", r.InstanceType)
		}
	}
}

func TestRunWhatIfRDSMultiAZ(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "db", Type: "rds", InstanceType: "db.t3.medium", MultiAZ: false}},
	}

	before, _ := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.medium", MultiAZ: false})
	after, _ := catalog.HourlyRate(model.Resource{Type: "rds", InstanceType: "db.t3.medium", MultiAZ: true})
	wantDelta := (after - before) * cost.HoursPerMonth

	report, err := RunWhatIf(infra, map[string]string{"multi-az": "true"}, "db", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if diff := report.DeltaTotal - wantDelta; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %v, want ~%v", report.DeltaTotal, wantDelta)
	}
	if !report.SimulatedInfra.Resources[0].MultiAZ {
		t.Error("expected MultiAZ = true in the simulated infra")
	}
}

func TestRunWhatIfLambdaArchitecture(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "fn", Type: "lambda_function", LambdaMemoryMB: 1024}},
	}

	report, err := RunWhatIf(infra, map[string]string{"lambda-architecture": "arm64"}, "fn", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if got := report.SimulatedInfra.Resources[0].LambdaArchitecture; got != "arm64" {
		t.Errorf("LambdaArchitecture = %q, want arm64", got)
	}

	if _, err := RunWhatIf(infra, map[string]string{"lambda-architecture": "risc-v"}, "fn", testPricesPath(t), ""); err == nil {
		t.Error("expected an error for an invalid --lambda-architecture value")
	}

	if _, err := RunWhatIf(infra, map[string]string{"lambda-architecture": "arm64"}, "", testPricesPath(t), ""); err == nil {
		t.Error("expected an error when --lambda-architecture is used without --target")
	}
}

func TestRunWhatIfDynamoRCUWCU(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "table", Type: "dynamodb_table", DynamoMode: "provisioned", DynamoRCU: 5, DynamoWCU: 5}},
	}

	report, err := RunWhatIf(infra, map[string]string{"dynamo-rcu": "+20", "dynamo-wcu": "10"}, "table", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	got := report.SimulatedInfra.Resources[0]
	if got.DynamoRCU != 25 {
		t.Errorf("DynamoRCU = %d, want 25 (5 + 20)", got.DynamoRCU)
	}
	if got.DynamoWCU != 10 {
		t.Errorf("DynamoWCU = %d, want 10 (absolute set)", got.DynamoWCU)
	}
	if len(report.Changes) != 2 {
		t.Errorf("len(Changes) = %d, want 2", len(report.Changes))
	}
}

func TestRunWhatIfFlagIncompatibleWithTargetType(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "lb", Type: "elb"}},
	}
	_, err := RunWhatIf(infra, map[string]string{"iops": "3000"}, "lb", testPricesPath(t), "")
	if err == nil {
		t.Error("expected an error: --iops doesn't apply to elb")
	}
}

func TestRunWhatIfTargetNotFound(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}}}
	_, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "nonexistent", testPricesPath(t), "")
	if err == nil {
		t.Error("expected an error for a --target that doesn't exist")
	}
}

func TestRunWhatIfAmbiguousTargetRequiresIndex(t *testing.T) {
	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{Name: "app", Type: "ec2", InstanceType: "t3.medium"},
			{Name: "app", Type: "ec2", InstanceType: "t3.large"},
		},
	}

	_, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "app", testPricesPath(t), "")
	if err == nil {
		t.Fatal("expected an ambiguous-target error for two resources named \"app\"")
	}

	report, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "app#2", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf with app#2: %v", err)
	}
	if report.SimulatedInfra.Resources[0].InstanceType != "t3.medium" {
		t.Error("app#2 should only have changed the second match, not the first")
	}
	if report.SimulatedInfra.Resources[1].InstanceType != "m5.xlarge" {
		t.Error("app#2 should have changed the second match's instance type")
	}
}

func TestRunWhatIfRequiredTargetFlagWithoutTargetErrors(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "vol", Type: "ebs", SizeGB: 100}},
	}
	_, err := RunWhatIf(infra, map[string]string{"iops": "3000"}, "", testPricesPath(t), "")
	if err == nil {
		t.Error("expected an error: --iops requires --target")
	}
}

func TestRunWhatIfNoApplicableFlagsErrors(t *testing.T) {
	// dynamo-rcu only applies to dynamodb_table; there is none here, and
	// with no --target the no-target fallback (selectResource) simply
	// finds nothing to apply it to.
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}
	_, err := RunWhatIf(infra, map[string]string{"dynamo-rcu": "10"}, "", testPricesPath(t), "")
	if err == nil {
		t.Error("expected an error when none of the given flags were applicable")
	}
}

// ---- selectResource / applyToAll ----

func TestSelectResourceDeepestVsShallowest(t *testing.T) {
	resources := []model.Resource{
		{Name: "parent", Type: "ec2", Children: []model.Resource{
			{Name: "child", Type: "ebs"},
		}},
		{Name: "shallow", Type: "ebs"},
	}
	match := func(r model.Resource) bool { return r.Type == "ebs" }

	deepest := selectResource(resources, true, match)
	if deepest == nil || deepest.Name != "child" {
		t.Errorf("deepest match = %+v, want %q", deepest, "child")
	}

	shallowest := selectResource(resources, false, match)
	if shallowest == nil || shallowest.Name != "shallow" {
		t.Errorf("shallowest match = %+v, want %q", shallowest, "shallow")
	}
}

func TestApplyToAllCountsAndAppliesToEveryMatch(t *testing.T) {
	resources := []model.Resource{
		{Name: "a", Type: "ec2"},
		{Name: "b", Type: "rds"},
		{Name: "c", Type: "ec2", Children: []model.Resource{{Name: "d", Type: "ec2"}}},
	}
	count := applyToAll(&resources, func(r *model.Resource) bool {
		if r.Type != "ec2" {
			return false
		}
		r.InstanceType = "m5.xlarge"
		return true
	})
	if count != 3 {
		t.Errorf("count = %d, want 3 (a, c, and nested d)", count)
	}
	if resources[1].InstanceType != "" {
		t.Error("applyToAll changed a non-matching (rds) resource")
	}
}

// ---- targetName / flattenWhatIfMonthly / buildDeltaByKey ----

func TestTargetNameFallsBackToType(t *testing.T) {
	if got := targetName(model.Resource{Name: "web", Type: "ec2"}); got != "web" {
		t.Errorf("targetName = %q, want %q", got, "web")
	}
	if got := targetName(model.Resource{Type: "ec2"}); got != "ec2" {
		t.Errorf("targetName with no Name = %q, want %q (falls back to Type)", got, "ec2")
	}
}

func TestBuildDeltaByKeyComputesPerResourceDelta(t *testing.T) {
	oldRoot := whatIfNode{
		Children: []whatIfNode{{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30}},
	}
	newRoot := whatIfNode{
		Children: []whatIfNode{{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 140}},
	}

	deltas := buildDeltaByKey(oldRoot, newRoot)
	found := false
	for _, delta := range deltas {
		if diff := delta - 110; diff < 0.01 && diff > -0.01 {
			found = true
		}
	}
	if !found {
		t.Errorf("deltas = %v, want one entry with delta ~110 (140-30)", deltas)
	}
}

// ---- inferRegion ----

func TestInferRegionPrefersInfraLevelRegion(t *testing.T) {
	infra := model.Infrastructure{Region: "eu-west-1", Resources: []model.Resource{{Region: "us-east-1"}}}
	if got := inferRegion(infra); got != "eu-west-1" {
		t.Errorf("inferRegion = %q, want %q", got, "eu-west-1")
	}
}

func TestInferRegionFallsBackToResourceRegion(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{{}, {Region: "us-west-2"}}}
	if got := inferRegion(infra); got != "us-west-2" {
		t.Errorf("inferRegion = %q, want %q (fell back to a resource's own region)", got, "us-west-2")
	}
}

func TestInferRegionEmptyWhenNoneDeclared(t *testing.T) {
	if got := inferRegion(model.Infrastructure{Resources: []model.Resource{{}}}); got != "" {
		t.Errorf("inferRegion = %q, want empty", got)
	}
}

// ---- formatSignedCurrency / formatSignedPercent ----

func TestFormatSignedCurrency(t *testing.T) {
	if got := formatSignedCurrency(12.5); got != "+$12.50" {
		t.Errorf("formatSignedCurrency(12.5) = %q, want %q", got, "+$12.50")
	}
	if got := formatSignedCurrency(-12.5); got != "-$12.50" {
		t.Errorf("formatSignedCurrency(-12.5) = %q, want %q", got, "-$12.50")
	}
}

// ---- RunWhatIfScenario ----

func TestRunWhatIfScenarioAppliesEachTargetInOrder(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{Name: "web", Type: "ec2", InstanceType: "t3.medium"},
			{Name: "data", Type: "ebs", VolumeType: "gp2", SizeGB: 100},
		},
	}

	webBefore, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "t3.medium"})
	if err != nil {
		t.Fatalf("HourlyRate(webBefore): %v", err)
	}
	webAfter, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.xlarge"})
	if err != nil {
		t.Fatalf("HourlyRate(webAfter): %v", err)
	}
	dataBefore, err := catalog.HourlyRate(model.Resource{Type: "ebs", VolumeType: "gp2", SizeGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate(dataBefore): %v", err)
	}
	dataAfter, err := catalog.HourlyRate(model.Resource{Type: "ebs", VolumeType: "gp3", SizeGB: 100})
	if err != nil {
		t.Fatalf("HourlyRate(dataAfter): %v", err)
	}
	wantDelta := ((webAfter - webBefore) + (dataAfter - dataBefore)) * cost.HoursPerMonth

	scenario := []TargetChange{
		{Target: "web", Flags: map[string]string{"instance-type": "m5.xlarge"}},
		{Target: "data", Flags: map[string]string{"volume-type": "gp3"}},
	}
	report, err := RunWhatIfScenario(infra, scenario, testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIfScenario: %v", err)
	}

	if diff := report.DeltaTotal - wantDelta; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %v, want ~%v", report.DeltaTotal, wantDelta)
	}
	if len(report.Changes) != 2 {
		t.Fatalf("len(Changes) = %d, want 2 (one per target)", len(report.Changes))
	}
	if report.Changes[0].Target != "web" || report.Changes[1].Target != "data" {
		t.Errorf("Changes targets = [%q, %q], want [web, data] in scenario order", report.Changes[0].Target, report.Changes[1].Target)
	}

	// The original infra passed in must be untouched, same guarantee
	// RunWhatIf gives.
	if infra.Resources[0].InstanceType != "t3.medium" || infra.Resources[1].VolumeType != "gp2" {
		t.Errorf("RunWhatIfScenario mutated its input: %+v", infra.Resources)
	}
}

func TestRunWhatIfScenarioSingleEntryMatchesRunWhatIf(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}
	flags := map[string]string{"instance-type": "m5.xlarge"}

	single, err := RunWhatIf(infra, flags, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	scenario, err := RunWhatIfScenario(infra, []TargetChange{{Target: "web", Flags: flags}}, testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIfScenario: %v", err)
	}

	if diff := single.DeltaTotal - scenario.DeltaTotal; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal mismatch: RunWhatIf=%v RunWhatIfScenario=%v", single.DeltaTotal, scenario.DeltaTotal)
	}
	if len(single.Changes) != len(scenario.Changes) {
		t.Errorf("len(Changes) mismatch: RunWhatIf=%d RunWhatIfScenario=%d", len(single.Changes), len(scenario.Changes))
	}
}

func TestRunWhatIfScenarioEmptyErrors(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}}}
	if _, err := RunWhatIfScenario(infra, nil, testPricesPath(t), ""); err == nil {
		t.Error("expected an error for an empty scenario, got nil")
	}
}

func TestRunWhatIfScenarioUnknownTargetErrors(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}}}
	scenario := []TargetChange{{Target: "does-not-exist", Flags: map[string]string{"instance-type": "m5.xlarge"}}}
	_, err := RunWhatIfScenario(infra, scenario, testPricesPath(t), "")
	if err == nil {
		t.Fatal("expected an error for a scenario entry targeting an unknown resource, got nil")
	}
	if !strings.Contains(err.Error(), "does-not-exist") {
		t.Errorf("error = %v, want it to name the unresolved target", err)
	}
}

func TestRunWhatIfScenarioAddsNewResource(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}

	newHourly, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.large", Region: "us-east-1"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	wantDelta := newHourly * cost.HoursPerMonth

	scenario := []TargetChange{
		{Add: &model.Resource{Type: "ec2", Name: "read-replica", InstanceType: "m5.large"}},
	}
	report, err := RunWhatIfScenario(infra, scenario, testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIfScenario: %v", err)
	}

	if diff := report.DeltaTotal - wantDelta; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %v, want ~%v", report.DeltaTotal, wantDelta)
	}
	if len(report.Changes) != 1 || report.Changes[0].Flag != "add" || report.Changes[0].Target != "read-replica" {
		t.Fatalf("Changes = %+v, want one add change targeting read-replica", report.Changes)
	}

	found := false
	for _, r := range report.SimulatedInfra.Resources {
		if r.Name == "read-replica" {
			found = true
			if r.Region != "us-east-1" {
				t.Errorf("read-replica.Region = %q, want us-east-1 (backfilled from infra)", r.Region)
			}
		}
	}
	if !found {
		t.Fatal("read-replica not present in SimulatedInfra.Resources")
	}

	// The original infra passed in must be untouched.
	if len(infra.Resources) != 1 {
		t.Errorf("RunWhatIfScenario mutated its input: %+v", infra.Resources)
	}
}

func TestRunWhatIfScenarioAddRequiresTypeAndName(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}}}

	if _, err := RunWhatIfScenario(infra, []TargetChange{{Add: &model.Resource{Name: "no-type"}}}, testPricesPath(t), ""); err == nil {
		t.Error("expected an error for add: with no type, got nil")
	}
	if _, err := RunWhatIfScenario(infra, []TargetChange{{Add: &model.Resource{Type: "ec2"}}}, testPricesPath(t), ""); err == nil {
		t.Error("expected an error for add: with no name, got nil")
	}
}

func TestRunWhatIfScenarioRemovesResource(t *testing.T) {
	catalog := testWhatIfCatalog(t)
	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{Name: "web", Type: "ec2", InstanceType: "t3.medium"},
			{Name: "old-server", Type: "ec2", InstanceType: "m5.xlarge"},
		},
	}

	removedHourly, err := catalog.HourlyRate(model.Resource{Type: "ec2", InstanceType: "m5.xlarge", Region: "us-east-1"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	wantDelta := -removedHourly * cost.HoursPerMonth

	scenario := []TargetChange{{Target: "old-server", Remove: true}}
	report, err := RunWhatIfScenario(infra, scenario, testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIfScenario: %v", err)
	}

	if diff := report.DeltaTotal - wantDelta; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %v, want ~%v", report.DeltaTotal, wantDelta)
	}
	if len(report.Changes) != 1 || report.Changes[0].Flag != "remove" || report.Changes[0].Target != "old-server" {
		t.Fatalf("Changes = %+v, want one remove change targeting old-server", report.Changes)
	}
	for _, r := range report.SimulatedInfra.Resources {
		if r.Name == "old-server" {
			t.Fatal("old-server still present in SimulatedInfra.Resources after remove")
		}
	}

	// The original infra passed in must be untouched.
	if len(infra.Resources) != 2 {
		t.Errorf("RunWhatIfScenario mutated its input: %+v", infra.Resources)
	}
}

func TestRunWhatIfScenarioRemoveUnknownTargetErrors(t *testing.T) {
	infra := model.Infrastructure{Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}}}
	scenario := []TargetChange{{Target: "does-not-exist", Remove: true}}
	if _, err := RunWhatIfScenario(infra, scenario, testPricesPath(t), ""); err == nil {
		t.Error("expected an error removing an unknown target, got nil")
	}
}

// TestRunWhatIfScenarioRemovesNestedResource confirms remove: reaches a
// resource nested under a module's Children, not just the top-level slice —
// real Terraform input commonly nests resources this way (see
// buildResourceTree in pkg/parser/parser.go).
func TestRunWhatIfScenarioRemovesNestedResource(t *testing.T) {
	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{
				Name: "vpc-module", Type: "vpc",
				Children: []model.Resource{
					{Name: "nested-nat", Type: "nat_gateway"},
				},
			},
		},
	}
	scenario := []TargetChange{{Target: "nested-nat", Remove: true}}
	report, err := RunWhatIfScenario(infra, scenario, testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIfScenario: %v", err)
	}
	if len(report.SimulatedInfra.Resources[0].Children) != 0 {
		t.Errorf("nested-nat still present under vpc-module.Children: %+v", report.SimulatedInfra.Resources[0].Children)
	}
}

// --ecs-vcpu/--ecs-memory set a Fargate task's real size. A service still at
// the assumed smallest size starts from it, the price follows the catalog's
// own Fargate rates, and the result is no longer an assumption.
func TestRunWhatIfECSTaskSize(t *testing.T) {
	infra := model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{Name: "api", Type: "ecs_service", Count: 4},
			{Name: "workers", Type: "ecs_service", Count: 2, ECSEC2LaunchType: true},
			{Name: "fn", Type: "lambda_function", LambdaMemoryMB: 1024},
		},
	}
	catalog := testWhatIfCatalog(t)

	report, err := RunWhatIf(infra, map[string]string{"ecs-vcpu": "1", "ecs-memory": "2"}, "api", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	got := report.SimulatedInfra.Resources[0]
	if got.PodVCPU != 1 || got.PodMemoryGB != 2 {
		t.Fatalf("simulated size = %v vCPU / %v GB, want 1 / 2", got.PodVCPU, got.PodMemoryGB)
	}
	before, err := catalog.HourlyRate(infra.Resources[0])
	if err != nil {
		t.Fatal(err)
	}
	after, err := catalog.HourlyRate(got)
	if err != nil {
		t.Fatal(err)
	}
	wantDelta := (after - before) * cost.HoursPerMonth // HourlyRate already covers Count (4 tasks)
	if wantDelta <= 0 {
		t.Fatalf("1 vCPU / 2 GB must cost more than the smallest task (delta %v)", wantDelta)
	}
	if diff := report.DeltaTotal - wantDelta; diff > 0.01 || diff < -0.01 {
		t.Errorf("DeltaTotal = %v, want %v (catalog Fargate rates)", report.DeltaTotal, wantDelta)
	}

	// Relative: "+1" on the assumed 0.25 vCPU is 1.25 vCPU; memory stays 0.5.
	rel, err := RunWhatIf(infra, map[string]string{"ecs-vcpu": "+1"}, "api", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf +1: %v", err)
	}
	if r := rel.SimulatedInfra.Resources[0]; r.PodVCPU != 1.25 || r.PodMemoryGB != 0.5 {
		t.Errorf("+1 from the assumed size = %v / %v, want 1.25 / 0.5", r.PodVCPU, r.PodMemoryGB)
	}

	for name, tc := range map[string]struct {
		flags  map[string]string
		target string
	}{
		"EC2 launch type": {map[string]string{"ecs-vcpu": "2"}, "workers"},
		"wrong type":      {map[string]string{"ecs-memory": "2"}, "fn"},
		"zero":            {map[string]string{"ecs-vcpu": "0"}, "api"},
		"no target":       {map[string]string{"ecs-vcpu": "1"}, ""},
	} {
		if _, err := RunWhatIf(infra, tc.flags, tc.target, testPricesPath(t), ""); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// A task definition with cpu but no memory takes --ecs-vcpu: memory starts
// from the assumed 0.5 GB on its own.
func TestRunWhatIfECSTaskSizeCPUOnly(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "td", Type: "ecs_task_definition", PodVCPU: 1}},
	}
	report, err := RunWhatIf(infra, map[string]string{"ecs-vcpu": "2"}, "td", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if r := report.SimulatedInfra.Resources[0]; r.PodVCPU != 2 || r.PodMemoryGB != 0.5 {
		t.Errorf("simulated = %v / %v, want 2 / 0.5", r.PodVCPU, r.PodMemoryGB)
	}
}

// A signed value changes the current one on these flags too; hours that
// aren't declared start from always on.
func TestSignedSizesAndHours(t *testing.T) {
	for _, tc := range []struct {
		flag, raw string
		start     model.Resource
		want      float64
		wantErr   bool
	}{
		{"data-out", "+100", model.Resource{DataOutGB: 500}, 600, false},
		{"data-out", "-1TB", model.Resource{DataOutGB: 2048}, 1024, false},
		{"data-out", "100", model.Resource{DataOutGB: 500}, 100, false},
		{"data-in", "-600", model.Resource{DataInGB: 500}, 0, false},
		{"hours-per-month", "-200", model.Resource{}, 530, false},
		{"hours-per-month", "-100", model.Resource{HoursPerMonth: 300}, 200, false},
		{"hours-per-month", "173", model.Resource{}, 173, false},
		{"hours-per-month", "-800", model.Resource{}, 0, true},
		{"hours-per-month", "+100", model.Resource{}, 0, true},
		{"hours-per-month", "+100", model.Resource{HoursPerMonth: 300}, 400, false},
		{"data-out", "+-5", model.Resource{}, 0, true},
	} {
		r := tc.start
		r.Type, r.Name, r.InstanceType = "ec2", "web", "m5.large"
		infra := model.Infrastructure{Provider: "aws", Region: "us-east-1", Resources: []model.Resource{r}}
		rep, err := RunWhatIfScenario(infra, []TargetChange{{Target: "web", Flags: map[string]string{tc.flag: tc.raw}}}, "../../../data/prices.json", "")
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s %s: want an error", tc.flag, tc.raw)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s %s: %v", tc.flag, tc.raw, err)
			continue
		}
		s := rep.SimulatedInfra.Resources[0]
		if got := map[string]float64{"data-out": s.DataOutGB, "data-in": s.DataInGB, "hours-per-month": s.HoursPerMonth}[tc.flag]; got != tc.want {
			t.Errorf("%s %s = %v, want %v", tc.flag, tc.raw, got, tc.want)
		}
	}
}
