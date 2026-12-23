package awsmock

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func allowAll(p LookupPolicy) Config {
	if p.Blocked == nil {
		p.Blocked = map[string]bool{}
	}
	return Config{Lookups: func() LookupPolicy { return p }}
}

func get(t *testing.T, s *Server, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.URL()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential=cloudcosttree-fallback/20261222/us-east-1/route53/aws4_request, SignedHeaders=host, Signature=x")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func decode(t *testing.T, body string) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return out
}

// With no Lookups function, or with a kind blocked, every lookup gets the
// rejection AWS gives throwaway keys.
func TestLookupsBlockedByDefault(t *testing.T) {
	s := startTest(t, Config{})
	if code, _ := call(t, s, "/kms", "us-east-1", "TrentService.DescribeKey", `{"KeyId":"alias/db"}`); code != 400 {
		t.Errorf("KMS without a policy: %d", code)
	}
	if code, _ := call(t, s, "/secretsmanager", "us-east-1", "secretsmanager.DescribeSecret", `{"SecretId":"db"}`); code != 400 {
		t.Errorf("Secrets Manager without a policy: %d", code)
	}
	if code, _ := call(t, s, "/iam", "us-east-1", "", form("Action", "GetRole", "RoleName", "app")); code != 403 {
		t.Errorf("IAM without a policy: %d", code)
	}
	if code, _ := get(t, s, "/route53/2013-04-01/hostedzone/Z123"); code != 403 {
		t.Errorf("Route 53 without a policy: %d", code)
	}

	blocked := startTest(t, allowAll(LookupPolicy{Blocked: map[string]bool{KindIAMRole: true}}))
	if code, _ := call(t, blocked, "/iam", "us-east-1", "", form("Action", "GetRole", "RoleName", "app")); code != 403 {
		t.Errorf("blocked GetRole: %d", code)
	}
	if code, _ := call(t, blocked, "/iam", "us-east-1", "", form("Action", "GetInstanceProfile", "InstanceProfileName", "app")); code != 200 {
		t.Errorf("GetInstanceProfile with only roles blocked: %d", code)
	}
}

// An alias lookup lists the aliases the configuration names and then
// describes the key through the alias: the key it gets is the alias's
// target.
func TestKMSAliasAndKey(t *testing.T) {
	s := startTest(t, allowAll(LookupPolicy{KMSAliases: []string{"alias/db"}}))
	code, body := call(t, s, "/kms", "eu-west-1", "TrentService.ListAliases", `{}`)
	if code != 200 {
		t.Fatalf("ListAliases: %d %s", code, body)
	}
	aliases := decode(t, body)["Aliases"].([]interface{})
	if len(aliases) != 1 {
		t.Fatalf("aliases = %v", aliases)
	}
	alias := aliases[0].(map[string]interface{})
	if alias["AliasName"] != "alias/db" || alias["AliasArn"] != "arn:aws:kms:eu-west-1:123456789012:alias/db" {
		t.Errorf("alias = %v", alias)
	}
	_, body = call(t, s, "/kms", "eu-west-1", "TrentService.DescribeKey", `{"KeyId":"alias/db"}`)
	meta := decode(t, body)["KeyMetadata"].(map[string]interface{})
	if meta["KeyId"] != alias["TargetKeyId"] || meta["Arn"] != "arn:aws:kms:eu-west-1:123456789012:key/"+meta["KeyId"].(string) {
		t.Errorf("key through the alias = %v, alias target %v", meta, alias["TargetKeyId"])
	}
	if meta["Enabled"] != true || meta["MultiRegion"] != false || meta["KeyManager"] != "CUSTOMER" {
		t.Errorf("key flags = %v", meta)
	}

	// A key ARN is echoed: its account and Region are the request's.
	arn := "arn:aws:kms:us-west-2:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab"
	_, body = call(t, s, "/kms", "us-east-1", "TrentService.DescribeKey", `{"KeyId":"`+arn+`"}`)
	meta = decode(t, body)["KeyMetadata"].(map[string]interface{})
	if meta["Arn"] != arn || meta["KeyId"] != "1234abcd-12ab-34cd-56ef-1234567890ab" || meta["AWSAccountId"] != "111122223333" {
		t.Errorf("key by ARN = %v", meta)
	}
	_, body = call(t, s, "/kms", "us-east-1", "TrentService.DescribeKey", `{"KeyId":"alias/aws/rds"}`)
	if decode(t, body)["KeyMetadata"].(map[string]interface{})["KeyManager"] != "AWS" {
		t.Errorf("alias/aws/rds is not an AWS managed key: %s", body)
	}
	if code, _ := call(t, s, "/kms", "us-east-1", "TrentService.Decrypt", `{}`); code != 400 {
		t.Errorf("Decrypt answered: %d", code)
	}
}

// One certificate per named domain, with the status and key type the
// request filters on; DescribeCertificate finds it again by ARN.
func TestACMCertificate(t *testing.T) {
	s := startTest(t, allowAll(LookupPolicy{ACMCertificates: []ACMCertificate{{Domain: "example.com"}, {Domain: "*.internal.example", Type: "PRIVATE"}}}))
	_, body := call(t, s, "/acm", "us-east-1", "CertificateManager.ListCertificates", `{"CertificateStatuses":["ISSUED"],"Includes":{"keyTypes":["EC_prime256v1"]}}`)
	list := decode(t, body)["CertificateSummaryList"].([]interface{})
	if len(list) != 2 {
		t.Fatalf("list = %v", list)
	}
	first := list[0].(map[string]interface{})
	if first["DomainName"] != "example.com" || first["Status"] != "ISSUED" || first["KeyAlgorithm"] != "EC_prime256v1" || first["Type"] != "AMAZON_ISSUED" {
		t.Errorf("certificate = %v", first)
	}
	if list[1].(map[string]interface{})["Type"] != "PRIVATE" {
		t.Errorf("typed certificate = %v", list[1])
	}
	code, body := call(t, s, "/acm", "us-east-1", "CertificateManager.DescribeCertificate", `{"CertificateArn":"`+first["CertificateArn"].(string)+`"}`)
	if code != 200 || decode(t, body)["Certificate"].(map[string]interface{})["DomainName"] != "example.com" {
		t.Errorf("DescribeCertificate: %d %s", code, body)
	}
	// The provider lists the tags of the certificate it found (its tags
	// attribute), filter or not: none.
	if code, body := call(t, s, "/acm", "us-east-1", "CertificateManager.ListTagsForCertificate", `{"CertificateArn":"`+first["CertificateArn"].(string)+`"}`); code != 200 || body != "{\"Tags\":[]}\n" {
		t.Errorf("ListTagsForCertificate: %d %q", code, body)
	}
	if code, _ := call(t, s, "/acm", "us-east-1", "CertificateManager.DescribeCertificate", `{"CertificateArn":"arn:aws:acm:us-east-1:1:certificate/x"}`); code != 400 {
		t.Errorf("an unknown certificate was described: %d", code)
	}
	if got := s.Answers(); len(got) != 1 || got[0].Kind != KindACMCertificate || got[0].Detail != "example.com" {
		t.Errorf("answers = %+v", got)
	}
}

func TestIAMLookups(t *testing.T) {
	s := startTest(t, allowAll(LookupPolicy{IAMPolicyNames: []string{"AppRead"}}))
	code, body := call(t, s, "/iam", "us-east-1", "", form("Action", "GetRole", "RoleName", "app"))
	if code != 200 || !strings.Contains(body, "<Arn>arn:aws:iam::123456789012:role/app</Arn>") || !strings.Contains(body, "<GetRoleResponse") {
		t.Errorf("GetRole: %d %s", code, body)
	}
	_, body = call(t, s, "/iam", "cn-north-1", "", form("Action", "GetInstanceProfile", "InstanceProfileName", "app"))
	if !strings.Contains(body, "<Arn>arn:aws-cn:iam::123456789012:instance-profile/app</Arn>") || !strings.Contains(body, "<RoleName>app</RoleName>") {
		t.Errorf("GetInstanceProfile in the China partition: %s", body)
	}
	_, body = call(t, s, "/iam", "us-east-1", "", form("Action", "ListPolicies", "PathPrefix", "/team/"))
	if !strings.Contains(body, "<Arn>arn:aws:iam::123456789012:policy/team/AppRead</Arn>") || !strings.Contains(body, "<Path>/team/</Path>") {
		t.Errorf("ListPolicies: %s", body)
	}
	_, body = call(t, s, "/iam", "us-east-1", "", form("Action", "GetPolicy", "PolicyArn", "arn:aws:iam::aws:policy/service-role/AmazonSSMRoleForInstancesQuickSetup"))
	if !strings.Contains(body, "<PolicyName>AmazonSSMRoleForInstancesQuickSetup</PolicyName>") || !strings.Contains(body, "<Path>/service-role/</Path>") {
		t.Errorf("GetPolicy: %s", body)
	}
	_, body = call(t, s, "/iam", "us-east-1", "", form("Action", "GetPolicyVersion", "PolicyArn", "arn:aws:iam::aws:policy/X", "VersionId", "v1"))
	if !strings.Contains(body, "<Document>%7B%22Version%22") {
		t.Errorf("GetPolicyVersion: %s", body)
	}
	if code, _ := call(t, s, "/iam", "us-east-1", "", form("Action", "GetUser", "UserName", "x")); code != 403 {
		t.Errorf("GetUser answered: %d", code)
	}
}

func TestRoute53Zones(t *testing.T) {
	s := startTest(t, allowAll(LookupPolicy{Route53Zones: []Route53Zone{{Name: "example.com"}, {Name: "corp.internal", Private: true}}}))
	code, body := get(t, s, "/route53/2013-04-01/hostedzone?maxitems=100")
	if code != 200 || !strings.Contains(body, "<Name>example.com.</Name>") || !strings.Contains(body, "<PrivateZone>true</PrivateZone>") {
		t.Fatalf("ListHostedZones: %d %s", code, body)
	}
	public := namedZone(Route53Zone{Name: "example.com"})
	id := strings.TrimPrefix(public.Id, "/hostedzone/")
	if _, body := get(t, s, "/route53/2013-04-01/hostedzone/"+id); !strings.Contains(body, "<NameServer>ns-0.awsdns-00.com</NameServer>") || !strings.Contains(body, "<Name>example.com.</Name>") {
		t.Errorf("GetHostedZone of a named zone: %s", body)
	}
	private := strings.TrimPrefix(namedZone(Route53Zone{Name: "corp.internal", Private: true}).Id, "/hostedzone/")
	if code, body := get(t, s, "/route53/2013-04-01/hostedzone/"+private+"/rrset?name=corp.internal.&type=NS"); code != 200 || !strings.Contains(body, "<Type>NS</Type>") {
		t.Errorf("private zone NS: %d %s", code, body)
	}
	if code, _ := get(t, s, "/route53/2013-04-01/hostedzone/"+private+"/rrset?name=corp.internal.&type=A"); code != 403 {
		t.Errorf("a non-NS record set was listed: %d", code)
	}
	if code, body := get(t, s, "/route53/2013-04-01/tags/hostedzone/"+id); code != 200 || !strings.Contains(body, "<ResourceId>"+id+"</ResourceId>") {
		t.Errorf("tags: %d %s", code, body)
	}
	// By zone_id: any ID, a placeholder name.
	if code, body := get(t, s, "/route53/2013-04-01/hostedzone/Z0ABC"); code != 200 || !strings.Contains(body, "<Id>/hostedzone/Z0ABC</Id>") {
		t.Errorf("GetHostedZone by ID: %d %s", code, body)
	}

	byNameBlocked := startTest(t, allowAll(LookupPolicy{Blocked: map[string]bool{KindRoute53ZoneByName: true}, Route53Zones: []Route53Zone{{Name: "example.com"}}}))
	if code, _ := get(t, byNameBlocked, "/route53/2013-04-01/hostedzone"); code != 403 {
		t.Errorf("ListHostedZones with by-name blocked: %d", code)
	}
}

func TestSecretsManagerSecret(t *testing.T) {
	s := startTest(t, allowAll(LookupPolicy{}))
	_, body := call(t, s, "/secretsmanager", "eu-central-1", "secretsmanager.DescribeSecret", `{"SecretId":"db-password"}`)
	got := decode(t, body)
	arn, _ := got["ARN"].(string)
	if got["Name"] != "db-password" || !strings.HasPrefix(arn, "arn:aws:secretsmanager:eu-central-1:123456789012:secret:db-password-") || len(arn) != len("arn:aws:secretsmanager:eu-central-1:123456789012:secret:db-password-")+6 {
		t.Errorf("DescribeSecret = %v", got)
	}
	real := "arn:aws:secretsmanager:us-east-1:111122223333:secret:prod/db-AbCdEf"
	_, body = call(t, s, "/secretsmanager", "us-east-1", "secretsmanager.DescribeSecret", `{"SecretId":"`+real+`"}`)
	if got := decode(t, body); got["ARN"] != real || got["Name"] != "prod/db" {
		t.Errorf("DescribeSecret by ARN = %v", got)
	}
	if code, _ := call(t, s, "/secretsmanager", "us-east-1", "secretsmanager.GetSecretValue", `{"SecretId":"db"}`); code != 400 {
		t.Errorf("GetSecretValue answered: %d", code)
	}
}

func TestEndpointsBlockCoversEveryService(t *testing.T) {
	s := startTest(t, Config{})
	block := s.EndpointsBlock()
	for _, svc := range []string{"ec2", "sts", "ssm", "kms", "acm", "iam", "route53", "secretsmanager"} {
		if !strings.Contains(block, "    "+svc+" = \""+s.URL()+"/"+svc+"\"") {
			t.Errorf("endpoints block lacks %s:\n%s", svc, block)
		}
	}
}
