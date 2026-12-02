package parser

import (
	"errors"
	"testing"
)

// TestIsAWSAuthFailureRecognizesBareCIRunner locks in the fix for a real
// failure once hit live on a bare GitHub Actions runner with zero AWS
// credentials configured -- not even a wrong/expired one (back when this
// repo still ran its own cost-guard.yml/cloudcosttree.yml jobs):
// isAWSAuthFailure's two prior signatures
// (GetCallerIdentity, "failed to get shared config profile") both assume
// Terraform got as far as resolving *some* credential to reject or a named
// `profile` to fail loading. A runner with nothing configured at all
// instead exhausts the whole credential chain (env vars, shared config,
// SSO, and an EC2 IMDS role lookup) and surfaces the AWS SDK's own
// umbrella message, which neither prior check matched -- so the
// credential-free fallback never triggered, and a `--policies`/`ci check`
// run failed outright instead of falling back to a preview, on an
// environment that should be exactly this feature's target case.
func TestIsAWSAuthFailureRecognizesBareCIRunner(t *testing.T) {
	// The real message content from a failed run (GitHub Actions run
	// 32846916220, job 97798640372, 2026-08-25) -- the phrase content is
	// real, not fabricated; the line-wrapping isn't (that was an artifact
	// of the log viewer's column width, not present in Terraform's actual
	// stderr, which is what err.Error() here stands in for).
	err := errors.New(`could not read the configuration: terraform plan -out=tfplan -input=false -no-color failed: exit status 1: Planning failed. Terraform encountered an error while generating this plan. Error: No valid credential sources found with provider["registry.terraform.io/hashicorp/aws"], on main.tf line 11, in provider "aws": 11: provider "aws" { Please see https://registry.terraform.io/providers/hashicorp/aws for more information about providing credentials.
Error: failed to refresh cached credentials, no EC2 IMDS role found, operation error ec2imds: GetMetadata, failed to get API token, operation error ec2imds: getToken, http response error StatusCode: 400, request to EC2 IMDS failed`)

	if !isAWSAuthFailure(err) {
		t.Error("expected isAWSAuthFailure to recognize a bare CI runner's exhausted credential chain")
	}
}

func TestIsAWSAuthFailurePriorSignaturesStillWork(t *testing.T) {
	cases := []string{
		"Error: error configuring Terraform AWS Provider: error validating provider credentials: error calling sts:GetCallerIdentity: ...",
		"Error: failed to get shared config profile, no-such-profile",
	}
	for _, msg := range cases {
		if !isAWSAuthFailure(errors.New(msg)) {
			t.Errorf("expected isAWSAuthFailure(%q) = true", msg)
		}
	}
}

func TestIsAWSAuthFailureRejectsUnrelatedErrors(t *testing.T) {
	err := errors.New(`Error: Invalid value for "size": must be at least 20`)
	if isAWSAuthFailure(err) {
		t.Error("expected a plain config-validation error not to be treated as an auth failure")
	}
}
