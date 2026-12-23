package tree

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestRenderWhatIf(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}
	report, err := RunWhatIf(infra, map[string]string{"instance-type": "m5.xlarge"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}

	out := captureRender(func(w *bytes.Buffer) { RenderWhatIf(w, report, false) })
	for _, want := range []string{"web", "instance-type m5.xlarge", "m5.xlarge"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderWhatIfSurfacesNotAvailable(t *testing.T) {
	infra := model.Infrastructure{
		Region:    "us-east-1",
		Resources: []model.Resource{{Name: "web", Type: "ec2", InstanceType: "t3.medium"}},
	}
	report, err := RunWhatIf(infra, map[string]string{"instance-type": "totally.bogus.type"}, "web", testPricesPath(t), "")
	if err != nil {
		t.Fatalf("RunWhatIf: %v", err)
	}
	if !report.SomeNotAvailable {
		t.Fatal("expected SomeNotAvailable = true for an unpriceable instance type")
	}

	out := captureRender(func(w *bytes.Buffer) { RenderWhatIf(w, report, false) })
	if !strings.Contains(out, "could not be priced") {
		t.Errorf("expected the NotAvailable caveat in output, got:\n%s", out)
	}
}

func TestRenderWhatIfLegend(t *testing.T) {
	out := captureRender(func(w *bytes.Buffer) { RenderWhatIfLegend(w, true) })
	if !strings.Contains(out, "Price increased / decreased") {
		t.Errorf("expected the what-if legend content, got:\n%s", out)
	}
}
