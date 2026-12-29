package awsmock

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
)

func startTest(t *testing.T, cfg Config) *Server {
	t.Helper()
	s, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// call posts an AWS request the way the provider does, region in the SigV4
// credential scope. path is "/ec2", "/ec2/" (SDK v1), "/sts" or "/ssm".
func call(t *testing.T, s *Server, path, region, target, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, s.URL()+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential=cloudcosttree-fallback/20261222/"+region+"/ec2/aws4_request, SignedHeaders=host, Signature=x")
	if target != "" {
		req.Header.Set("X-Amz-Target", target)
		req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	} else {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func form(kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	v.Set("Version", "2016-11-15")
	return v.Encode()
}

func images(t *testing.T, s *Server, region string, kv ...string) (int, string) {
	return call(t, s, "/ec2", region, "", form(append([]string{"Action", "DescribeImages", "IncludeDeprecated", "false"}, kv...)...))
}

// The requests below are the ones the AWS provider 6.x sent for the data
// blocks in testdata/datamock (logged 2026-12-22).

func TestImagesAnswersOnlyLinuxFamilies(t *testing.T) {
	s := startTest(t, Config{})
	answered := []struct {
		name  string
		owner string
		arch  string
	}{
		{"al2023-ami-*-x86_64", "amazon", "x86_64"},
		{"al2023-ami-2023.*-arm64", "amazon", "arm64"},
		{"amzn2-ami-hvm-*-x86_64-gp2", "amazon", "x86_64"},
		{"amzn2-ami-kernel-5.10-hvm-*", "137112412989", ""},
		{"amzn2-ami-ecs-hvm-*", "591542846629", ""},
		{"amzn-ami-*", "591542846629", ""},
		{"bottlerocket-aws-k8s-1.31-x86_64-*", "amazon", "x86_64"},
		{"ubuntu/images/hvm-ssd/ubuntu-jammy-22.04-amd64-server-*", "099720109477", "x86_64"},
		{"ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-arm64-server-*", "099720109477", "arm64"},
	}
	for _, c := range answered {
		code, body := images(t, s, "us-east-1", "Owner.1", c.owner, "Filter.1.Name", "name", "Filter.1.Value.1", c.name)
		if code != 200 {
			t.Errorf("%s (owner %s): status %d, want 200: %s", c.name, c.owner, code, body)
			continue
		}
		for _, want := range []string{"<usageOperation>RunInstances</usageOperation>", "<platformDetails>Linux/UNIX</platformDetails>", "<imageId>ami-0"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: response lacks %s:\n%s", c.name, want, body)
			}
		}
		if c.arch != "" && !strings.Contains(body, "<architecture>"+c.arch+"</architecture>") {
			t.Errorf("%s: want architecture %s:\n%s", c.name, c.arch, body)
		}
	}

	refused := []struct {
		why string
		kv  []string
	}{
		{"Windows", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "Windows_Server-2022-English-Full-Base-*"}},
		{"Ubuntu Pro", []string{"Owner.1", "099720109477", "Filter.1.Name", "name", "Filter.1.Value.1", "ubuntu-pro-server/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-pro-server-*"}},
		{"SQL inside a family prefix", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "amzn2-ami-*-SQL_2019*"}},
		{"broader than the prefix", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "amzn2-*"}},
		{"leading wildcard", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "*al2023-ami-*"}},
		{"own account", []string{"Owner.1", "self", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-*"}},
		{"marketplace", []string{"Owner.1", "aws-marketplace", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-*"}},
		{"Ubuntu name from Amazon", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "ubuntu/images/*"}},
		{"no owners", []string{"Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-*"}},
		{"no name filter", []string{"Owner.1", "amazon"}},
		{"by image ID", []string{"ImageId.1", "ami-0123456789abcdef0"}},
		{"unknown filter", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-*", "Filter.2.Name", "platform", "Filter.2.Value.1", "windows"}},
		{"paravirtual", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "amzn-ami-*", "Filter.2.Name", "virtualization-type", "Filter.2.Value.1", "paravirtual"}},
		{"two families", []string{"Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-*", "Filter.1.Value.2", "bottlerocket-*"}},
	}
	for _, c := range refused {
		code, body := images(t, s, "us-east-1", c.kv...)
		if code != 401 || !strings.Contains(body, "AuthFailure") {
			t.Errorf("%s: status %d, want 401 AuthFailure: %s", c.why, code, body)
		}
	}
}

// Amazon publishes from different accounts per region, so an account ID only
// finds images in its own ones (read from AWS on 2026-12-29).
func TestImageOwnersPerRegion(t *testing.T) {
	s := startTest(t, Config{})
	for _, c := range []struct {
		region, name string
		owners       []string
		wantOwner    string // "" = left to AWS
	}{
		{"us-east-1", "al2023-ami-*", []string{"amazon"}, "ANY"},
		{"us-east-1", "al2023-ami-2023*", []string{"amazon"}, "137112412989"},
		{"us-east-1", "amzn-ami-*", []string{"amazon"}, "591542846629"},
		{"us-east-1", "amzn2-ami-*", []string{"137112412989"}, "137112412989"},
		{"us-east-1", "amzn2-ami-*", []string{"591542846629"}, "591542846629"},
		{"us-east-1", "al2023-ami-ecs-hvm-*", []string{"137112412989"}, ""},
		{"us-east-1", "al2023-ami-2023*", []string{"591542846629"}, ""},
		{"us-east-1", "amzn-ami-*", []string{"137112412989"}, ""},
		{"af-south-1", "al2023-ami-2023*", []string{"amazon"}, "210953353124"},
		{"af-south-1", "al2023-ami-2023*", []string{"210953353124"}, "210953353124"},
		{"af-south-1", "al2023-ami-ecs-hvm-*", []string{"640558152053"}, "640558152053"},
		{"af-south-1", "al2023-ami-2023*", []string{"137112412989"}, ""},
		{"af-south-1", "al2023-ami-2023*", []string{"137112412989", "210953353124"}, "210953353124"},
		{"af-south-1", "al2023-ami-2023*", []string{"210953353124", "111122223333"}, ""},
		{"us-east-1", "bottlerocket-aws-k8s-1.31-x86_64-*", []string{"092701018921"}, "092701018921"},
		{"us-west-2", "bottlerocket-aws-k8s-1.31-x86_64-*", []string{"651937483462"}, "651937483462"},
		{"us-west-2", "bottlerocket-aws-k8s-1.31-x86_64-*", []string{"092701018921"}, ""},
		{"us-west-2", "bottlerocket-aws-k8s-1.31-x86_64-*", []string{"137112412989"}, ""},
		{"sa-west-1", "ubuntu/images/*", []string{"099720109477"}, "099720109477"},
		// Not read from AWS: only the alias is safe.
		{"me-south-1", "al2023-ami-2023*", []string{"amazon"}, standInAMIOwner},
		{"me-south-1", "al2023-ami-2023*", []string{"137112412989"}, ""},
		{"me-south-1", "al2023-ami-2023*", []string{""}, ""},
	} {
		kv := []string{"Filter.1.Name", "name", "Filter.1.Value.1", c.name}
		for i, o := range c.owners {
			kv = append(kv, fmt.Sprintf("Owner.%d", i+1), o)
		}
		code, body := images(t, s, c.region, kv...)
		if c.wantOwner == "" {
			if code != 401 {
				t.Errorf("%s %s %v: status %d, want 401: %s", c.region, c.name, c.owners, code, body)
			}
			continue
		}
		if code != 200 || (c.wantOwner != "ANY" && !strings.Contains(body, "<imageOwnerId>"+c.wantOwner+"</imageOwnerId>")) {
			t.Errorf("%s %s %v: status %d, want owner %s: %s", c.region, c.name, c.owners, code, c.wantOwner, body)
		}
	}

	// owners and an owner-id filter narrow each other.
	if code, _ := images(t, s, "af-south-1", "Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-2023*",
		"Filter.2.Name", "owner-id", "Filter.2.Value.1", "137112412989"); code != 401 {
		t.Errorf("another region's owner-id: status %d, want 401", code)
	}
}

// Every region with a zone list has its accounts, except the one that
// didn't answer.
func TestAMIOwnersCoverTheRegions(t *testing.T) {
	var zones map[string]json.RawMessage
	b, err := os.ReadFile("availability_zones.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &zones); err != nil {
		t.Fatal(err)
	}
	account := regexp.MustCompile(`^[0-9]{12}$`)
	for r := range zones {
		o, ok := amiOwnersByRegion()[r]
		if r == "me-south-1" {
			if ok {
				t.Error("me-south-1 has accounts now: update the comments and the README")
			}
			continue
		}
		for _, id := range []string{o.amazonLinux, o.ecs, o.bottlerocket} {
			if !account.MatchString(id) {
				t.Errorf("%s: account %q", r, id)
			}
		}
	}
}

// The provider applies name_regex after the call: the stand-in takes the
// newest real name the filter matches, so a regex written against real
// names still matches.
func TestImageNameIsARealMatchingName(t *testing.T) {
	s := startTest(t, Config{})
	_, body := images(t, s, "us-east-1", "Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-2023.*-x86_64")
	if !strings.Contains(body, "<name>al2023-ami-2023.12.20261219.0-kernel-6.18-x86_64</name>") {
		t.Errorf("want the newest real al2023 x86_64 name:\n%s", body)
	}
	_, again := images(t, s, "us-east-1", "Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-2023.*-x86_64")
	if body[strings.Index(body, "<imageId>"):strings.Index(body, "</imageId>")] != again[strings.Index(again, "<imageId>"):strings.Index(again, "</imageId>")] {
		t.Error("the same lookup must get the same stand-in ID")
	}
}

func azNames(body string) []string {
	var out []string
	for _, part := range strings.Split(body, "<zoneName>")[1:] {
		out = append(out, part[:strings.Index(part, "<")])
	}
	return out
}

// Expected lists are DescribeAvailabilityZones' own output on 2026-12-22.
func TestAvailabilityZones(t *testing.T) {
	s := startTest(t, Config{})
	az := func(region string, kv ...string) (int, []string) {
		code, body := call(t, s, "/ec2", region, "", form(append([]string{"Action", "DescribeAvailabilityZones"}, kv...)...))
		return code, azNames(body)
	}
	cases := []struct {
		region string
		kv     []string
		want   string
	}{
		{"us-east-1", []string{"Filter.1.Name", "state", "Filter.1.Value.1", "available"}, "us-east-1a us-east-1b us-east-1c us-east-1d us-east-1e us-east-1f"},
		{"us-west-1", nil, "us-west-1a us-west-1c"},
		{"ap-northeast-1", []string{"Filter.1.Name", "opt-in-status", "Filter.1.Value.1", "opt-in-not-required"}, "ap-northeast-1a ap-northeast-1c ap-northeast-1d"},
		{"eu-west-1", nil, "eu-west-1a eu-west-1b eu-west-1c"},
		{"us-west-2", []string{"ZoneName.1", "us-west-2a"}, "us-west-2a"},
		// From the public global-infrastructure SSM parameters.
		{"me-south-1", nil, "me-south-1a me-south-1b me-south-1c"},
		{"ap-east-1", []string{"Filter.1.Name", "state", "Filter.1.Value.1", "available"}, "ap-east-1a ap-east-1b ap-east-1c"},
		{"sa-west-1", []string{"ZoneId.1", "saw1-az2"}, "sa-west-1b"},
	}
	for _, c := range cases {
		code, got := az(c.region, c.kv...)
		if code != 200 || strings.Join(got, " ") != c.want {
			t.Errorf("%s %v: status %d, zones %v, want %s", c.region, c.kv, code, got, c.want)
		}
	}
	if _, got := az("us-east-1", "AllAvailabilityZones", "true"); len(got) != 21 {
		t.Errorf("us-east-1 with every zone: %d zones, want 21 (6 AZs + 15 Local Zones)", len(got))
	}
	for _, c := range []struct {
		region string
		kv     []string
	}{
		{"ap-east-1", []string{"AllAvailabilityZones", "true"}}, // no Local Zone data
		{"eu-isoe-west-1", nil},                                 // no embedded list
		{"us-east-1", []string{"Filter.1.Name", "message", "Filter.1.Value.1", "x"}},
		{"us-east-1", []string{"ZoneName.1", "us-east-1z"}},
	} {
		if code, _ := az(c.region, c.kv...); code != 401 {
			t.Errorf("%s %v: status %d, want 401", c.region, c.kv, code)
		}
	}
}

func TestBlockedActionsAndSDKv1Path(t *testing.T) {
	calls := 0
	s := startTest(t, Config{BlockedEC2Actions: func() map[string]bool { calls++; return map[string]bool{"DescribeSubnets": true} }})
	if code, _ := call(t, s, "/ec2/", "us-west-2", "", form("Action", "DescribeSubnets", "Filter.1.Name", "vpc-id", "Filter.1.Value.1", "vpc-1")); code != 401 {
		t.Errorf("blocked DescribeSubnets: status %d, want 401", code)
	}
	code, body := call(t, s, "/ec2/", "us-west-2", "", form("Action", "DescribeVpcs", "Filter.1.Name", "isDefault", "Filter.1.Value.1", "true"))
	if code != 200 || !strings.Contains(body, "<isDefault>true</isDefault>") || !strings.Contains(body, "<cidrBlock>172.31.0.0/16</cidrBlock>") {
		t.Errorf("default VPC on the SDK v1 path: %d %s", code, body)
	}
	if calls != 1 {
		t.Errorf("BlockedEC2Actions called %d times, want once", calls)
	}
}

func TestSingleNetworkLookups(t *testing.T) {
	s := startTest(t, Config{})
	code, body := call(t, s, "/ec2", "us-west-2", "", form("Action", "DescribeSubnets",
		"Filter.1.Name", "availabilityZone", "Filter.1.Value.1", "us-west-2a",
		"Filter.2.Name", "defaultForAz", "Filter.2.Value.1", "true",
		"Filter.3.Name", "vpc-id", "Filter.3.Value.1", "vpc-123"))
	for _, want := range []string{"<availabilityZone>us-west-2a</availabilityZone>", "<vpcId>vpc-123</vpcId>", "<defaultForAz>true</defaultForAz>"} {
		if code != 200 || !strings.Contains(body, want) {
			t.Errorf("subnet: %d, lacks %s: %s", code, want, body)
		}
	}
	code, body = call(t, s, "/ec2", "us-west-2", "", form("Action", "DescribeSecurityGroups",
		"Filter.1.Name", "group-name", "Filter.1.Value.1", "default", "Filter.2.Name", "vpc-id", "Filter.2.Value.1", "vpc-123"))
	if code != 200 || !strings.Contains(body, "<groupName>default</groupName>") || !strings.Contains(body, "<vpcId>vpc-123</vpcId>") {
		t.Errorf("security group: %d %s", code, body)
	}
	// Two IDs is a plural lookup whatever sent it.
	if code, _ := call(t, s, "/ec2", "us-west-2", "", form("Action", "DescribeVpcs", "VpcId.1", "vpc-1", "VpcId.2", "vpc-2")); code != 401 {
		t.Errorf("two VPC IDs: status %d, want 401", code)
	}
	// Only data "aws_vpc"'s own follow-up is answered.
	if code, _ := call(t, s, "/ec2", "us-west-2", "", form("Action", "DescribeRouteTables", "Filter.1.Name", "vpc-id", "Filter.1.Value.1", "vpc-1")); code != 401 {
		t.Errorf("route tables without association.main: status %d, want 401", code)
	}
	if code, _ := call(t, s, "/ec2", "us-west-2", "", form("Action", "DescribeInstances")); code != 401 {
		t.Errorf("an unknown action: status %d, want 401", code)
	}
}

func TestSTSAndSSM(t *testing.T) {
	s := startTest(t, Config{PublicAMIParameter: func(name string) bool {
		return strings.HasPrefix(name, "/aws/service/ami-") || strings.HasPrefix(name, "/aws/service/eks/")
	}})
	code, body := call(t, s, "/sts", "us-east-1", "", "Action=GetCallerIdentity&Version=2011-06-15")
	if code != 200 || !strings.Contains(body, "<Account>"+AccountID+"</Account>") {
		t.Errorf("GetCallerIdentity: %d %s", code, body)
	}
	if code, _ := call(t, s, "/sts", "us-east-1", "", "Action=AssumeRole&Version=2011-06-15"); code != 403 {
		t.Errorf("AssumeRole: status %d, want 403", code)
	}

	ssm := func(name string) (int, string) {
		b, _ := json.Marshal(map[string]interface{}{"Name": name, "WithDecryption": true})
		return call(t, s, "/ssm", "us-east-1", "AmazonSSM.GetParameter", string(b))
	}
	for _, name := range []string{
		"/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64",
		"/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base",
		"/aws/service/eks/optimized-ami/1.31/amazon-linux-2023/x86_64/standard/recommended/image_id",
		"arn:aws:ssm:us-east-1::parameter/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64",
	} {
		code, body := ssm(name)
		if code != 200 || !strings.Contains(body, `"Value":"ami-0`) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	for _, name := range []string{
		"/myapp/instance_type", // generic: could be anything
		"/aws/service/eks/optimized-ami/1.31/amazon-linux-2023/x86_64/standard/recommended", // a JSON document
		"/aws/service/global-infrastructure/regions",                                        // not an AMI parameter
	} {
		if code, body := ssm(name); code != 400 || !strings.Contains(body, "UnrecognizedClientException") {
			t.Errorf("%s: status %d, want 400 UnrecognizedClientException: %s", name, code, body)
		}
	}
	if code, _ := call(t, s, "/ssm", "us-east-1", "AmazonSSM.GetParametersByPath", `{"Path":"/aws/service"}`); code != 400 {
		t.Errorf("GetParametersByPath: status %d, want 400", code)
	}
}

func TestAnswersAreRecorded(t *testing.T) {
	s := startTest(t, Config{})
	call(t, s, "/ec2", "us-east-1", "", form("Action", "DescribeAvailabilityZones"))
	call(t, s, "/ec2", "us-east-1", "", form("Action", "DescribeAvailabilityZones"))
	images(t, s, "us-east-1", "Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "al2023-ami-*")
	images(t, s, "us-east-1", "Owner.1", "amazon", "Filter.1.Name", "name", "Filter.1.Value.1", "Windows_Server-*")
	got := s.Answers()
	want := []Answer{{Kind: "ami", Region: "us-east-1", Detail: "al2023-ami-*"}, {Kind: "availability-zones", Region: "us-east-1"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("Answers() = %+v, want %+v", got, want)
	}
}

func TestGlobMatch(t *testing.T) {
	for _, c := range []struct {
		p, s string
		want bool
	}{
		{"al2023-ami-*-x86_64", "al2023-ami-2023.1-kernel-6.1-x86_64", true},
		{"al2023-ami-*-x86_64", "al2023-ami-2023.1-kernel-6.1-arm64", false},
		{"us-east-1?", "us-east-1a", true},
		{"*", "", true},
		{"a", "", false},
	} {
		if got := globMatch(c.p, c.s); got != c.want {
			t.Errorf("globMatch(%q, %q) = %v", c.p, c.s, got)
		}
	}
}

// Every region in azOnlyRegions has its Availability Zones embedded, and
// only those: the SSM parameters they came from carry no Local Zones.
func TestAZOnlyRegionsHaveZones(t *testing.T) {
	for r := range azOnlyRegions {
		zs := regionZones(r)
		if len(zs) < 2 {
			t.Errorf("%s: %d zones", r, len(zs))
		}
		for _, z := range zs {
			if z.Type != "availability-zone" || z.Group != r+"-zg-1" || z.Border != r || !strings.HasPrefix(z.Name, r) {
				t.Errorf("%s: unexpected zone %+v", r, z)
			}
		}
	}
}
