package parser

import (
	"errors"
	"strings"
	"testing"
)

// realConfigErrorOutput is verbatim `terraform plan` output (AWS provider
// v5, throwaway credentials) for a config whose module output is a list
// (aws_route_table.private[*].id) fed into a `type = string` variable. No
// AWS call fails: the config itself is invalid.
const realConfigErrorOutput = `terraform plan -refresh=false -out=/tmp/p -input=false -no-color failed: exit status 1: module.vpc_endpoints.aws_vpc_endpoint.s3 will be created
  + resource "aws_vpc_endpoint" "s3" {
      + vpc_endpoint_type     = "Gateway"
    }

Plan: 32 to add, 0 to change, 0 to destroy.

Error: Invalid value for input variable

  on main.tf line 58, in module "vpc_endpoints":
  58:   private_route_table_id = module.routing.private_route_table_id

The given value is not suitable for
module.vpc_endpoints.var.private_route_table_id declared at
modules/vpc_endpoints/variables.tf:13,1-34: string required, but have tuple.`

func TestIsAWSAPICallFailure(t *testing.T) {
	if isAWSAPICallFailure(realConfigErrorOutput) {
		t.Error("a config type error must not be classified as an AWS API failure")
	}
	if !isAWSAPICallFailure(realPlanOutput) {
		t.Error("data source lookups that hit AWS must be classified as AWS API failures")
	}
	if !isAWSAPICallFailure("Error: creating x: operation error S3: CreateBucket, https response error StatusCode: 403") {
		t.Error("an SDK operation error is an AWS API failure")
	}
}

func TestTerraformConfigError_Message(t *testing.T) {
	inner := errors.New(realConfigErrorOutput)
	e := &TerraformConfigError{
		AuthFailure: "retrieving caller identity from STS: operation error STS: GetCallerIdentity, https response error StatusCode: 403, api error InvalidClientTokenId: The security token included in the request is invalid.",
		Dir:         "/work/prod",
		Err:         inner,
	}
	msg := e.Error()
	for _, want := range []string{
		"error in its .tf files",
		"not an AWS credentials problem",
		"Error: Invalid value for input variable",
		"on main.tf line 58",
		"string required, but have tuple",
		"terraform validate in /work/prod",
		"the AWS credentials found are invalid",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	for _, bad := range []string{"data source", "data block", "Plan: 32 to add", "exit status", "hardcode", "fixed value"} {
		if strings.Contains(msg, bad) {
			t.Errorf("message must not contain %q:\n%s", bad, msg)
		}
	}
	if !errors.Is(e, inner) {
		t.Error("Unwrap must expose the raw fallback error")
	}
}

func TestTerraformConfigError_LongDiagnosticCapped(t *testing.T) {
	long := "Error: a\n" + strings.Repeat("line\n", 100)
	msg := (&TerraformConfigError{Err: errors.New(long)}).Error()
	if !strings.Contains(msg, "more lines)") {
		t.Errorf("long diagnostic not capped:\n%s", msg)
	}
	if strings.Count(msg, "\n") > maxConfigDiagnosticLines+15 {
		t.Errorf("message too long: %d lines", strings.Count(msg, "\n"))
	}
}

// realValidationErrorOutput is verbatim output of the FIRST plan (invalid
// credentials, before any fallback): Terraform rejects the configuration
// before it authenticates, so no AWS call is in it.
const realValidationErrorOutput = `terraform plan -out=tfplan -input=false -no-color failed: exit status 1: 
Error: Incorrect attribute value type

  on modules/vpc_endpoints/main.tf line 16, in resource "aws_vpc_endpoint" "s3":
  16:   route_table_ids   = [var.private_route_table_id]
    ├────────────────
    │ var.private_route_table_id is a list of string

Inappropriate value for attribute "route_table_ids": element 0: string
required, but have list of string.`

func TestIsTerraformConfigFailure(t *testing.T) {
	if !isTerraformConfigFailure(realValidationErrorOutput) {
		t.Error("a validation error before authentication is a config failure")
	}
	if !isTerraformConfigFailure(realConfigErrorOutput) {
		t.Error("a module type mismatch is a config failure")
	}
	if isTerraformConfigFailure(realPlanOutput) {
		t.Error("data sources that failed against AWS are not a config failure")
	}
	if isTerraformConfigFailure("exec: \"terraform\": executable file not found in $PATH") {
		t.Error("an error with no Terraform diagnostic is not a config failure")
	}
}

func TestTerraformConfigError_NoAuthFailureNoSideNote(t *testing.T) {
	msg := (&TerraformConfigError{Err: errors.New(realValidationErrorOutput)}).Error()
	if strings.Contains(msg, "Separately") {
		t.Errorf("no credentials note expected without an auth failure:\n%s", msg)
	}
	for _, want := range []string{"Error: Incorrect attribute value type", "main.tf line 16", "string\n  required, but have list of string"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "exit status") {
		t.Errorf("raw command prefix leaked:\n%s", msg)
	}
}

func TestTerraformConfigErrorNamesOpenTofu(t *testing.T) {
	e := &TerraformConfigError{Dir: "/x", Err: errors.New("Error: Invalid value for variable"), Binary: "tofu"}
	msg := e.Error()
	for _, want := range []string{"OpenTofu can't plan", ".tf/.tofu files", "tofu plan fails", "OpenTofu reports:", "tofu validate in /x"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "terraform") {
		t.Errorf("an OpenTofu message should not name terraform:\n%s", msg)
	}
}
