package cost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func realCatalog(t *testing.T) *PriceCatalog {
	t.Helper()
	c, err := LoadPriceCatalogForRegion("../../../data/prices.json", "us-east-1")
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	return c
}

// A type with no rate is $0 ("(free)" in the report), like before; the
// development log records why, for us, never on screen.
func TestNoRateTypeIsZeroAndGoesToTheDevLog(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "dev.log")
	t.Setenv(devLogEnv, logPath)
	c := realCatalog(t)
	for _, typ := range []string{"made_up_service_widget", "ebs_snapshot", "autoscaling_group_unresolved"} {
		rate, err := c.HourlyRate(model.Resource{Type: typ, Name: "x"})
		if err != nil || rate != 0 {
			t.Errorf("%s: rate = %v, err = %v; want $0 and no error", typ, rate, err)
		}
	}
	if _, err := c.HourlyRate(model.Resource{Type: "vpc", Name: "v"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("dev log not written: %v", err)
	}
	log := string(data)
	for _, want := range []string{"made_up_service_widget\tx\tno rate in the catalog", "ebs_snapshot\tx\tbilled by usage, no rate model: stored snapshot GB per month", "autoscaling_group_unresolved\tx\tcapacity not resolvable"} {
		if !strings.Contains(log, want) {
			t.Errorf("dev log missing %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "vpc\t") {
		t.Errorf("a confirmed-free type must not be logged:\n%s", log)
	}
}

func TestDevLogOffByDefault(t *testing.T) {
	t.Setenv(devLogEnv, "")
	c := realCatalog(t)
	if rate, err := c.HourlyRate(model.Resource{Type: "made_up_service_widget", Name: "x"}); err != nil || rate != 0 {
		t.Fatalf("rate = %v, err = %v", rate, err)
	}
}

func TestConfirmedFreeTypesStayFree(t *testing.T) {
	c := realCatalog(t)
	for _, typ := range []string{"iam_role", "vpc", "subnet", "ec2_securitygroup", "apigatewayv2_route", "ecs_cluster", "lambda_permission", "cognito_userpoolclient", "cdk_metadata"} {
		rate, err := c.HourlyRate(model.Resource{Type: typ, Name: "x"})
		if err != nil || rate != 0 {
			t.Errorf("%s: rate = %v, err = %v; want a real $0", typ, rate, err)
		}
	}
}

func TestCloudMapDNSNamespaceCarriesTheHostedZoneRate(t *testing.T) {
	c := realCatalog(t)
	zone, err := c.HourlyRate(model.Resource{Type: "route53_zone", Name: "z"})
	if err != nil || zone <= 0 {
		t.Fatalf("route53_zone: rate = %v, err = %v", zone, err)
	}
	for _, typ := range []string{"servicediscovery_privatednsnamespace", "service_discovery_private_dns_namespace", "servicediscovery_publicdnsnamespace"} {
		got, err := c.HourlyRate(model.Resource{Type: typ, Name: "ns"})
		if err != nil || got != zone {
			t.Errorf("%s: rate = %v, err = %v; want the hosted-zone rate %v", typ, got, err, zone)
		}
	}
	if monthly := zone * HoursPerMonth; monthly < 0.499 || monthly > 0.501 {
		t.Errorf("hosted zone monthly = %v, want $0.50", monthly)
	}
	if got, err := c.HourlyRate(model.Resource{Type: "servicediscovery_httpnamespace", Name: "ns"}); err != nil || got != 0 {
		t.Errorf("HTTP namespace: rate = %v, err = %v; want a real $0 (no hosted zone)", got, err)
	}
}
