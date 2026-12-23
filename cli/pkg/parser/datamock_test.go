package parser

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser/awsmock"
)

func TestBlockedMockActionsReadsRootAndInstalledModules(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"main.tf": `data "aws_vpc" "d" { default = true }
data "aws_ami_ids" "all" { owners = ["amazon"] }
module "net" { source = "./net" }
module "remote" { source = "terraform-aws-modules/vpc/aws" }
`,
		"net/main.tf":                             `data "aws_subnets" "s" {}`,
		".terraform/modules/remote/main.tf":       `data "aws_security_groups" "g" {}`,
		".terraform/modules/modules.json":         `{"Modules":[{"Key":"","Source":"","Dir":"."},{"Key":"net","Source":"./net","Dir":"net"},{"Key":"remote","Source":"registry.terraform.io/terraform-aws-modules/vpc/aws","Version":"6.9.0","Dir":".terraform/modules/remote"}]}`,
		".terraform/modules/remote/README.md":     "not configuration",
		".terraform/modules/remote/examples/x.tf": `data "aws_vpcs" "nested_example_dir_is_not_the_module" {}`,
	})
	got := blockedMockActions(dir, filepath.Join(dir, ".terraform"))
	want := []string{"DescribeImages", "DescribeSecurityGroups", "DescribeSubnets"}
	if keys := sortedKeys(got); strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("blocked = %v, want %v", keys, want)
	}

	// No modules.json (no module calls): the root alone.
	plain := t.TempDir()
	writeFiles(t, plain, map[string]string{"main.tf": `data "aws_availability_zones" "a" {}`})
	if got := blockedMockActions(plain, filepath.Join(plain, ".terraform")); len(got) != 0 {
		t.Errorf("nothing plural, yet blocked %v", sortedKeys(got))
	}

	// Configuration the scan can't read could hold a plural lookup.
	for name, body := range map[string]string{"main.tf.json": `{"data":{"aws_subnets":{"s":{}}}}`, "main.tf": `data "aws_subnets" {`} {
		d := t.TempDir()
		writeFiles(t, d, map[string]string{name: body})
		if got := blockedMockActions(d, filepath.Join(d, ".terraform")); len(got) != 5 {
			t.Errorf("%s: blocked %v, want every shared action", name, sortedKeys(got))
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestOfflineOverrideCarriesMockEndpoints(t *testing.T) {
	srv := startDataSourceMock(t.TempDir(), t.TempDir())
	if srv == nil {
		t.Fatal("mock did not start")
	}
	defer srv.Close()
	got := offlineOverrideFor(t.TempDir(), mockEndpoints(srv))
	for _, svc := range []string{"ec2", "sts", "ssm"} {
		if !strings.Contains(got, svc+" = \""+srv.URL()+"/"+svc+"\"") {
			t.Errorf("override lacks the %s endpoint:\n%s", svc, got)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(got), "}\n}") {
		t.Errorf("endpoints block must sit inside the provider block:\n%s", got)
	}
	if mockEndpoints(nil) != "" {
		t.Error("no mock, no endpoints")
	}
}

func TestStandInNoticeAndPop(t *testing.T) {
	if describeStandIns(nil) != "" {
		t.Error("nil server: no notice")
	}
	srv, err := awsmock.Start(awsmock.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	setStandInData(srv)
	if d := TakeStandInData(); d.Notice != "" || len(d.AvailabilityZoneRegions) != 0 {
		t.Errorf("nothing answered, yet %+v", d)
	}

	standInData = StandInData{Notice: "x", AvailabilityZoneRegions: []string{"us-east-1"}}
	if d := TakeStandInData(); d.Notice != "x" {
		t.Errorf("Take = %+v", d)
	}
	if d := TakeStandInData(); d.Notice != "" || d.AvailabilityZoneRegions != nil {
		t.Errorf("second Take must be empty, got %+v", d)
	}
}

func TestTerraformDataDir(t *testing.T) {
	if got := terraformDataDir("/r", nil); got != filepath.Join("/r", ".terraform") {
		t.Errorf("default = %s", got)
	}
	if got := terraformDataDir("/r", []string{"TF_DATA_DIR=cache"}); got != filepath.Join("/r", "cache") {
		t.Errorf("relative = %s", got)
	}
	if got := terraformDataDir("/r", []string{"TF_DATA_DIR=/abs"}); got != "/abs" {
		t.Errorf("absolute = %s", got)
	}
}

// ---- live: real terraform + AWS provider, no credentials ------------------
//
// Opt-in via CCT_TERRAFORM_LIVE_TEST=1 (registry access needed the first
// time; providers are reused from TF_PLUGIN_CACHE_DIR). The fixtures are in
// testdata/datamock. Each one was also planned WITH real read-only
// credentials on 2026-12-22 (provider 6.x, 5.42.0 for the HashiCorp
// example), and the full text report was identical without them, apart
// from the stand-in note: az-count $219.00, ssm-public $219.58, vpc-lookups
// $126.73, remote-modules $194.18 (vpc 6.9.0 + ec2-instance 6.4.1); with
// credentials windows-ami was $43.80 and mixed-subnets $60.74, which is why
// those two must keep failing here.

func copyFixture(t *testing.T, name string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), name)
	src := filepath.Join("testdata", "datamock", name)
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func countByType(rs []model.Resource, typ string) int {
	n := 0
	for _, r := range rs {
		if r.Type == typ {
			if r.Count > 1 {
				n += r.Count
			} else {
				n++
			}
		}
		n += countByType(r.Children, typ)
	}
	return n
}

func findByAddress(rs []model.Resource, addr string) *model.Resource {
	for i := range rs {
		if rs[i].Address == addr {
			return &rs[i]
		}
		if r := findByAddress(rs[i].Children, addr); r != nil {
			return r
		}
	}
	return nil
}

// Both credential-free paths: the analyze fallback (credentials missing)
// and the pre-commit hook's offline plan.
var datamockLoaders = map[string]func(dir string) (model.Infrastructure, error){
	"fallback": func(dir string) (model.Infrastructure, error) { return loadTerraformInfrastructure(dir) },
	"offline": func(dir string) (model.Infrastructure, error) {
		return LoadInfrastructureWith(dir, "", LoadOptions{Offline: true})
	},
}

func TestDataMockLiveAnswersSameTotalLookups(t *testing.T) {
	requireLiveTF(t)
	for loaderName, load := range datamockLoaders {
		t.Run(loaderName, func(t *testing.T) {
			offlineTestEnv(t)

			infra, err := load(copyFixture(t, "az-count"))
			if err != nil {
				t.Fatalf("az-count: %v", err)
			}
			if n := countByType(infra.Resources, "nat_gateway"); n != 6 {
				t.Errorf("az-count: %d NAT gateways, want 6 (us-east-1's default AZs)", n)
			}
			if d := TakeStandInData(); strings.Join(d.AvailabilityZoneRegions, ",") != "us-east-1" || !strings.Contains(d.Notice, "Availability Zones of us-east-1") {
				t.Errorf("az-count stand-ins = %+v", d)
			}

			infra, err = load(copyFixture(t, "ssm-public"))
			if err != nil {
				t.Fatalf("ssm-public: %v", err)
			}
			for addr, wantOS := range map[string]string{"aws_instance.linux": "", "aws_instance.windows": "windows", "aws_instance.arm": ""} {
				r := findByAddress(infra.Resources, addr)
				if r == nil {
					t.Errorf("ssm-public: no %s", addr)
					continue
				}
				if r.OS != wantOS || r.OSAssumed || r.OSUnsupported != "" {
					t.Errorf("ssm-public %s: OS %q assumed %v unsupported %q, want %q known", addr, r.OS, r.OSAssumed, r.OSUnsupported, wantOS)
				}
			}
			TakeStandInData()

			infra, err = load(copyFixture(t, "filters"))
			if err != nil {
				t.Fatalf("filters: %v", err)
			}
			// us-east-1 on 2026-12-22: 21 zones in all, 6 AZs, minus 1e.
			if n := countByType(infra.Resources, "nat_gateway"); n != 21 {
				t.Errorf("filters: %d NAT gateways, want 21", n)
			}
			if n := countByType(infra.Resources, "eip"); n != 5 {
				t.Errorf("filters: %d EIPs, want 5", n)
			}
			TakeStandInData()
		})
	}
}

func TestDataMockLiveKeepsAskingForCredentials(t *testing.T) {
	requireLiveTF(t)
	cases := map[string][]string{
		"windows-ami":      {"aws_ami"},
		"mixed-subnets":    {"aws_subnets"},
		"plural-in-module": {"aws_subnet", "aws_subnets"},
		"must-fail":        {"aws_ami", "aws_ami", "aws_ami", "aws_ami", "aws_ssm_parameter", "aws_ssm_parameter"},
		"must-fail-region": {"aws_availability_zones"},
	}
	for loaderName, load := range datamockLoaders {
		t.Run(loaderName, func(t *testing.T) {
			offlineTestEnv(t)
			for fixture, want := range cases {
				_, err := load(copyFixture(t, fixture))
				var ds *DataSourceLookupError
				if !errors.As(err, &ds) {
					t.Errorf("%s: err = %v, want a DataSourceLookupError", fixture, err)
					continue
				}
				var got []string
				for _, s := range ds.Sources {
					got = append(got, s.Type)
				}
				sort.Strings(got)
				if strings.Join(got, ",") != strings.Join(want, ",") {
					t.Errorf("%s: failing data blocks %v, want %v", fixture, got, want)
				}
			}
		})
	}
}
