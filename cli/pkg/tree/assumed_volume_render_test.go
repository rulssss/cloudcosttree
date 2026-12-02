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

func assumedVolumeBreakdown() cost.Breakdown {
	return cost.Breakdown{
		Monthly: 30,
		Children: []cost.Breakdown{
			{Resource: model.Resource{Name: "web", Type: "ec2", InstanceType: "t3.medium"}, Monthly: 30},
			{
				Resource:            model.Resource{Name: "jobs", Type: "sqs"},
				Monthly:             1,
				AssumedVolume:       true,
				AssumedVolumeReason: "1M requests/month",
			},
		},
	}
}

func TestRenderShowsAssumedVolumeBannerFreeTier(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, assumedVolumeBreakdown(), false, false, false) })
	if !strings.Contains(out, "assumed usage volume") {
		t.Fatalf("expected the assumed-volume banner, got:\n%s", out)
	}
	if !strings.Contains(out, "jobs") || !strings.Contains(out, "1M requests/month") {
		t.Errorf("expected the assumed resource + its baseline listed, got:\n%s", out)
	}
	if !strings.Contains(out, "CloudCostTree Roots") {
		t.Errorf("Free tier should nudge to upgrade, got:\n%s", out)
	}
}

func TestRenderShowsAssumedVolumeBannerProWithoutFlag(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, assumedVolumeBreakdown(), false, true, false) })
	if !strings.Contains(out, "Add --with-usage to this run") {
		t.Errorf("Roots without --with-usage should nudge to pass the flag, got:\n%s", out)
	}
	if strings.Contains(out, "CloudCostTree Roots") {
		t.Errorf("Roots tier should not show the Free upsell, got:\n%s", out)
	}
}

func TestRenderShowsAssumedVolumeBannerProWithFlag(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, assumedVolumeBreakdown(), false, true, true) })
	if !strings.Contains(out, "No real usage data was available") {
		t.Errorf("Roots with --with-usage already on should explain no CloudWatch data landed, got:\n%s", out)
	}
	if strings.Contains(out, "Add --with-usage") {
		t.Errorf("should not ask to add a flag that's already on, got:\n%s", out)
	}
}

func TestRenderNoAssumedVolumeSectionWhenNothingAssumed(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly:  30,
		Children: []cost.Breakdown{{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30}},
	}
	out := captureRender(func(w *bytes.Buffer) { Render(w, infra, breakdown, false, false, false) })
	if strings.Contains(out, "assumed usage volume") {
		t.Errorf("expected no assumed-volume banner when nothing is assumed, got:\n%s", out)
	}
}

// Round: AssumedVolume must survive tree collapsing (same-label siblings
// merged, or a lone child carried into its parent) the same way Unavailable
// already does -- otherwise it silently vanishes from the collapsed tree the
// banner/JSON both walk.
func TestCollapseBreakdownsPropagatesAssumedVolume(t *testing.T) {
	nodes := []cost.Breakdown{
		{Resource: model.Resource{Name: "a", Type: "sqs"}, Monthly: 1, AssumedVolume: true, AssumedVolumeReason: "1M requests/month"},
		{Resource: model.Resource{Name: "a", Type: "sqs"}, Monthly: 1},
	}
	collapsed, _ := collapseBreakdowns(nodes, "")
	if len(collapsed) != 1 {
		t.Fatalf("expected same-label siblings to merge into 1 row, got %d", len(collapsed))
	}
	if !collapsed[0].AssumedVolume {
		t.Errorf("merged row should stay AssumedVolume=true if any contributor was, got false")
	}
}

func TestBuildTreeDocumentJSONIncludesAssumedVolume(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	doc := BuildTreeDocument(infra, assumedVolumeBreakdown(), false, "main.tf", finops.Selection{}, nil, nil, true, true)
	got, ok := doc.JSON.(treeJSON)
	if !ok {
		t.Fatalf("doc.JSON is %T, want treeJSON", doc.JSON)
	}
	if !got.WithUsage {
		t.Errorf("WithUsage = false, want true")
	}
	if got.Tier != "pro" {
		t.Errorf("Tier = %q, want pro", got.Tier)
	}
	var sqsNode *resourceCostNode
	for i := range got.Resources {
		if got.Resources[i].Type == "sqs" {
			sqsNode = &got.Resources[i]
		}
	}
	if sqsNode == nil {
		t.Fatalf("no sqs resource in JSON export: %+v", got.Resources)
	}
	if !sqsNode.AssumedVolume {
		t.Errorf("sqs node AssumedVolume = false, want true")
	}
	if sqsNode.AssumedVolumeReason != "1M requests/month" {
		t.Errorf("sqs node AssumedVolumeReason = %q, want %q", sqsNode.AssumedVolumeReason, "1M requests/month")
	}
}

// Round: Markdown/HTML/PR-comment/Slack never showed the "assumed volume"
// caveat at all -- they only ever displayed the per-row dollar figure, with
// nothing marking it as a guess (unlike the console tree's own banner and
// the JSON export's per-node fields, both already covered above). Fixed by
// wiring assumedVolumeNotes into BuildTreeDocument's Document.Notes, the
// same field writeMarkdownNotes/renderHTML/renderSlack already print --
// verified here against the real renderers, not just the Notes slice
// itself, since a wrong doc.Notes wording still wouldn't prove the existing
// renderers actually surface it.
func TestBuildTreeDocumentNotesSurfaceAssumedVolumeAcrossFormats(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	doc := BuildTreeDocument(infra, assumedVolumeBreakdown(), false, "main.tf", finops.Selection{}, nil, nil, false, false)

	if len(doc.Notes) != 1 {
		t.Fatalf("doc.Notes = %+v, want exactly 1 note (the single assumed-volume sqs resource)", doc.Notes)
	}
	want := "jobs [SQS] — assumed 1M requests/month. Add --with-usage for a real number (CloudCostTree Roots)."
	if doc.Notes[0] != want {
		t.Errorf("doc.Notes[0] = %q, want %q", doc.Notes[0], want)
	}

	for _, format := range []export.Format{export.FormatMarkdown, export.FormatHTML, export.FormatPRComment, export.FormatSlack} {
		var buf bytes.Buffer
		if err := export.Render(doc, format, &buf); err != nil {
			t.Fatalf("export.Render(%s): %v", format, err)
		}
		out := buf.String()
		if !strings.Contains(out, "jobs") || !strings.Contains(out, "1M requests/month") {
			t.Errorf("%s output missing the assumed-volume note, got:\n%s", format, out)
		}
	}
}

func TestBuildTreeDocumentNotesEmptyWhenNothingAssumed(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	breakdown := cost.Breakdown{
		Monthly:  30,
		Children: []cost.Breakdown{{Resource: model.Resource{Name: "web", Type: "ec2"}, Monthly: 30}},
	}
	doc := BuildTreeDocument(infra, breakdown, false, "main.tf", finops.Selection{}, nil, nil, false, false)
	if doc.Notes != nil {
		t.Errorf("doc.Notes = %+v, want nil when nothing is assumed", doc.Notes)
	}
}

// Round: the CSV export never got an assumed_volume/assumed_volume_reason
// column at all -- an oversight in the original per-resource-nudge work
// (README documentation claimed CSV already carried it, which wasn't true
// until this fixed resourceCostCSVHeaders/flattenResourceCostNodesCSV to
// mirror not_available's existing column pair).
func TestBuildTreeDocumentCSVIncludesAssumedVolumeColumn(t *testing.T) {
	infra := model.Infrastructure{Name: "prod", Provider: "aws"}
	doc := BuildTreeDocument(infra, assumedVolumeBreakdown(), false, "main.tf", finops.Selection{}, nil, nil, false, false)

	var resourcesTable *export.CSVTable
	for i := range doc.CSV {
		if doc.CSV[i].Title == "Resources" {
			resourcesTable = &doc.CSV[i]
		}
	}
	if resourcesTable == nil {
		t.Fatalf("no Resources CSV table in doc.CSV: %+v", doc.CSV)
	}

	assumedCol, reasonCol := -1, -1
	for i, h := range resourcesTable.Headers {
		if h == "assumed_volume" {
			assumedCol = i
		}
		if h == "assumed_volume_reason" {
			reasonCol = i
		}
	}
	if assumedCol == -1 || reasonCol == -1 {
		t.Fatalf("Headers = %v, want assumed_volume and assumed_volume_reason columns", resourcesTable.Headers)
	}

	var sqsRow []string
	for _, row := range resourcesTable.Rows {
		if row[1] == "jobs" {
			sqsRow = row
		}
	}
	if sqsRow == nil {
		t.Fatalf("no jobs row in %+v", resourcesTable.Rows)
	}
	if sqsRow[assumedCol] != "true" {
		t.Errorf("assumed_volume cell = %q, want %q", sqsRow[assumedCol], "true")
	}
	if sqsRow[reasonCol] != "1M requests/month" {
		t.Errorf("assumed_volume_reason cell = %q, want %q", sqsRow[reasonCol], "1M requests/month")
	}
}
