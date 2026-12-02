package parser

import "testing"

// TestRegionFromARN covers regionFromARN's well-formed-ARN extraction and
// its region-less-service/malformed-input fallbacks.
func TestRegionFromARN(t *testing.T) {
	cases := []struct {
		name string
		arn  string
		want string
	}{
		{"regional service", "arn:aws:rds:eu-west-1:123456789012:db:mydb", "eu-west-1"},
		{"regional service, different partition", "arn:aws-us-gov:ec2:us-gov-west-1:123456789012:instance/i-abc", "us-gov-west-1"},
		{"global service has no region field", "arn:aws:s3:::my-bucket", ""},
		{"empty string", "", ""},
		{"not an arn at all", "not-an-arn", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := regionFromARN(tc.arn); got != tc.want {
				t.Errorf("regionFromARN(%q) = %q, want %q", tc.arn, got, tc.want)
			}
		})
	}
}

// TestLoadPulumiResolvesRegionFromResourceARN covers the real gap this was
// fixed for: a `pulumi stack export` carries no per-resource region signal
// the way Terraform's provider_config_key does (see
// TestBuildTerraformInfrastructureResolvesAliasedProviderRegion), so two
// resources deployed via different explicit aws.Provider regions used to
// both silently resolve to whichever single default region the run
// inferred, regardless of where they actually live -- their own real,
// already-applied ARN (present once Pulumi has actually created them)
// carries the true answer.
func TestLoadPulumiResolvesRegionFromResourceARN(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:rds/instance:Instance::primary", "type": "aws:rds/instance:Instance", "custom": true, "inputs": {"instanceClass": "db.m5.large"}, "outputs": {"id": "primary-db", "arn": "arn:aws:rds:us-east-1:123456789012:db:primary-db"}},
      {"urn": "urn:pulumi:stack::proj::aws:rds/instance:Instance::replica", "type": "aws:rds/instance:Instance", "custom": true, "inputs": {"instanceClass": "db.m5.large"}, "outputs": {"id": "eu-db", "arn": "arn:aws:rds:eu-west-1:123456789012:db:eu-db"}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2: %+v", len(infra.Resources), infra.Resources)
	}

	byID := map[string]string{}
	for _, r := range infra.Resources {
		byID[r.ResourceID] = r.Region
	}
	if byID["primary-db"] != "us-east-1" {
		t.Errorf("primary-db Region = %q, want %q", byID["primary-db"], "us-east-1")
	}
	if byID["eu-db"] != "eu-west-1" {
		t.Errorf("eu-db Region = %q, want %q (its own ARN's region, not the other resource's)", byID["eu-db"], "eu-west-1")
	}
}
