package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// What-If and diff list the resources still priced from an assumed value,
// like the plain report does. An ECS service with no readable task size is
// priced at the smallest Fargate task; setting its size in What-If takes it
// off the list.
func assumedInfra() model.Infrastructure {
	return model.Infrastructure{
		Region: "us-east-1",
		Resources: []model.Resource{
			{Name: "api", Type: "ecs_service", Count: 2},
			{Name: "web", Type: "ec2", InstanceType: "t3.medium"},
		},
	}
}

func TestRenderWhatIfListsAssumedValues(t *testing.T) {
	const banner = "priced from an assumed usage volume, size or OS"

	unrelated, err := RunWhatIf(assumedInfra(), map[string]string{"instance-type": "t3.large"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatal(err)
	}
	out := captureRender(func(w *bytes.Buffer) { RenderWhatIf(w, unrelated, false) })
	if !strings.Contains(out, banner) || !strings.Contains(out, "api [ECS service]") || !strings.Contains(out, "New Total contribution") {
		t.Errorf("an unrelated change: want the assumed banner naming the ECS service, got:\n%s", out)
	}
	doc := BuildWhatIfDocument(unrelated, "main.tf", finops.Selection{}, nil, nil, false)
	if len(doc.Notes) != 1 || !strings.Contains(doc.Notes[0], "api [ECS service]") {
		t.Errorf("export notes = %q, want one note for the ECS service", doc.Notes)
	}

	sized, err := RunWhatIf(assumedInfra(), map[string]string{"ecs-vcpu": "1", "ecs-memory": "2"}, "api", testPricesPath(t), "")
	if err != nil {
		t.Fatal(err)
	}
	out = captureRender(func(w *bytes.Buffer) { RenderWhatIf(w, sized, false) })
	if strings.Contains(out, banner) {
		t.Errorf("size set in What-If: the service is no longer assumed, got:\n%s", out)
	}
	if doc := BuildWhatIfDocument(sized, "main.tf", finops.Selection{}, nil, nil, false); doc.Notes != nil {
		t.Errorf("size set in What-If: notes = %q, want none", doc.Notes)
	}
}

func TestRenderComparisonListsAssumedValues(t *testing.T) {
	catalog, err := cost.LoadPriceCatalogForRegion(testPricesPath(t), "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	calc := cost.NewCalculator(catalog)
	base := model.Infrastructure{Region: "us-east-1", Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}}}
	cur := assumedInfra()
	baseB, err := calc.Estimate(base)
	if err != nil {
		t.Fatal(err)
	}
	curB, err := calc.Estimate(cur)
	if err != nil {
		t.Fatal(err)
	}
	out := captureRender(func(w *bytes.Buffer) { RenderComparison(w, base, baseB, cur, curB, false, false) })
	if !strings.Contains(out, "priced from an assumed usage volume, size or OS") || !strings.Contains(out, "api [ECS service]") || !strings.Contains(out, "Total Current contribution") {
		t.Errorf("want the assumed banner naming the ECS service, got:\n%s", out)
	}
	doc := BuildComparisonDocument(base, baseB, cur, curB, "a.tf", "b.tf", finops.Selection{}, nil, nil, false, false)
	if len(doc.Notes) != 1 || !strings.Contains(doc.Notes[0], "api [ECS service]") {
		t.Errorf("export notes = %q, want one note for the ECS service", doc.Notes)
	}
}

// The JSON export (read by the MCP server and the VS Code extension) marks
// the same resources per node, as the plain report's JSON does.
func TestWhatIfAndDiffJSONMarkAssumedNodes(t *testing.T) {
	report, err := RunWhatIf(assumedInfra(), map[string]string{"instance-type": "t3.large"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := export.Render(BuildWhatIfDocument(report, "main.tf", finops.Selection{}, nil, nil, false), export.FormatJSON, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"assumed_volume": true`) || !strings.Contains(buf.String(), `"assumed_not_measurable": true`) {
		t.Errorf("what-if JSON: want the ECS service marked assumed, got:\n%s", buf.String())
	}

	catalog, err := cost.LoadPriceCatalogForRegion(testPricesPath(t), "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	cur := assumedInfra()
	curB, err := cost.NewCalculator(catalog).Estimate(cur)
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := export.Render(BuildComparisonDocument(model.Infrastructure{}, cost.Breakdown{}, cur, curB, "a.tf", "b.tf", finops.Selection{}, nil, nil, false, false), export.FormatJSON, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"assumed_volume": true`) {
		t.Errorf("diff JSON: want the ECS service marked assumed, got:\n%s", buf.String())
	}
}
