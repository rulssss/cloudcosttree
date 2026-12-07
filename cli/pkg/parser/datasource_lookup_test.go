package parser

import (
	"errors"
	"strings"
	"testing"
)

// realPlanOutput is verbatim `terraform plan` output (AWS provider v6,
// throwaway credentials), including aws_caller_identity's differently
// shaped diagnostic (summary line first, API detail after the location).
const realPlanOutput = `data.aws_ami.ubuntu: Reading...
data.aws_availability_zones.available: Reading...

Planning failed. Terraform encountered an error while generating this plan.


Error: fetching Availability Zones: operation error EC2: DescribeAvailabilityZones, https response error StatusCode: 401, RequestID: dd5c40b1-482d-43ac-b0e2-c2a89d81b967, api error AuthFailure: AWS was not able to validate the provided access credentials

  with data.aws_availability_zones.available,
  on main.tf line 4, in data "aws_availability_zones" "available":
   4: data "aws_availability_zones" "available" {


Error: reading STS Caller Identity

  with data.aws_caller_identity.c,
  on main.tf line 12, in data "aws_caller_identity" "c":
  12: data "aws_caller_identity" "c" {}

operation error STS: GetCallerIdentity, https response error StatusCode: 403,
RequestID: 439b4c99-7ba7-4b6f-bf7c-57614343ac00, api error
InvalidClientTokenId: The security token included in the request is invalid.

Error: reading EC2 AMIs: operation error EC2: DescribeImages, https response error StatusCode: 401, RequestID: b9de80bb-e844-49d1-ab7a-5a3646a2de62, api error AuthFailure: AWS was not able to validate the provided access credentials

  with data.aws_ami.ubuntu,
  on main.tf line 7, in data "aws_ami" "ubuntu":
   7: data "aws_ami" "ubuntu" {
`

func TestParseFailedDataSources_RealOutput(t *testing.T) {
	got := parseFailedDataSources(realPlanOutput)
	want := []FailedDataSource{
		{Address: "data.aws_availability_zones.available", Type: "aws_availability_zones", File: "main.tf", Line: 4},
		{Address: "data.aws_caller_identity.c", Type: "aws_caller_identity", File: "main.tf", Line: 12},
		{Address: "data.aws_ami.ubuntu", Type: "aws_ami", File: "main.tf", Line: 7},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d sources %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("source %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseFailedDataSources_ModuleForEachAndDedupe(t *testing.T) {
	out := `Error: x

  with module.net.data.aws_availability_zones.available,
  on modules/net/main.tf line 1, in data "aws_availability_zones" "available":

Error: y

  with data.aws_ami.by_os["linux"],
  on ami.tf line 3, in data "aws_ami" "by_os":

Error: z (same block reported twice)

  with module.net.data.aws_availability_zones.available,
  on modules/net/main.tf line 1, in data "aws_availability_zones" "available":
`
	got := parseFailedDataSources(out)
	if len(got) != 2 {
		t.Fatalf("got %+v, want 2 deduplicated sources", got)
	}
	if got[0].Address != "module.net.data.aws_availability_zones.available" || got[0].Type != "aws_availability_zones" || got[0].File != "modules/net/main.tf" {
		t.Errorf("module source = %+v", got[0])
	}
	if got[1].Address != `data.aws_ami.by_os["linux"]` || got[1].Type != "aws_ami" || got[1].Line != 3 {
		t.Errorf("for_each source = %+v", got[1])
	}
}

func TestParseFailedDataSources_IgnoresResourceErrors(t *testing.T) {
	out := "Error: bad\n\n  with aws_instance.web,\n  on main.tf line 9, in resource \"aws_instance\" \"web\":\n"
	if got := parseFailedDataSources(out); len(got) != 0 {
		t.Fatalf("resource diagnostics must not be reported as data sources, got %+v", got)
	}
}

func TestDataSourceLookupError_Message(t *testing.T) {
	inner := errors.New("raw fallback error")
	e := &DataSourceLookupError{
		AuthFailure: "No valid credential sources found",
		Sources:     parseFailedDataSources(realPlanOutput),
		Err:         inner,
	}
	msg := e.Error()
	for _, want := range []string{
		"needs AWS credentials to be planned",
		"Your configuration doesn't need any changes",
		"3 data blocks in this file ask AWS",
		"no AWS credentials were found",
		"data.aws_availability_zones: looks up the Availability Zones of your region\n    at main.tf:4\n",
		`fixed value for option 3: ["us-east-1a", "us-east-1b"]`,
		"data.aws_ami: looks up an AMI ID\n    at main.tf:7\n",
		"looks up your AWS account ID",
		"Run with your AWS credentials",
		"It works as-is, no changes to your .tf files",
		"nothing in your account is created or changed",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	// Credentials must come first and hardcoding last: with valid keys the
	// file works unchanged, so replacing data blocks must never read as the
	// required fix.
	creds := strings.Index(msg, "1. Run with your AWS credentials")
	tfstate := strings.Index(msg, "2. No credentials at hand")
	fixed := strings.Index(msg, "3. Only if you want to analyze without any credentials")
	if creds == -1 || tfstate == -1 || fixed == -1 || !(creds < tfstate && tfstate < fixed) {
		t.Errorf("options out of order (want credentials, .tfstate, then fixed values):\n%s", msg)
	}
	// The raw AWS API wall is exactly what this error exists to hide.
	for _, noise := range []string{"RequestID", "StatusCode", "DescribeAvailabilityZones"} {
		if strings.Contains(msg, noise) {
			t.Errorf("message should not contain raw API noise %q:\n%s", noise, msg)
		}
	}
	if !errors.Is(e, inner) {
		t.Error("DataSourceLookupError must unwrap to the raw fallback error")
	}

	single := (&DataSourceLookupError{AuthFailure: "x InvalidClientTokenId", Sources: e.Sources[:1]}).Error()
	if !strings.Contains(single, "1 data block in this file asks") {
		t.Errorf("singular wording wrong:\n%s", single)
	}
}

func TestDataSourceHint_UnknownTypeFallsBack(t *testing.T) {
	h := dataSourceHint("aws_some_future_data_source")
	if h.what == "" || h.example == "" {
		t.Fatalf("unknown type must still get a generic hint, got %+v", h)
	}
}

func TestAuthFailureReason(t *testing.T) {
	cases := map[string]string{
		"No valid credential sources found":                                                     "no AWS credentials were found",
		"failed to get shared config profile, no-such-profile":                                  `the AWS profile "no-such-profile" doesn't exist`,
		"api error ExpiredToken: The security token included in the request is expired":         "have expired",
		"api error InvalidClientTokenId: The security token included in the request is invalid": "are invalid",
		"something unexpected": "something unexpected",
	}
	for raw, want := range cases {
		if got := authFailureReason(raw); !strings.Contains(got, want) {
			t.Errorf("authFailureReason(%q) = %q, want it to contain %q", raw, got, want)
		}
	}
}

func TestEnvWithout(t *testing.T) {
	env := []string{"AWS_PROFILE=bad", "AWS_DEFAULT_PROFILE=bad", "AWS_PROFILE_EXTRA=keep", "PATH=/bin", "HOME=/h"}
	got := envWithout(env, "AWS_PROFILE", "AWS_DEFAULT_PROFILE")
	want := []string{"AWS_PROFILE_EXTRA=keep", "PATH=/bin", "HOME=/h"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("envWithout = %v, want %v", got, want)
	}
}

// A big config: one module instantiated 10 times (same source line), a
// for_each data block with many keys, and many distinct kinds of lookup.
func bigConfigSources() []FailedDataSource {
	var src []FailedDataSource
	for i := 0; i < 10; i++ {
		src = append(src, FailedDataSource{Address: "module.vpc" + string(rune('a'+i)) + ".data.aws_availability_zones.available", Type: "aws_availability_zones", File: "modules/vpc/main.tf", Line: 1})
	}
	for i := 0; i < 5; i++ {
		src = append(src, FailedDataSource{Address: "data.aws_ami.os[" + string(rune('0'+i)) + "]", Type: "aws_ami", File: "ami.tf", Line: 3})
	}
	for i, typ := range []string{"aws_caller_identity", "aws_vpc", "aws_subnets", "aws_iam_role", "aws_kms_alias", "aws_route53_zone", "aws_acm_certificate"} {
		src = append(src, FailedDataSource{Address: "data." + typ + ".x", Type: typ, File: "main.tf", Line: 10 + i})
		src = append(src, FailedDataSource{Address: "data." + typ + ".y", Type: typ, File: "other.tf", Line: 20 + i})
	}
	return src
}

func TestDataSourceLookupError_BigConfigStaysShort(t *testing.T) {
	msg := (&DataSourceLookupError{AuthFailure: "No valid credential sources found", Sources: bigConfigSources()}).Error()
	// 1 module line + 1 for_each line + 7 kinds x 2 files = 16 places to edit.
	if !strings.Contains(msg, "16 data blocks in this file ask AWS") {
		t.Errorf("place count wrong:\n%s", msg)
	}
	// One-line summary of kinds (first 6 named, the rest counted) ...
	if !strings.Contains(msg, "data.aws_availability_zones, data.aws_ami, data.aws_caller_identity (x2), data.aws_vpc (x2)") || !strings.Contains(msg, "and 3 more") {
		t.Errorf("summary line wrong:\n%s", msg)
	}
	// ... then exactly one worked example.
	if strings.Count(msg, "fixed value for option 3:") != 1 || !strings.Contains(msg, "For example, data.aws_availability_zones:") {
		t.Errorf("want exactly one example:\n%s", msg)
	}
	if strings.Contains(msg, "module.vpc") || strings.Count(msg, "modules/vpc/main.tf:1") != 1 {
		t.Errorf("module instances must collapse into one location:\n%s", msg)
	}
	if n := strings.Count(msg, "\n"); n > 20 {
		t.Errorf("big-config message is %d lines, want it short:\n%s", n, msg)
	}
}

func TestDataSourceLookupError_LocationsCapped(t *testing.T) {
	var src []FailedDataSource
	for i := 0; i < 7; i++ {
		src = append(src, FailedDataSource{Address: "data.aws_ami.a" + string(rune('0'+i)), Type: "aws_ami", File: "main.tf", Line: i + 1})
	}
	msg := (&DataSourceLookupError{AuthFailure: "x", Sources: src}).Error()
	if !strings.Contains(msg, "at main.tf:1, main.tf:2, main.tf:3 (+4 more)") {
		t.Errorf("locations not capped:\n%s", msg)
	}
}
