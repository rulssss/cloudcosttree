package parser

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"
)

func policyFor(t *testing.T, files map[string]string) awsmock.LookupPolicy {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		writeFile(t, filepath.Join(dir, name), body)
	}
	return lookupPolicyFor([]mockRoot{{dir: dir, dataDir: filepath.Join(dir, ".terraform")}})
}

func blockedKinds(p awsmock.LookupPolicy) []string {
	var out []string
	for _, k := range awsmock.LookupKinds {
		if p.Blocked[k] {
			out = append(out, k)
		}
	}
	return out
}

// Identifiers read anywhere (an argument, a local, a count index, a
// module input) leave every kind answered, and the literal names of the
// lookups that list on the client are collected.
func TestLookupPolicyIdentifiersOnly(t *testing.T) {
	p := policyFor(t, map[string]string{"main.tf": `
data "aws_kms_alias" "db" { name = "alias/db" }
data "aws_kms_key" "db" { key_id = var.key }
data "aws_acm_certificate" "web" {
  domain      = "example.com"
  types       = ["AMAZON_ISSUED"]
  most_recent = true
}
data "aws_iam_policy" "ssm" { name = "AmazonSSMManagedInstanceCore" }
data "aws_iam_policy" "byarn" { arn = var.policy_arn }
data "aws_iam_role" "app" {
  count = 2
  name  = "app-${count.index}"
}
data "aws_route53_zone" "main" { name = "Example.com." }
data "aws_route53_zone" "internal" {
  name         = "corp.internal"
  private_zone = true
}
data "aws_route53_zone" "byid" { zone_id = var.zone }
data "aws_secretsmanager_secret" "db" { name = "db" }

locals { cert = data.aws_acm_certificate.web.arn }
resource "aws_instance" "x" {
  count                = length(var.names)
  iam_instance_profile = data.aws_iam_role.app[count.index].name
  tags = {
    a = data.aws_kms_alias.db.target_key_arn
    b = data.aws_kms_key.db.arn
    c = data.aws_route53_zone.main.zone_id
    d = data.aws_secretsmanager_secret.db.arn
    e = data.aws_iam_policy.ssm.arn
  }
  depends_on = [data.aws_route53_zone.internal]
}
module "m" {
  source = "./m"
  zone   = data.aws_route53_zone.byid.name
}
`})
	if got := blockedKinds(p); len(got) != 0 {
		t.Errorf("blocked = %v, want none", got)
	}
	if !reflect.DeepEqual(p.KMSAliases, []string{"alias/db"}) ||
		!reflect.DeepEqual(p.ACMCertificates, []awsmock.ACMCertificate{{Domain: "example.com", Type: "AMAZON_ISSUED"}}) ||
		!reflect.DeepEqual(p.IAMPolicyNames, []string{"AmazonSSMManagedInstanceCore"}) ||
		!reflect.DeepEqual(p.Route53Zones, []awsmock.Route53Zone{{Name: "example.com"}, {Name: "corp.internal", Private: true}}) {
		t.Errorf("policy = %+v", p)
	}
}

// Reading anything but an identifier, the whole object, or a name the
// mock can't see blocks that lookup kind (and only it).
func TestLookupPolicyBlocks(t *testing.T) {
	cases := []struct {
		name string
		tf   string
		want []string
	}{
		{"flag in a count", `
data "aws_kms_key" "k" { key_id = "alias/x" }
resource "aws_kms_replica_key" "r" {
  count           = data.aws_kms_key.k.multi_region ? 1 : 0
  primary_key_arn = data.aws_kms_key.k.arn
}`, []string{awsmock.KindKMSKey}},
		{"name servers counted", `
data "aws_route53_zone" "z" { name = "example.com" }
output "n" { value = length(data.aws_route53_zone.z.name_servers) }`, []string{awsmock.KindRoute53Zone, awsmock.KindRoute53ZoneByName, awsmock.KindRoute53PrivateNS}},
		{"whole object passed on", `
data "aws_iam_role" "r" { name = "x" }
module "m" {
  source = "./m"
  role   = data.aws_iam_role.r
}`, []string{awsmock.KindIAMRole}},
		{"policy document read", `
data "aws_iam_policy" "p" { name = "x" }
locals { doc = jsondecode(data.aws_iam_policy.p.policy) }`, []string{awsmock.KindIAMPolicy}},
		{"certificate body read", `
data "aws_acm_certificate" "c" { domain = "example.com" }
output "pem" { value = data.aws_acm_certificate.c.certificate }`, []string{awsmock.KindACMCertificate}},
		{"alias name from a variable", `
data "aws_kms_alias" "a" { name = var.alias }`, []string{awsmock.KindKMSAlias}},
		{"certificate filtered by tags", `
data "aws_acm_certificate" "c" {
  domain = "example.com"
  tags   = { env = "prod" }
}`, []string{awsmock.KindACMCertificate}},
		{"same domain, two types", `
data "aws_acm_certificate" "a" { domain = "example.com" }
data "aws_acm_certificate" "b" {
  domain = "example.com"
  types  = ["IMPORTED"]
}`, []string{awsmock.KindACMCertificate}},
		{"zone by name in a VPC", `
data "aws_route53_zone" "z" {
  name   = "corp.internal"
  vpc_id = "vpc-1"
}`, []string{awsmock.KindRoute53ZoneByName}},
		{"zone private flag from a variable", `
data "aws_route53_zone" "z" {
  name         = "corp.internal"
  private_zone = var.private
}`, []string{awsmock.KindRoute53ZoneByName}},
		{"session context shares GetRole", `
data "aws_caller_identity" "me" {}
data "aws_iam_session_context" "s" { arn = data.aws_caller_identity.me.arn }`, []string{awsmock.KindIAMRole}},
		{"zone list shares ListHostedZones", `
data "aws_route53_zones" "all" {}`, []string{awsmock.KindRoute53ZoneByName}},
		{"record list shares ListResourceRecordSets", `
data "aws_route53_records" "r" { zone_id = "Z1" }`, []string{awsmock.KindRoute53PrivateNS}},
		{"rotation shares DescribeSecret", `
data "aws_secretsmanager_secret_rotation" "r" { secret_id = "db" }`, []string{awsmock.KindSecret}},
		{"splat past the attribute", `
data "aws_iam_role" "r" {
  count = 2
  name  = "r${count.index}"
}
output "arns" { value = data.aws_iam_role.r[*].arn }`, []string{awsmock.KindIAMRole}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := policyFor(t, map[string]string{"main.tf": tc.tf})
			if got := blockedKinds(p); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("blocked = %v, want %v", got, tc.want)
			}
		})
	}
}

// Configuration that can't be read blocks everything: unseen code could
// read any attribute.
func TestLookupPolicyUnreadable(t *testing.T) {
	p := policyFor(t, map[string]string{"main.tf.json": `{}`})
	if got := blockedKinds(p); len(got) != len(awsmock.LookupKinds) {
		t.Errorf(".tf.json: blocked = %v, want all", got)
	}
	if got := blockedKinds(lookupPolicyFor(nil)); len(got) != len(awsmock.LookupKinds) {
		t.Errorf("no roots: blocked = %v, want all", got)
	}
}
