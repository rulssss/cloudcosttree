package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Amplify Hosting charges read from IaC (AWSAmplify bulk file, verified
// 2026-12-09): the build size (job_config build_compute_type picks the
// Standard/Large16GB/XLarge72GB build-minute rate) and the $15/month
// firewall fee per app with a WAF web ACL attached (a WAFv2 web ACL
// association whose resource ARN is the app's).

const amplifyTestARN = "arn:aws:amplify:us-east-1:123456789012:apps/d1abcdef"

func amplifyByName(t *testing.T, rs []model.Resource, name string) model.Resource {
	t.Helper()
	for _, r := range flattenResources(rs) {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("%q not among mapped resources: %+v", name, rs)
	return model.Resource{}
}

func ampSummary(r model.Resource) string {
	return fmt.Sprintf("{Type:%s WAF:%v BuildComputeType:%q}", r.Type, r.AmplifyWAF, r.AmplifyBuildComputeType)
}

func TestTerraformAmplifyWAF_ConfigGraph(t *testing.T) {
	// Fresh plan: the app's arn is "known after apply"; only the config
	// reference graph links the association to it.
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_amplify_app.site", "type": "aws_amplify_app", "name": "site", "values": {"job_config": [{"build_compute_type": "LARGE_16GB"}]}},
			{"address": "aws_amplify_app.other", "type": "aws_amplify_app", "name": "other", "values": {}},
			{"address": "aws_wafv2_web_acl_association.fw", "type": "aws_wafv2_web_acl_association", "name": "fw", "values": {}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_amplify_app.site", "type": "aws_amplify_app", "expressions": {}},
			{"address": "aws_amplify_app.other", "type": "aws_amplify_app", "expressions": {}},
			{"address": "aws_wafv2_web_acl_association.fw", "type": "aws_wafv2_web_acl_association", "expressions": {
				"resource_arn": {"references": ["aws_amplify_app.site.arn", "aws_amplify_app.site"]},
				"web_acl_arn": {"references": ["aws_wafv2_web_acl.acl.arn", "aws_wafv2_web_acl.acl"]}}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	site := amplifyByName(t, infra.Resources, "site")
	if site.Type != "amplify_app" || !site.AmplifyWAF || site.AmplifyBuildComputeType != "LARGE_16GB" {
		t.Errorf("site = %s, want amplify_app with AmplifyWAF and LARGE_16GB", ampSummary(site))
	}
	if other := amplifyByName(t, infra.Resources, "other"); other.AmplifyWAF || other.AmplifyBuildComputeType != "" {
		t.Errorf("other = %s, want no WAF and no declared build size", ampSummary(other))
	}
}

func TestTerraformAmplifyWAF_LiteralARN(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_amplify_app.site", "type": "aws_amplify_app", "name": "site", "values": {"arn": "` + amplifyTestARN + `"}},
			{"address": "aws_wafv2_web_acl_association.fw", "type": "aws_wafv2_web_acl_association", "name": "fw", "values": {"resource_arn": "` + amplifyTestARN + `"}},
			{"address": "aws_lb.api", "type": "aws_lb", "name": "api", "values": {"arn": "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/api/1"}},
			{"address": "aws_wafv2_web_acl_association.lb", "type": "aws_wafv2_web_acl_association", "name": "lb", "values": {"resource_arn": "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/api/1"}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	if site := amplifyByName(t, infra.Resources, "site"); !site.AmplifyWAF {
		t.Errorf("site = %s, want AmplifyWAF from the literal resource_arn", ampSummary(site))
	}
}

func TestLoadTerraformStateAmplifyWAFAndBuildSize(t *testing.T) {
	sample := `{
  "version": 4,
  "terraform_version": "1.7.0",
  "resources": [
    {"mode": "managed", "type": "aws_amplify_app", "name": "site", "instances": [{"attributes": {"arn": "` + amplifyTestARN + `", "job_config": [{"build_compute_type": "XLARGE_72GB"}]}}]},
    {"mode": "managed", "type": "aws_wafv2_web_acl_association", "name": "fw", "instances": [{"attributes": {"resource_arn": "` + amplifyTestARN + `"}}]}
  ]
}`
	infra, err := loadTerraformStateBytes([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	site := amplifyByName(t, infra.Resources, "site")
	if !site.AmplifyWAF || site.AmplifyBuildComputeType != "XLARGE_72GB" {
		t.Errorf("site = %s, want AmplifyWAF and XLARGE_72GB", ampSummary(site))
	}
}

func TestIsAmplifyAppARN(t *testing.T) {
	for arn, want := range map[string]bool{
		amplifyTestARN: true,
		"arn:aws-cn:amplify:cn-north-1:123456789012:apps/d1":           true,
		"arn:aws:amplify:us-east-1:123456789012:apps/d1/branches/main": false, // a branch, not the app (AssociateWebACL takes the app ARN)
		"arn:aws:amplify:us-east-1:123456789012:apps/":                 false,
		"arn:aws:amplifygen3:us-east-1:123456789012:app/site":          false,
		"arn:aws:apigateway:us-east-1::/restapis/abc/stages/prod":      false,
		"": false,
	} {
		if got := isAmplifyAppARN(arn); got != want {
			t.Errorf("isAmplifyAppARN(%q) = %v, want %v", arn, got, want)
		}
	}
}

func TestCloudFormationAmplifyWAFAndBuildSize(t *testing.T) {
	const cfn = `{
  "Resources": {
    "Site": {"Type": "AWS::Amplify::App", "Properties": {"Name": "site", "JobConfig": {"BuildComputeType": "LARGE_16GB"}}},
    "Other": {"Type": "AWS::Amplify::App", "Properties": {"Name": "other"}},
    "SiteGetAtt": {"Type": "AWS::Amplify::App", "Properties": {"Name": "site2"}},
    "Acl": {"Type": "AWS::WAFv2::WebACL", "Properties": {"Scope": "CLOUDFRONT", "DefaultAction": {"Allow": {}}}},
    "Fw": {"Type": "AWS::WAFv2::WebACLAssociation", "Properties": {"ResourceArn": {"Ref": "Site"}, "WebACLArn": {"Fn::GetAtt": ["Acl", "Arn"]}}},
    "Fw2": {"Type": "AWS::WAFv2::WebACLAssociation", "Properties": {"ResourceArn": {"Fn::GetAtt": ["SiteGetAtt", "Arn"]}, "WebACLArn": {"Fn::GetAtt": ["Acl", "Arn"]}}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatal(err)
	}
	site := amplifyByName(t, infra.Resources, "Site")
	if site.Type != "amplify_app" || !site.AmplifyWAF || site.AmplifyBuildComputeType != "LARGE_16GB" {
		t.Errorf("Site = %s, want amplify_app with AmplifyWAF and LARGE_16GB", ampSummary(site))
	}
	if s2 := amplifyByName(t, infra.Resources, "SiteGetAtt"); !s2.AmplifyWAF {
		t.Errorf("SiteGetAtt = %s, want AmplifyWAF via Fn::GetAtt [.., Arn]", ampSummary(s2))
	}
	if other := amplifyByName(t, infra.Resources, "Other"); other.AmplifyWAF {
		t.Errorf("Other = %s, want no WAF", ampSummary(other))
	}
}

func TestPulumiAmplifyWAFAndBuildSize(t *testing.T) {
	stack := `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:amplify/app:App::site", "type": "aws:amplify/app:App", "custom": true,
      "inputs": {"name": "site", "jobConfig": {"buildComputeType": "XLARGE_72GB"}}, "outputs": {"arn": "` + amplifyTestARN + `"}},
    {"urn": "urn:pulumi:s::p::aws:amplify/app:App::other", "type": "aws:amplify/app:App", "custom": true,
      "inputs": {"name": "other"}, "outputs": {"arn": "arn:aws:amplify:us-east-1:123456789012:apps/d2other"}},
    {"urn": "urn:pulumi:s::p::aws:wafv2/webAclAssociation:WebAclAssociation::fw", "type": "aws:wafv2/webAclAssociation:WebAclAssociation", "custom": true,
      "inputs": {"resourceArn": "` + amplifyTestARN + `", "webAclArn": "arn:aws:wafv2:us-east-1:123456789012:global/webacl/a/1"}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatal(err)
	}
	site := amplifyByName(t, infra.Resources, "site")
	if site.Type != "amplify_app" || !site.AmplifyWAF || site.AmplifyBuildComputeType != "XLARGE_72GB" {
		t.Errorf("site = %s, want amplify_app with AmplifyWAF and XLARGE_72GB", ampSummary(site))
	}
	if other := amplifyByName(t, infra.Resources, "other"); other.AmplifyWAF {
		t.Errorf("other = %s, want no WAF", ampSummary(other))
	}
}

// A WAF association inside a module called with for_each: the planned
// address carries the module instance key, the config graph doesn't.
func TestTerraformAmplifyWAF_ConfigGraphIndexedModule(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"child_modules": [{"address": "module.site[\"prod\"]", "resources": [
			{"address": "module.site[\"prod\"].aws_amplify_app.this", "type": "aws_amplify_app", "name": "this", "values": {}},
			{"address": "module.site[\"prod\"].aws_wafv2_web_acl_association.fw", "type": "aws_wafv2_web_acl_association", "name": "fw", "values": {}}
		]}]}},
		"configuration": {"root_module": {"module_calls": {"site": {"module": {"resources": [
			{"address": "aws_amplify_app.this", "type": "aws_amplify_app", "expressions": {}},
			{"address": "aws_wafv2_web_acl_association.fw", "type": "aws_wafv2_web_acl_association", "expressions": {
				"resource_arn": {"references": ["aws_amplify_app.this.arn", "aws_amplify_app.this"]}}}
		]}}}}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range infra.Resources {
		if r.Address == `module.site["prod"].aws_amplify_app.this` {
			found = true
			if !r.AmplifyWAF {
				t.Errorf("%s = %s, want AmplifyWAF", r.Address, ampSummary(r))
			}
		}
	}
	if !found {
		t.Fatal(`module.site["prod"].aws_amplify_app.this not in the infrastructure`)
	}
}

// A counted app with one association on site[0]: only that instance pays
// the fee.
func TestTerraformAmplifyWAF_ConfigGraphOneInstance(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_amplify_app.site[0]", "type": "aws_amplify_app", "name": "site", "index": 0, "values": {}},
			{"address": "aws_amplify_app.site[1]", "type": "aws_amplify_app", "name": "site", "index": 1, "values": {}},
			{"address": "aws_wafv2_web_acl_association.fw", "type": "aws_wafv2_web_acl_association", "name": "fw", "values": {}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_amplify_app.site", "type": "aws_amplify_app", "expressions": {}},
			{"address": "aws_wafv2_web_acl_association.fw", "type": "aws_wafv2_web_acl_association", "expressions": {
				"resource_arn": {"references": ["aws_amplify_app.site[0].arn", "aws_amplify_app.site[0]", "aws_amplify_app.site"]}}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	waf := map[string]bool{}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			if r.Type == "amplify_app" {
				waf[r.Address] = r.AmplifyWAF
			}
			walk(r.Children)
		}
	}
	walk(infra.Resources)
	if !waf["aws_amplify_app.site[0]"] || waf["aws_amplify_app.site[1]"] {
		t.Errorf("AmplifyWAF by address = %v, want only site[0]", waf)
	}
}

func TestCloudFormationAmplifyUnresolvedBuildSize(t *testing.T) {
	const cfn = `{
  "Conditions": {"IsProd": {"Fn::Equals": [{"Ref": "Env"}, "prod"]}},
  "Parameters": {"Env": {"Type": "String"}, "Size": {"Type": "String"}},
  "Resources": {
    "IfSize": {"Type": "AWS::Amplify::App", "Properties": {"Name": "a", "JobConfig": {"BuildComputeType": {"Fn::If": ["IsProd", "XLARGE_72GB", "STANDARD_8GB"]}}}},
    "RefSize": {"Type": "AWS::Amplify::App", "Properties": {"Name": "b", "JobConfig": {"BuildComputeType": {"Ref": "Size"}}}},
    "IfJobConfig": {"Type": "AWS::Amplify::App", "Properties": {"Name": "c", "JobConfig": {"Fn::If": ["IsProd", {"BuildComputeType": "XLARGE_72GB"}, {"Ref": "AWS::NoValue"}]}}},
    "NoSize": {"Type": "AWS::Amplify::App", "Properties": {"Name": "d", "JobConfig": {}}},
    "NoValueSize": {"Type": "AWS::Amplify::App", "Properties": {"Name": "e", "JobConfig": {"BuildComputeType": {"Ref": "AWS::NoValue"}}}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"IfSize": model.AmplifyBuildComputeTypeUnresolved, "RefSize": model.AmplifyBuildComputeTypeUnresolved,
		"IfJobConfig": model.AmplifyBuildComputeTypeUnresolved, "NoSize": "", "NoValueSize": "",
	} {
		if got := amplifyByName(t, infra.Resources, name).AmplifyBuildComputeType; got != want {
			t.Errorf("%s: AmplifyBuildComputeType = %q, want %q", name, got, want)
		}
	}
}

func TestPulumiAmplifySecretBuildSizeIsUnresolved(t *testing.T) {
	stack := `{
  "deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:amplify/app:App::site", "type": "aws:amplify/app:App", "custom": true,
      "inputs": {"name": "site", "jobConfig": {"buildComputeType": {"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "ciphertext": "x"}}}}
  ]}
}`
	infra, err := loadPulumiBytes([]byte(stack))
	if err != nil {
		t.Fatal(err)
	}
	if got := amplifyByName(t, infra.Resources, "site").AmplifyBuildComputeType; got != model.AmplifyBuildComputeTypeUnresolved {
		t.Errorf("AmplifyBuildComputeType = %q, want unresolved", got)
	}
}

// A whole jobConfig that is a Pulumi secret: unknown size without the
// plaintext (never the STANDARD_8GB default), the real one with it.
func TestPulumiAmplifyWholeJobConfigSecret(t *testing.T) {
	cases := map[string]string{
		`{"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "ciphertext": "x"}`:                                    model.AmplifyBuildComputeTypeUnresolved,
		`{"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "plaintext": "{\"buildComputeType\":\"LARGE_16GB\"}"}`: "LARGE_16GB",
		`{"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "plaintext": "{}"}`:                                    "",
		`{"buildComputeType": {"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "plaintext": "\"XLARGE_72GB\""}}`: "XLARGE_72GB",
	}
	for jobConfig, want := range cases {
		stack := `{"deployment": {"resources": [
    {"urn": "urn:pulumi:s::p::aws:amplify/app:App::site", "type": "aws:amplify/app:App", "custom": true,
      "inputs": {"name": "site", "jobConfig": ` + jobConfig + `}}]}}`
		infra, err := loadPulumiBytes([]byte(stack))
		if err != nil {
			t.Fatal(err)
		}
		if got := amplifyByName(t, infra.Resources, "site").AmplifyBuildComputeType; got != want {
			t.Errorf("jobConfig %s: AmplifyBuildComputeType = %q, want %q", jobConfig, got, want)
		}
	}
}

// Gap: an association switched off (count = 0) added the $15 firewall fee.
// Real plan: var.waf = false, so the association has no planned instance.
func TestAmplifyWAFAssociationCountZeroAddsNoFee(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "amplifygaps", "waf-count0", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	if amplifyByName(t, infra.Resources, "site").AmplifyWAF {
		t.Error("AmplifyWAF = true for an association with count = 0")
	}
}

// Gap: a build size computed from another resource ("known after apply")
// was priced at the STANDARD_8GB default. Real plan: computed comes from a
// terraform_data output (unknown), nulled is var.size = null (AWS's
// default; the provider reports it unknown too), large is a literal.
func TestAmplifyTerraformBuildSizeUnknownAtPlan(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "amplifygaps", "unknown-size", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"computed": model.AmplifyBuildComputeTypeUnresolved,
		"nulled":   "",
		"large":    "LARGE_16GB",
	} {
		if got := amplifyByName(t, infra.Resources, name).AmplifyBuildComputeType; got != want {
			t.Errorf("%s: AmplifyBuildComputeType = %q, want %q", name, got, want)
		}
	}
}
