package parser

import "testing"

// TestBuildTerraformInfrastructureResolvesSyntheticsCanary covers
// aws_synthetics_canary — previously had no case at all in any of the three
// input-format parsers (only IAM policy mappings existed for this
// resource), so a real declared canary resolved to "synthetics_canary" via
// the generic type normalizer but with SyntheticsCanaryScheduleExpression
// always left empty — silently unpriced (in fact silently $0, since
// pkg/cost had no HourlyRate case for it either) regardless of what
// schedule was really declared. schedule.expression must resolve to
// SyntheticsCanaryScheduleExpression.
func TestBuildTerraformInfrastructureResolvesSyntheticsCanary(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_synthetics_canary.every5min",
						"type": "aws_synthetics_canary",
						"name": "every5min",
						"values": {"schedule": [{"expression": "rate(5 minutes)"}]}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "synthetics_canary" || r.SyntheticsCanaryScheduleExpression != "rate(5 minutes)" {
		t.Errorf("every5min = %+v, want Type=synthetics_canary SyntheticsCanaryScheduleExpression=\"rate(5 minutes)\"", r)
	}
}

const sampleCFNWithSyntheticsCanary = `{
  "Resources": {
    "MyCanary": {
      "Type": "AWS::Synthetics::Canary",
      "Properties": {
        "Schedule": {"Expression": "rate(1 hour)"}
      }
    }
  }
}`

func TestLoadCloudFormationMapsSyntheticsCanary(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(sampleCFNWithSyntheticsCanary), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "synthetics_canary" || r.SyntheticsCanaryScheduleExpression != "rate(1 hour)" {
		t.Errorf("MyCanary = %+v, want Type=synthetics_canary SyntheticsCanaryScheduleExpression=\"rate(1 hour)\"", r)
	}
}

func TestLoadPulumiMapsSyntheticsCanary(t *testing.T) {
	const sample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:synthetics/canary:Canary::c", "type": "aws:synthetics/canary:Canary", "custom": true, "inputs": {"schedule": {"expression": "cron(0 * * * ? *)"}}}
    ]
  }
}`
	infra, err := loadPulumiBytes([]byte(sample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.Type != "synthetics_canary" || r.SyntheticsCanaryScheduleExpression != "cron(0 * * * ? *)" {
		t.Errorf("c = %+v, want Type=synthetics_canary SyntheticsCanaryScheduleExpression=\"cron(0 * * * ? *)\"", r)
	}
}
