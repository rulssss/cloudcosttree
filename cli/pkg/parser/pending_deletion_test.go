package parser

import "testing"

// TestExtractPendingDeletionsFindsDeletedInstance verifies the core case:
// a resource_changes entry with actions containing "delete" and a real
// "before" block is converted into a model.Resource carrying its real
// pre-destroy ResourceID — the one thing planned_values never has for a
// resource being destroyed.
func TestExtractPendingDeletionsFindsDeletedInstance(t *testing.T) {
	show := terraformShow{
		ResourceChanges: []terraformResourceChange{
			{
				Address: "aws_instance.web",
				Type:    "aws_instance",
				Name:    "web",
				Change: struct {
					Actions []string               `json:"actions"`
					Before  map[string]interface{} `json:"before"`
				}{
					Actions: []string{"delete"},
					Before: map[string]interface{}{
						"id":            "i-0123456789abcdef0",
						"instance_type": "t3.medium",
					},
				},
			},
		},
	}

	deletions := extractPendingDeletions(show)
	if len(deletions) != 1 {
		t.Fatalf("expected 1 pending deletion, got %d", len(deletions))
	}
	d := deletions[0]
	if d.Type != "ec2" {
		t.Errorf("Type = %q, want %q", d.Type, "ec2")
	}
	if d.ResourceID != "i-0123456789abcdef0" {
		t.Errorf("ResourceID = %q, want %q", d.ResourceID, "i-0123456789abcdef0")
	}
	if d.Address != "aws_instance.web" {
		t.Errorf("Address = %q, want %q", d.Address, "aws_instance.web")
	}
	if d.InstanceType != "t3.medium" {
		t.Errorf("InstanceType = %q, want %q", d.InstanceType, "t3.medium")
	}
}

// TestExtractPendingDeletionsIgnoresNonDeleteActions verifies a plain
// "create" or "update" resource_changes entry (no "delete" in Actions) is
// never surfaced as a pending deletion.
func TestExtractPendingDeletionsIgnoresNonDeleteActions(t *testing.T) {
	show := terraformShow{
		ResourceChanges: []terraformResourceChange{
			{
				Address: "aws_instance.web",
				Type:    "aws_instance",
				Name:    "web",
				Change: struct {
					Actions []string               `json:"actions"`
					Before  map[string]interface{} `json:"before"`
				}{
					Actions: []string{"create"},
					Before:  nil,
				},
			},
			{
				Address: "aws_instance.api",
				Type:    "aws_instance",
				Name:    "api",
				Change: struct {
					Actions []string               `json:"actions"`
					Before  map[string]interface{} `json:"before"`
				}{
					Actions: []string{"update"},
					Before:  map[string]interface{}{"id": "i-existing"},
				},
			},
		},
	}

	deletions := extractPendingDeletions(show)
	if len(deletions) != 0 {
		t.Fatalf("expected 0 pending deletions, got %d: %+v", len(deletions), deletions)
	}
}

// TestExtractPendingDeletionsIgnoresIrrelevantTypes verifies a deleted
// resource of a type outside pendingDeletionTypes (e.g. an S3 bucket) is
// skipped — extractPendingDeletions only cares about aws_instance/
// aws_ebs_volume/aws_eip, the three types --with-usage's orphan-on-destroy
// check needs.
func TestExtractPendingDeletionsIgnoresIrrelevantTypes(t *testing.T) {
	show := terraformShow{
		ResourceChanges: []terraformResourceChange{
			{
				Address: "aws_s3_bucket.data",
				Type:    "aws_s3_bucket",
				Name:    "data",
				Change: struct {
					Actions []string               `json:"actions"`
					Before  map[string]interface{} `json:"before"`
				}{
					Actions: []string{"delete"},
					Before:  map[string]interface{}{"id": "data-bucket"},
				},
			},
		},
	}

	deletions := extractPendingDeletions(show)
	if len(deletions) != 0 {
		t.Fatalf("expected 0 pending deletions for an irrelevant type, got %d", len(deletions))
	}
}

// TestExtractPendingDeletionsHandlesReplace verifies a replace (Actions
// containing both "delete" and "create") still surfaces the delete half —
// the physical instance is genuinely destroyed in a replace too.
func TestExtractPendingDeletionsHandlesReplace(t *testing.T) {
	show := terraformShow{
		ResourceChanges: []terraformResourceChange{
			{
				Address: "aws_instance.web",
				Type:    "aws_instance",
				Name:    "web",
				Change: struct {
					Actions []string               `json:"actions"`
					Before  map[string]interface{} `json:"before"`
				}{
					Actions: []string{"delete", "create"},
					Before:  map[string]interface{}{"id": "i-old"},
				},
			},
		},
	}

	deletions := extractPendingDeletions(show)
	if len(deletions) != 1 || deletions[0].ResourceID != "i-old" {
		t.Fatalf("expected the replace's delete half to surface as a pending deletion, got %+v", deletions)
	}
}

// TestBuildTerraformInfrastructureSeparatesPendingDeletionsFromTree
// verifies the end-to-end wiring: a resource being destroyed shows up in
// Infrastructure.PendingDeletions, never in the main Resources tree (which
// only reflects planned_values, i.e. the post-apply state).
func TestBuildTerraformInfrastructureSeparatesPendingDeletionsFromTree(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_instance.keep",
						"type": "aws_instance",
						"name": "keep",
						"values": {"id": "i-keep", "instance_type": "t3.micro"}
					}
				]
			}
		},
		"resource_changes": [
			{
				"address": "aws_instance.doomed",
				"type": "aws_instance",
				"name": "doomed",
				"change": {
					"actions": ["delete"],
					"before": {"id": "i-doomed", "instance_type": "t3.large"}
				}
			}
		]
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}

	if len(infra.Resources) != 1 || infra.Resources[0].ResourceID != "i-keep" {
		t.Fatalf("expected only the kept instance in Resources, got %+v", infra.Resources)
	}
	for _, r := range infra.Resources {
		if r.ResourceID == "i-doomed" {
			t.Fatal("doomed instance must not appear in the main Resources tree")
		}
	}

	if len(infra.PendingDeletions) != 1 || infra.PendingDeletions[0].ResourceID != "i-doomed" {
		t.Fatalf("expected the doomed instance in PendingDeletions, got %+v", infra.PendingDeletions)
	}
}
