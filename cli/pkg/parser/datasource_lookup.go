package parser

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// FailedDataSource is one Terraform `data` block that could not be read
// because it needs a live AWS API call (DescribeAvailabilityZones,
// DescribeImages, GetCallerIdentity, ...) and no usable AWS credentials
// were available.
type FailedDataSource struct {
	Address string // full address, e.g. module.vpc.data.aws_availability_zones.available
	Type    string // e.g. aws_availability_zones
	File    string // e.g. main.tf
	Line    int
}

// DataSourceLookupError is returned by runTerraformPlan when the AWS
// provider had no usable credentials AND the credential-free fallback still
// failed because one or more `data` blocks must ask AWS for a real value
// while planning. Unlike the raw Terraform output (a wall of
// "operation error EC2: DescribeAvailabilityZones, https response error
// StatusCode: 401, RequestID: ..." per block), Error() names each failing
// block, where it is, and what to hardcode instead — written for someone
// trying the tool for the first time on their own .tf, not for someone who
// already knows how Terraform's AWS provider authenticates.
type DataSourceLookupError struct {
	AuthFailure string // the original credentials failure, one line
	Sources     []FailedDataSource
	Err         error // the fallback plan's raw error, kept for errors.Is/As
}

func (e *DataSourceLookupError) Unwrap() error { return e.Err }

// Error renders a multi-line message. Callers that print it should keep its
// line breaks (cmd/cloudcosttree's printError does).
//
// Kept bounded for a large config (a module instantiated many times, a
// for_each data block, dozens of lookups): failures are grouped by data
// source TYPE (one explanation + hint per type, not per block), each type
// lists its distinct source locations (file:line — a module used 10 times
// is still one place to edit) up to maxLocationsPerType, and with more than
// maxDetailedTypes kinds the message switches to a one-line summary of the
// kinds plus a single worked example (the fix is the same for all).
func (e *DataSourceLookupError) Error() string {
	groups := groupFailedDataSources(e.Sources)
	places := 0
	for _, g := range groups {
		places += len(g.locations)
	}

	var b strings.Builder
	noun := "data blocks in this file ask"
	if places == 1 {
		noun = "data block in this file asks"
	}
	fmt.Fprintf(&b, "this Terraform file needs AWS credentials to be planned.\n\n")
	fmt.Fprintf(&b, "Your configuration doesn't need any changes: %d %s AWS for real values while Terraform plans, and %s:\n",
		places, noun, authFailureReason(e.AuthFailure))
	if len(groups) <= maxDetailedTypes {
		for _, g := range groups {
			writeDataSourceGroup(&b, "\n  data."+g.typ+": ", g)
		}
	} else {
		// Many kinds of lookups: name them all on one line, then walk
		// through a single example — the fix is the same for every one.
		var names []string
		for i, g := range groups {
			if i == maxNamedTypes {
				names = append(names, fmt.Sprintf("and %d more", len(groups)-maxNamedTypes))
				break
			}
			name := "data." + g.typ
			if n := len(g.locations); n > 1 {
				name += fmt.Sprintf(" (x%d)", n)
			}
			names = append(names, name)
		}
		fmt.Fprintf(&b, "\n  %s\n", strings.Join(names, ", "))
		writeDataSourceGroup(&b, "\nFor example, data."+groups[0].typ+": ", groups[0])
	}
	// Credentials first and "works as-is" stated outright: with valid keys
	// these data blocks just read their values and the file is analyzed
	// unchanged. Hardcoding is only ever the no-credentials path, never a
	// requirement -- the old wording listed it first and read as one.
	b.WriteString("\nHow to continue:\n")
	b.WriteString("  1. Run with your AWS credentials (AWS_PROFILE, or AWS_ACCESS_KEY_ID + AWS_SECRET_ACCESS_KEY). It works as-is, no changes to your .tf files. Terraform only reads these values; nothing in your account is created or changed.\n")
	b.WriteString("  2. No credentials at hand and the stack is already deployed? Analyze its .tfstate file instead, which needs no AWS account.\n")
	b.WriteString("  3. Only if you want to analyze without any credentials: replace those data blocks with fixed values (as shown above).")
	return b.String()
}

// authFailureReason turns the AWS SDK's raw credential failure into a
// short plain-language clause ("no AWS credentials were found", ...). An
// unrecognized failure keeps its raw text so nothing is hidden.
func authFailureReason(raw string) string {
	switch {
	case raw == offlineAuthFailure:
		return "this offline check (the pre-commit hook) runs without AWS credentials by design; run it with --live, or analyze the directory directly with your credentials"
	case strings.Contains(raw, "No valid credential sources found"):
		return "no AWS credentials were found on this machine"
	case strings.Contains(raw, "failed to get shared config profile"):
		if i := strings.LastIndex(raw, "failed to get shared config profile, "); i != -1 {
			name := strings.TrimSpace(raw[i+len("failed to get shared config profile, "):])
			if j := strings.IndexAny(name, " \n"); j != -1 {
				name = name[:j]
			}
			if name != "" {
				return fmt.Sprintf("the AWS profile %q doesn't exist in ~/.aws/config or ~/.aws/credentials", name)
			}
		}
		return "the configured AWS profile doesn't exist"
	case strings.Contains(raw, "ExpiredToken") || strings.Contains(raw, "expired"):
		return "the AWS credentials found have expired (refresh them, e.g. aws sso login)"
	case strings.Contains(raw, "InvalidClientTokenId") || strings.Contains(raw, "security token included in the request is invalid") || strings.Contains(raw, "SignatureDoesNotMatch"):
		return "the AWS credentials found are invalid"
	case strings.Contains(raw, "Cannot assume IAM Role with web identity"):
		return "the provider's assume_role_with_web_identity role couldn't be assumed here (no usable web-identity token on this machine)"
	case strings.Contains(raw, "Cannot assume IAM Role"):
		return "the provider's assume_role role couldn't be assumed with the AWS credentials on this machine"
	default:
		return "the AWS credentials could not be used (" + raw + ")"
	}
}

const (
	maxDetailedTypes    = 3 // more kinds than this → one-line summary + a single example
	maxNamedTypes       = 6 // kinds named in that one-line summary
	maxLocationsPerType = 3
)

// writeDataSourceGroup writes one type's explanation, its (capped)
// locations and the hardcode hint.
func writeDataSourceGroup(b *strings.Builder, head string, g dataSourceGroup) {
	h := dataSourceHint(g.typ)
	locs := g.locations
	more := ""
	if len(locs) > maxLocationsPerType {
		more = fmt.Sprintf(" (+%d more)", len(locs)-maxLocationsPerType)
		locs = locs[:maxLocationsPerType]
	}
	fmt.Fprintf(b, "%s%s\n    at %s%s\n    fixed value for option 3: %s\n", head, h.what, strings.Join(locs, ", "), more, h.example)
}

type dataSourceGroup struct {
	typ       string
	locations []string // distinct "file:line", in first-seen order
}

// groupFailedDataSources groups by type in first-seen order, collapsing
// every instance of the same source block (module instances, for_each/
// count keys) into one file:line location.
func groupFailedDataSources(sources []FailedDataSource) []dataSourceGroup {
	var groups []dataSourceGroup
	index := map[string]int{}
	seenLoc := map[string]bool{}
	for _, s := range sources {
		i, ok := index[s.Type]
		if !ok {
			i = len(groups)
			index[s.Type] = i
			groups = append(groups, dataSourceGroup{typ: s.Type})
		}
		loc := s.Address
		if s.File != "" {
			loc = fmt.Sprintf("%s:%d", s.File, s.Line)
		}
		if key := s.Type + "\x00" + loc; !seenLoc[key] {
			seenLoc[key] = true
			groups[i].locations = append(groups[i].locations, loc)
		}
	}
	return groups
}

type dataHint struct{ what, example string }

// dataSourceHints covers the AWS data sources confirmed (2026-11-28, AWS
// provider v6, fake credentials) to fail without real credentials. Data
// sources that resolve locally (aws_region, aws_partition,
// aws_iam_policy_document, aws_arn, aws_default_tags,
// aws_elb_service_account, aws_ip_ranges) never reach this error, so
// they need no entry. Anything not listed falls back to a generic hint.
var dataSourceHints = map[string]dataHint{
	"aws_availability_zones":            {"looks up the Availability Zones of your region", `["us-east-1a", "us-east-1b"] (your region's zone names)`},
	"aws_availability_zone":             {"looks up one Availability Zone", `"us-east-1a"`},
	"aws_ami":                           {"looks up an AMI ID", `"ami-0123456789abcdef0" (the AMI you deploy)`},
	"aws_caller_identity":               {"looks up your AWS account ID", `"123456789012" (your account ID)`},
	"aws_vpc":                           {"looks up an existing VPC", `"vpc-0123456789abcdef0" (the VPC ID)`},
	"aws_subnet":                        {"looks up an existing subnet", `"subnet-0123456789abcdef0" (the subnet ID)`},
	"aws_subnets":                       {"looks up existing subnet IDs", `["subnet-0123456789abcdef0", "subnet-0fedcba9876543210"]`},
	"aws_security_group":                {"looks up an existing security group", `"sg-0123456789abcdef0" (the security group ID)`},
	"aws_security_groups":               {"looks up existing security group IDs", `["sg-0123456789abcdef0"]`},
	"aws_ssm_parameter":                 {"reads an SSM Parameter Store value", `the parameter's value, or a placeholder (don't paste real secrets)`},
	"aws_secretsmanager_secret":         {"looks up a Secrets Manager secret", `"arn:aws:secretsmanager:us-east-1:123456789012:secret:name" (the secret ARN)`},
	"aws_secretsmanager_secret_version": {"reads a Secrets Manager secret value", `a placeholder string (don't paste real secrets)`},
	"aws_route53_zone":                  {"looks up a Route 53 hosted zone", `"Z0123456789ABCDEFGHIJ" (the hosted zone ID)`},
	"aws_acm_certificate":               {"looks up an ACM certificate", `"arn:aws:acm:us-east-1:123456789012:certificate/..." (the certificate ARN)`},
	"aws_kms_alias":                     {"looks up a KMS key alias", `"arn:aws:kms:us-east-1:123456789012:key/..." (the key ARN)`},
	"aws_kms_key":                       {"looks up a KMS key", `"arn:aws:kms:us-east-1:123456789012:key/..." (the key ARN)`},
	"aws_iam_role":                      {"looks up an existing IAM role", `"arn:aws:iam::123456789012:role/name" (the role ARN)`},
	"aws_iam_policy":                    {"looks up an existing IAM policy", `"arn:aws:iam::123456789012:policy/name" (the policy ARN)`},
	"aws_eks_cluster":                   {"looks up an existing EKS cluster", `the cluster attribute you use (endpoint, version, ...)`},
	"aws_lb":                            {"looks up an existing load balancer", `the load balancer ARN or DNS name you use`},
	"aws_s3_bucket":                     {"looks up an existing S3 bucket", `the bucket name or ARN you use`},
	"aws_ec2_instance_type":             {"looks up an instance type's specs", `the spec you use (e.g. default_vcpus = 2)`},
}

func dataSourceHint(typ string) dataHint {
	if h, ok := dataSourceHints[typ]; ok {
		return h
	}
	return dataHint{"reads a value from your AWS account", "the literal value each reference to it should resolve to"}
}

// failedDataSourceRE matches Terraform's per-diagnostic location block:
//
//	with data.aws_availability_zones.available,
//	on main.tf line 4, in data "aws_availability_zones" "available":
//
// Module-nested (module.vpc.data....) and for_each/count instance
// (data.aws_ami.x["k"]) addresses are covered.
var failedDataSourceRE = regexp.MustCompile(`with ((?:module\.\S+?\.)?data\.([A-Za-z0-9_-]+)\.[^\s,]+),\s*\n\s*on (.+?) line (\d+)`)

// parseFailedDataSources pulls every failing `data` block out of a
// Terraform plan's error output, deduplicated by address, in output order.
func parseFailedDataSources(output string) []FailedDataSource {
	var out []FailedDataSource
	seen := map[string]bool{}
	for _, m := range failedDataSourceRE.FindAllStringSubmatch(output, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		line, _ := strconv.Atoi(m[4])
		out = append(out, FailedDataSource{Address: m[1], Type: m[2], File: m[3], Line: line})
	}
	return out
}
