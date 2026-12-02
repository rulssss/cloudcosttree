package finops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func natEndpointCatalog(t *testing.T) *cost.PriceCatalog {
	t.Helper()
	const fixture = `{
  "metadata": {"region": "us-east-1"},
  "regions": {
    "us-east-1": {
      "ec2_hourly": {"t3.micro": 0.0104},
      "ebs_monthly_per_gb": {"gp3": 0.08},
      "s3_monthly_per_gb": {"standard": 0.023},
      "efs_monthly_per_gb": {"standard": 0.30},
      "resource_hourly": {"nat_gateway": 0.045},
      "nat_data_price_per_gb": 0.045,
      "os_hourly_multiplier": {"linux": 1}
    }
  }
}`
	path := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := cost.LoadPriceCatalogForRegion(path, "us-east-1")
	if err != nil {
		t.Fatalf("LoadPriceCatalogForRegion: %v", err)
	}
	return c
}

func natEndpointRecs(t *testing.T, resources []model.Resource) []Recommendation {
	t.Helper()
	return GenerateNATGatewayVPCEndpointRecommendations(
		model.Infrastructure{Resources: resources},
		cost.NewCalculator(natEndpointCatalog(t)),
	)
}

func TestNATGatewayVPCEndpointFiresWithS3AndMeasuredTraffic(t *testing.T) {
	recs := natEndpointRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat", NATDataGB: 500},
		{Type: "s3_bucket", Name: "assets"},
	})
	if len(recs) != 1 {
		t.Fatalf("recs = %+v, want 1", recs)
	}
	r := recs[0]
	if r.EstimatedSavings != 0 || r.Severity != "info" {
		t.Errorf("want a $0 info nudge, got savings=%v severity=%q", r.EstimatedSavings, r.Severity)
	}
	if r.Topic != TopicNATGatewayVPCEndpoint {
		t.Errorf("Topic = %q", r.Topic)
	}
	if !strings.Contains(r.Message, "500 GB") || !strings.Contains(r.Message, "$22.50/month") || !strings.Contains(r.Message, "--flow-logs") {
		t.Errorf("message missing measured volume / ceiling / --flow-logs caveat:\n%s", r.Message)
	}
	if !strings.Contains(r.Message, "S3") || strings.Contains(r.Message, "DynamoDB") {
		t.Errorf("message should name S3 only:\n%s", r.Message)
	}
	if r.Fix == nil || r.Fix.Flags["nat-data"] != "0" || !r.Fix.NeedsReview {
		t.Errorf("Fix = %+v, want nat-data:0 + NeedsReview", r.Fix)
	}
}

func TestNATGatewayVPCEndpointQuotesRealSavingsWithFlowLogs(t *testing.T) {
	// --flow-logs measured 400 of 500 GB going to S3. At $0.045/GB that's
	// $18.00/month the Gateway endpoint would actually eliminate — a real
	// number, not the $22.50 ceiling.
	recs := natEndpointRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat", NATDataGB: 500, NATServiceGB: 400},
		{Type: "s3_bucket", Name: "assets"},
	})
	if len(recs) != 1 {
		t.Fatalf("recs = %+v, want 1", recs)
	}
	r := recs[0]
	if r.EstimatedSavings < 17.99 || r.EstimatedSavings > 18.01 {
		t.Errorf("EstimatedSavings = %v, want ~18.00", r.EstimatedSavings)
	}
	if r.Severity != "medium" {
		t.Errorf("Severity = %q, want medium (savings between $15 and $50)", r.Severity)
	}
	if !strings.Contains(r.Message, "Measured from VPC Flow Logs") || !strings.Contains(r.Message, "400 GB") || !strings.Contains(r.Message, "$18.00/month") {
		t.Errorf("message should quote the measured S3 share and real saving:\n%s", r.Message)
	}
}

func TestNATGatewayVPCEndpointNamesBothTargets(t *testing.T) {
	recs := natEndpointRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat", NATDataGB: 300},
		{Type: "s3", Name: "b"},
		{Type: "dynamodb_table", Name: "t"},
	})
	if len(recs) != 1 || !strings.Contains(recs[0].Message, "S3 and DynamoDB") {
		t.Fatalf("want one rec naming both targets, got %+v", recs)
	}
}

func TestNATGatewayVPCEndpointSilentWithoutS3OrDynamo(t *testing.T) {
	recs := natEndpointRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat", NATDataGB: 999},
		{Type: "ec2", Name: "web", InstanceType: "t3.micro"},
	})
	if recs != nil {
		t.Errorf("no S3/DynamoDB in infra -> no rec, got %+v", recs)
	}
}

func TestNATGatewayVPCEndpointSilentBelowThreshold(t *testing.T) {
	recs := natEndpointRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat", NATDataGB: natVPCEndpointMinProcessedGB - 1},
		{Type: "s3_bucket", Name: "b"},
	})
	if recs != nil {
		t.Errorf("below the measured-traffic threshold -> no rec, got %+v", recs)
	}
}

func TestNATGatewayVPCEndpointSilentWhenGatewayEndpointExists(t *testing.T) {
	for _, epType := range []string{"", "Gateway", "gateway"} {
		recs := natEndpointRecs(t, []model.Resource{
			{Type: "nat_gateway", Name: "nat", NATDataGB: 500},
			{Type: "s3_bucket", Name: "b"},
			{Type: "vpc_endpoint", Name: "s3-ep", VpcEndpointType: epType},
		})
		if recs != nil {
			t.Errorf("gateway endpoint (type %q) already declared -> no rec, got %+v", epType, recs)
		}
	}
}

func TestNATGatewayVPCEndpointStillFiresWithInterfaceEndpoint(t *testing.T) {
	recs := natEndpointRecs(t, []model.Resource{
		{Type: "nat_gateway", Name: "nat", NATDataGB: 500},
		{Type: "s3_bucket", Name: "b"},
		{Type: "vpc_endpoint", Name: "ecr-ep", VpcEndpointType: "Interface"},
	})
	if len(recs) != 1 {
		t.Errorf("an Interface endpoint is unrelated -> rec should still fire, got %+v", recs)
	}
}
