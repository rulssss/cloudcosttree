package parser

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"
)

// Credential-free `data` lookups: both credential-free plans (the analyze
// fallback, retryPlanCredentialFree, and the pre-commit hook's offline
// plan) point the AWS provider's ec2/sts/ssm endpoints at an in-process
// mock (pkg/parser/awsmock) that answers only the lookups whose stand-in
// value prices the same as the real one: Availability Zones, Linux-only
// AMI filters, the account ID, single VPC/subnet/security group lookups
// and AWS's public AMI parameters. Everything else still fails, as before,
// and lands in DataSourceLookupError.

// pluralLookups maps each plural data source to the EC2 action it shares
// with its singular sibling: the requests are identical (checked against
// the AWS provider 6.x on 2026-12-22), but the plural one turns the result
// count into resources, so the action is never answered when the
// configuration has one.
var pluralLookups = map[string]string{
	"aws_ami_ids":         "DescribeImages",
	"aws_vpcs":            "DescribeVpcs",
	"aws_subnets":         "DescribeSubnets",
	"aws_subnet_ids":      "DescribeSubnets",
	"aws_security_groups": "DescribeSecurityGroups",
	"aws_route_tables":    "DescribeRouteTables",
}

// blockedMockActions is the set of EC2 actions the mock must not answer
// for the configuration rooted at dir: one per plural data source found in
// the root module or any module Terraform installed (modules.json under
// dataDir, the TF_DATA_DIR, ".terraform" by default). A module that can't
// be read (a .tf.json file, a parse error) blocks every shared action:
// unseen code could hold a plural lookup.
func blockedMockActions(dir, dataDir string) map[string]bool {
	blockAll := func() map[string]bool {
		out := map[string]bool{}
		for _, a := range pluralLookups {
			out[a] = true
		}
		return out
	}
	dirs, ok := configModuleDirs(dir, dataDir)
	if !ok {
		return blockAll()
	}
	bodies, ok := configModuleBodies(dirs)
	if !ok {
		return blockAll()
	}
	out := map[string]bool{}
	for _, body := range bodies {
		for _, b := range body.Blocks {
			if b.Type == "data" && len(b.Labels) > 0 {
				if action, ok := pluralLookups[b.Labels[0]]; ok {
					out[action] = true
				}
			}
		}
	}
	return out
}

// startDataSourceMock starts the mock for the configuration in dir, or
// returns nil (the plan then runs without it, as before) if it can't.
func startDataSourceMock(dir, dataDir string) *awsmock.Server {
	roots := []mockRoot{{dir: dir, dataDir: dataDir}}
	return startDataSourceMockFor(
		func() map[string]bool { return blockedMockActions(dir, dataDir) },
		func() awsmock.LookupPolicy { return lookupPolicyFor(roots) },
	)
}

// startDataSourceMockFor is startDataSourceMock with the blocked EC2
// actions and the other services' lookups computed by blocked and lookups
// (see awsmock.Config): the Terragrunt and Atmos retries plan several root
// modules against one mock.
func startDataSourceMockFor(blocked func() map[string]bool, lookups func() awsmock.LookupPolicy) *awsmock.Server {
	srv, err := awsmock.Start(awsmock.Config{
		BlockedEC2Actions: blocked,
		Lookups:           lookups,
		PublicAMIParameter: func(name string) bool {
			_, ok := platformFromPublicAMIParameter(name)
			return ok
		},
	})
	if err != nil {
		return nil
	}
	return srv
}

// mockEndpoints is the endpoints block for a provider override, "" without
// a mock.
func mockEndpoints(srv *awsmock.Server) string {
	if srv == nil {
		return ""
	}
	return srv.EndpointsBlock()
}

// standInData is what the last credential-free plan answered with
// stand-in values (see TakeStandInData).
var standInData StandInData

// StandInData describes the `data` lookups the last credential-free plan
// answered locally.
type StandInData struct {
	// Notice is one paragraph naming them, "" when there were none.
	Notice string
	// AvailabilityZoneRegions are the regions whose Availability Zone
	// list came from the embedded one: the only stand-in an account can
	// see differently, so a count built from it may differ.
	AvailabilityZoneRegions []string
}

// TakeStandInData returns and clears what the last credential-free plan
// answered locally. Unlike the credentials notice it matters on every
// tier: the estimate rests on those values. Pop semantics, same reason as
// TakeCredentialFallbackNotice.
func TakeStandInData() StandInData {
	d := standInData
	standInData = StandInData{}
	return d
}

// setStandInData records what srv answered (nothing when it answered
// nothing, or srv is nil).
func setStandInData(srv *awsmock.Server) {
	standInData = StandInData{}
	if srv == nil {
		return
	}
	standInData.Notice = describeStandIns(srv)
	for _, a := range srv.Answers() {
		if a.Kind == "availability-zones" {
			standInData.AvailabilityZoneRegions = appendUnique(standInData.AvailabilityZoneRegions, a.Region)
		}
	}
}

func describeStandIns(srv *awsmock.Server) string {
	if srv == nil {
		return ""
	}
	answers := srv.Answers()
	if len(answers) == 0 {
		return ""
	}
	regions := map[string][]string{}
	details := map[string][]string{}
	answered := map[string]bool{}
	for _, a := range answers {
		answered[a.Kind] = true
		regions[a.Kind] = appendUnique(regions[a.Kind], a.Region)
		details[a.Kind] = appendUnique(details[a.Kind], a.Detail)
	}
	var parts []string
	if r := regions["availability-zones"]; len(r) > 0 {
		parts = append(parts, i18n.N("the Availability Zones of %s (the list an account sees by default; your account may list a different set, and anything counted from it would change)", strings.Join(r, ", ")))
	}
	if d := details["ami"]; len(d) > 0 {
		parts = append(parts, i18n.N("AMI lookups by name %s (every public image these filters match is billed as Linux/UNIX)", strings.Join(d, "; ")))
	}
	if d := details["ssm-ami"]; len(d) > 0 {
		parts = append(parts, i18n.N("the public AMI parameters %s (the OS comes from the parameter's path)", strings.Join(d, ", ")))
	}
	if answered["account"] {
		parts = append(parts, i18n.N("the account ID (stand-in %s)", awsmock.AccountID))
	}
	if answered["network"] {
		parts = append(parts, i18n.N("existing VPC/subnet/security group lookups (stand-in IDs)"))
	}
	var named []string
	for _, k := range []struct{ kind, label string }{
		{awsmock.KindKMSKey, "KMS key"},
		{awsmock.KindKMSAlias, "KMS alias"},
		{awsmock.KindACMCertificate, "ACM certificate"},
		{awsmock.KindIAMRole, "IAM role"},
		{awsmock.KindIAMPolicy, "IAM policy"},
		{awsmock.KindIAMInstanceProfile, "IAM instance profile"},
		{awsmock.KindRoute53Zone, "Route 53 zone"},
		{awsmock.KindRoute53ZoneByName, "Route 53 zone"},
		{awsmock.KindSecret, "Secrets Manager secret"},
	} {
		for _, d := range details[k.kind] {
			named = append(named, k.label+" "+d)
		}
	}
	if len(named) > 0 {
		parts = append(parts, i18n.N("existing %s (stand-in ARNs and IDs; only identifiers are read from them)", strings.Join(named, ", ")))
	}
	return i18n.N("no AWS credentials, so these data lookups were answered locally with values that don't change the estimate: %s. Run with your AWS credentials to use your account's real values.", i18n.Join(parts, "; "))
}

// terraformDataDir is the TF_DATA_DIR a plan in dir uses: env's value
// (relative to dir), else dir/.terraform.
func terraformDataDir(dir string, env []string) string {
	val := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "TF_DATA_DIR=") {
			val = strings.TrimPrefix(kv, "TF_DATA_DIR=")
		}
	}
	if val == "" {
		return filepath.Join(dir, ".terraform")
	}
	if !filepath.IsAbs(val) {
		val = filepath.Join(dir, val)
	}
	return val
}

// appendUnique appends s unless it is empty or already in list, keeping
// list sorted.
func appendUnique(list []string, s string) []string {
	if s == "" {
		return list
	}
	for _, x := range list {
		if x == s {
			return list
		}
	}
	list = append(list, s)
	sort.Strings(list)
	return list
}
