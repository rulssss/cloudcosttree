package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestBuildTerraformInfrastructureNestsAssociationResourcesUnderRealParent
// covers a real gap found in the round-11 gap sweep: these six $0-cost
// "glue" resource types are referenced by attribute in idiomatic Terraform
// (e.g. load_balancer_arn = aws_lb.x.arn), never an explicit depends_on, so
// before this test's wiring existed every one of them rendered as a flat,
// orphaned top-level node instead of nesting under its real logical parent
// — same bug class buildClusterInstanceParentIndex/Attrs already fixed for
// RDS/Neptune/DocDB/EKS.
func TestBuildTerraformInfrastructureNestsAssociationResourcesUnderRealParent(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_lb.main",
						"type": "aws_lb",
						"name": "main",
						"values": {"arn": "arn:aws:elasticloadbalancing:us-east-1:1:loadbalancer/app/main/abc"}
					},
					{
						"address": "aws_lb_listener.http",
						"type": "aws_lb_listener",
						"name": "http",
						"values": {"load_balancer_arn": "arn:aws:elasticloadbalancing:us-east-1:1:loadbalancer/app/main/abc"}
					},
					{
						"address": "aws_route_table.rt",
						"type": "aws_route_table",
						"name": "rt",
						"values": {"id": "rtb-123"}
					},
					{
						"address": "aws_route_table_association.a",
						"type": "aws_route_table_association",
						"name": "a",
						"values": {"route_table_id": "rtb-123", "subnet_id": "subnet-1"}
					},
					{
						"address": "aws_lb_target_group.tg",
						"type": "aws_lb_target_group",
						"name": "tg",
						"values": {"arn": "arn:aws:elasticloadbalancing:us-east-1:1:targetgroup/tg/def"}
					},
					{
						"address": "aws_lb_target_group_attachment.tga",
						"type": "aws_lb_target_group_attachment",
						"name": "tga",
						"values": {"target_group_arn": "arn:aws:elasticloadbalancing:us-east-1:1:targetgroup/tg/def", "target_id": "i-123"}
					},
					{
						"address": "aws_autoscaling_group.asg",
						"type": "aws_autoscaling_group",
						"name": "asg",
						"values": {"name": "my-asg"}
					},
					{
						"address": "aws_autoscaling_attachment.aa",
						"type": "aws_autoscaling_attachment",
						"name": "aa",
						"values": {"autoscaling_group_name": "my-asg"}
					},
					{
						"address": "aws_instance.web",
						"type": "aws_instance",
						"name": "web",
						"values": {"id": "i-456", "instance_type": "t3.micro"}
					},
					{
						"address": "aws_eip_association.eipa",
						"type": "aws_eip_association",
						"name": "eipa",
						"values": {"instance_id": "i-456", "allocation_id": "eipalloc-1"}
					},
					{
						"address": "aws_volume_attachment.va",
						"type": "aws_volume_attachment",
						"name": "va",
						"values": {"instance_id": "i-456", "volume_id": "vol-1", "device_name": "/dev/sdh"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}

	// Build a name -> parent-name map by walking the whole returned tree,
	// so each pair below can be asserted independent of tree ordering.
	parentOf := map[string]string{}
	var walk func(parentName string, nodes []model.Resource)
	walk = func(parentName string, nodes []model.Resource) {
		for _, n := range nodes {
			parentOf[n.Name] = parentName
			walk(n.Name, n.Children)
		}
	}
	walk("", infra.Resources)

	wantParent := map[string]string{
		"http": "main",
		"a":    "rt",
		"tga":  "tg",
		"aa":   "asg",
		"eipa": "web",
		"va":   "web",
	}
	for child, want := range wantParent {
		got, ok := parentOf[child]
		if !ok {
			t.Errorf("resource %q not found in tree at all", child)
			continue
		}
		if got != want {
			t.Errorf("resource %q parent = %q, want %q", child, got, want)
		}
	}
}

// TestBuildTerraformInfrastructureNestsAssociationResourcesViaUnresolvedPlanReference
// covers the real-world case the test above doesn't: a genuine plan
// preview (this tool's primary use case), where the parent's arn/id is
// still *unresolved* in planned_values (empty/absent — a real terraform
// plan never knows a not-yet-created aws_lb's ARN ahead of time). Before
// associationReferenceParents existed, Values-based matching against that
// empty ARN silently matched nothing, leaving aws_lb_listener flat even
// though the reference (load_balancer_arn = aws_lb.app.arn) was completely
// unambiguous in the plan's own configuration/reference graph. This is
// confirmed against a real `terraform show -json` plan's shape: the
// listener's planned_values.load_balancer_arn is "" while
// configuration.root_module.resources[].expressions.load_balancer_arn.references
// still names "aws_lb.app.arn"/"aws_lb.app".
func TestBuildTerraformInfrastructureNestsAssociationResourcesViaUnresolvedPlanReference(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_lb.app",
						"type": "aws_lb",
						"name": "app",
						"values": {}
					},
					{
						"address": "aws_lb_listener.http",
						"type": "aws_lb_listener",
						"name": "http",
						"values": {"load_balancer_arn": ""}
					}
				]
			}
		},
		"configuration": {
			"root_module": {
				"resources": [
					{
						"address": "aws_lb.app",
						"type": "aws_lb",
						"name": "app",
						"expressions": {}
					},
					{
						"address": "aws_lb_listener.http",
						"type": "aws_lb_listener",
						"name": "http",
						"expressions": {
							"load_balancer_arn": {"references": ["aws_lb.app.arn", "aws_lb.app"]}
						}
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
		t.Fatalf("len(infra.Resources) = %d, want 1 (listener nested under lb, not a top-level sibling): %+v", len(infra.Resources), infra.Resources)
	}
	lb := infra.Resources[0]
	if lb.Name != "app" {
		t.Fatalf("top-level resource Name = %q, want app", lb.Name)
	}
	if len(lb.Children) != 1 || lb.Children[0].Name != "http" {
		t.Fatalf("lb.Children = %+v, want exactly [http]", lb.Children)
	}
}
