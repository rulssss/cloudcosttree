package iam

import "testing"

// handRead is a type's Read set as mappings.go writes it, without the
// provider reads provider_reads.go merges in: what the hand-written
// coverage tests pin.
func handRead(tfType string) []string {
	extra := map[string]bool{}
	for _, a := range providerReads[tfType] {
		extra[a] = true
	}
	var out []string
	for _, a := range Mappings[tfType].Read {
		if !extra[a] {
			out = append(out, a)
		}
	}
	return out
}

// handUpdate is tfType's Update as mappings.go writes it, without the tag
// actions provider_reads_gen.go adds: tags change in place even on a
// resource whose other attributes are all ForceNew.
func handUpdate(tfType string) []string {
	extra := map[string]bool{}
	for _, a := range providerTagUpdates[tfType] {
		extra[a] = true
	}
	var out []string
	for _, a := range Mappings[tfType].Update {
		if !extra[a] {
			out = append(out, a)
		}
	}
	return out
}

// The reads a live apply/destroy needed (provider v6.75.0, as a role holding
// only the generated policy) are all in the policy, and the generated reads
// reach Mappings.
func TestProviderReadsMergedIntoMappings(t *testing.T) {
	for tfType, want := range map[string][]string{
		"aws_s3_bucket":       {"s3:GetBucketCORS", "s3:GetBucketWebsite", "s3:GetAccelerateConfiguration", "s3:GetBucketRequestPayment", "s3:GetBucketLogging", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration", "s3:GetEncryptionConfiguration", "s3:GetBucketObjectLockConfiguration"},
		"aws_dynamodb_table":  {"dynamodb:DescribeContinuousBackups"},
		"aws_lambda_function": {"lambda:ListVersionsByFunction", "lambda:GetFunctionConcurrency"},
		"aws_iam_role":        {"iam:ListInstanceProfilesForRole", "iam:GetRolePolicy"},
		"aws_instance":        {"ec2:DescribeInstanceTypes", "ec2:DescribeVolumes", "ec2:DescribeInstanceCreditSpecifications"},
	} {
		for _, a := range want {
			if !contains(Mappings[tfType].Read, a) {
				t.Errorf("%s: Read lacks %s", tfType, a)
			}
		}
	}
	for tfType := range providerReads {
		if _, ok := Mappings[tfType]; !ok {
			t.Errorf("providerReads has %s, which isn't in Mappings", tfType)
		}
	}
	// Sensitive reads stay out even when the provider can call them.
	if contains(Mappings["aws_instance"].Read, "ec2:GetPasswordData") {
		t.Error("aws_instance: ec2:GetPasswordData must not be granted by default")
	}
}
