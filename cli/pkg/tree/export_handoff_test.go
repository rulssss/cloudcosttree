package tree

import (
	"bytes"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/export"
	"github.com/rulssss/cloudcosttree/cli/pkg/finops"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestExportFormatsHandleTreeDocument is a light handoff check, not a full
// pkg/export test suite: it confirms every export.Format renders a
// Document built by pkg/tree's own Build*Document without error or panic.
func TestExportFormatsHandleTreeDocument(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly: 130,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30},
			{Resource: model.Resource{Name: "db", Type: "rds", InstanceType: "db.t3.medium"}, Monthly: 100},
		},
	}
	doc := BuildTreeDocument(infra, breakdown, false, "main.tf", finops.Selection{}, nil, nil, false, false)

	for _, format := range []export.Format{export.FormatMarkdown, export.FormatCSV, export.FormatJSON, export.FormatHTML, export.FormatPRComment} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := export.Render(doc, format, &buf); err != nil {
				t.Fatalf("Render(%s): %v", format, err)
			}
			if buf.Len() == 0 {
				t.Errorf("Render(%s) produced no output", format)
			}
		})
	}
}

func TestExportFormatsHandleComparisonDocument(t *testing.T) {
	baseline := cost.Breakdown{Monthly: 100, Children: []cost.Breakdown{
		{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 100},
	}}
	current := cost.Breakdown{Monthly: 150, Children: []cost.Breakdown{
		{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 150},
	}}
	doc := BuildComparisonDocument(model.Infrastructure{}, baseline, model.Infrastructure{Name: "prod"}, current, "before.tf", "after.tf", finops.Selection{}, nil, nil, false, false)

	for _, format := range []export.Format{export.FormatMarkdown, export.FormatCSV, export.FormatJSON, export.FormatHTML, export.FormatPRComment} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := export.Render(doc, format, &buf); err != nil {
				t.Fatalf("Render(%s): %v", format, err)
			}
		})
	}
}

func TestExportFormatsHandleWhatIfDocument(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}
	report, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	doc := BuildWhatIfDocument(report, "main.tf", finops.Selection{}, nil, nil, false)

	for _, format := range []export.Format{export.FormatMarkdown, export.FormatCSV, export.FormatJSON, export.FormatHTML, export.FormatPRComment} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := export.Render(doc, format, &buf); err != nil {
				t.Fatalf("Render(%s): %v", format, err)
			}
		})
	}
}
