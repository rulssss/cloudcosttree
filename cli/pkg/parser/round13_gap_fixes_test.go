package parser

import "testing"

// TestBuildTerraformInfrastructureEKSCapabilityNestsUnderCluster covers the
// new aws_eks_capability case: its real declared "type" (ACK/KRO/ARGOCD)
// selects a distinct real per-capability-hour rate (see
// pkg/cost.HourlyRate's "eks_capability" case), and it nests under its
// aws_eks_cluster via cluster_name -- the same plain-string-attribute
// mechanism aws_eks_node_group/aws_eks_fargate_profile already use.
func TestBuildTerraformInfrastructureEKSCapabilityNestsUnderCluster(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_eks_cluster.main",
						"type": "aws_eks_cluster",
						"name": "main",
						"values": {"name": "my-cluster"}
					},
					{
						"address": "aws_eks_capability.ack",
						"type": "aws_eks_capability",
						"name": "ack",
						"values": {"cluster_name": "my-cluster", "capability_name": "s3-controller", "type": "ACK"}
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
		t.Fatalf("len(infra.Resources) = %d, want 1 (capability nested under cluster): %+v", len(infra.Resources), infra.Resources)
	}
	cluster := infra.Resources[0]
	if cluster.Type != "eks_cluster" {
		t.Fatalf("Type = %q, want eks_cluster", cluster.Type)
	}
	if len(cluster.Children) != 1 {
		t.Fatalf("len(cluster.Children) = %d, want 1: %+v", len(cluster.Children), cluster.Children)
	}
	cap := cluster.Children[0]
	if cap.Type != "eks_capability" || cap.CapabilityType != "ACK" {
		t.Errorf("capability child = %+v, want Type=eks_capability CapabilityType=ACK", cap)
	}
}

// TestBuildTerraformInfrastructureLambdaSnapStartApplyOn covers the
// unread snap_start.apply_on attribute -- see
// model.Resource.LambdaSnapStartApplyOn's doc comment.
func TestBuildTerraformInfrastructureLambdaSnapStartApplyOn(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_lambda_function.fn",
						"type": "aws_lambda_function",
						"name": "fn",
						"values": {
							"memory_size": 1024,
							"snap_start": [{"apply_on": "PublishedVersions"}]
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
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if r.LambdaSnapStartApplyOn != "PublishedVersions" {
		t.Errorf("LambdaSnapStartApplyOn = %q, want PublishedVersions", r.LambdaSnapStartApplyOn)
	}
	if r.LambdaMemoryMB != 1024 {
		t.Errorf("LambdaMemoryMB = %d, want 1024", r.LambdaMemoryMB)
	}
}

// TestBuildTerraformInfrastructureGuardDutyDetectorFeatureNestsUnderDetector
// covers the new aws_guardduty_detector_feature case, an informational-only
// resource (see pkg/finops.ruleGuardDutyProtectionPlanUncosted) nested
// under its aws_guardduty_detector via detector_id.
func TestBuildTerraformInfrastructureGuardDutyDetectorFeatureNestsUnderDetector(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_guardduty_detector.main",
						"type": "aws_guardduty_detector",
						"name": "main",
						"values": {"id": "detector-abc123"}
					},
					{
						"address": "aws_guardduty_detector_feature.eks",
						"type": "aws_guardduty_detector_feature",
						"name": "eks",
						"values": {"detector_id": "detector-abc123", "name": "EKS_RUNTIME_MONITORING", "status": "ENABLED"}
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
		t.Fatalf("len(infra.Resources) = %d, want 1 (feature nested under detector): %+v", len(infra.Resources), infra.Resources)
	}
	detector := infra.Resources[0]
	if len(detector.Children) != 1 {
		t.Fatalf("len(detector.Children) = %d, want 1: %+v", len(detector.Children), detector.Children)
	}
	feature := detector.Children[0]
	if feature.Type != "guardduty_detector_feature" {
		t.Errorf("Type = %q, want guardduty_detector_feature", feature.Type)
	}
	if feature.GuardDutyFeatureName != "EKS_RUNTIME_MONITORING" || feature.GuardDutyFeatureStatus != "ENABLED" {
		t.Errorf("feature = %+v, want name=EKS_RUNTIME_MONITORING status=ENABLED", feature)
	}
}

// TestBuildTerraformInfrastructureEKSClusterUpgradePolicyAndComputeConfig
// covers the previously-unread upgrade_policy.support_type/
// compute_config.enabled attributes.
func TestBuildTerraformInfrastructureEKSClusterUpgradePolicyAndComputeConfig(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_eks_cluster.extended",
						"type": "aws_eks_cluster",
						"name": "extended",
						"values": {
							"name": "extended-cluster",
							"upgrade_policy": [{"support_type": "EXTENDED"}],
							"compute_config": [{"enabled": true}]
						}
					},
					{
						"address": "aws_eks_cluster.standard",
						"type": "aws_eks_cluster",
						"name": "standard",
						"values": {"name": "standard-cluster"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	if len(infra.Resources) != 2 {
		t.Fatalf("len(infra.Resources) = %d, want 2", len(infra.Resources))
	}
	var extended, standard *bool
	for _, r := range infra.Resources {
		switch r.Name {
		case "extended":
			if r.EKSUpgradePolicySupportType != "EXTENDED" {
				t.Errorf("extended cluster EKSUpgradePolicySupportType = %q, want EXTENDED", r.EKSUpgradePolicySupportType)
			}
			if !r.EKSAutoModeEnabled {
				t.Errorf("extended cluster EKSAutoModeEnabled = false, want true")
			}
			v := true
			extended = &v
		case "standard":
			if r.EKSUpgradePolicySupportType != "" {
				t.Errorf("standard cluster EKSUpgradePolicySupportType = %q, want empty", r.EKSUpgradePolicySupportType)
			}
			if r.EKSAutoModeEnabled {
				t.Errorf("standard cluster EKSAutoModeEnabled = true, want false")
			}
			v := true
			standard = &v
		}
	}
	if extended == nil || standard == nil {
		t.Fatalf("did not see both clusters: %+v", infra.Resources)
	}
}

// TestBuildTerraformInfrastructureCloudFrontOriginShield covers the
// previously-unread origin[].origin_shield.enabled attribute -- true when
// ANY declared origin has it on.
func TestBuildTerraformInfrastructureCloudFrontOriginShield(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_cloudfront_distribution.cdn",
						"type": "aws_cloudfront_distribution",
						"name": "cdn",
						"values": {
							"origin": [
								{"domain_name": "a.example.com"},
								{"domain_name": "b.example.com", "origin_shield": [{"enabled": true, "origin_shield_region": "us-east-1"}]}
							]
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
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	if !infra.Resources[0].CloudFrontOriginShieldEnabled {
		t.Errorf("CloudFrontOriginShieldEnabled = false, want true")
	}
}

// TestBuildTerraformInfrastructureS3BucketReplicationConfiguration covers
// the new aws_s3_bucket_replication_configuration case -- see
// model.Resource.S3ReplicationEnabled's doc comment for why only RTC's
// surcharge is priced.
func TestBuildTerraformInfrastructureS3BucketReplicationConfiguration(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_s3_bucket.source",
						"type": "aws_s3_bucket",
						"name": "source",
						"values": {"bucket": "my-source-bucket"}
					},
					{
						"address": "aws_s3_bucket_replication_configuration.repl",
						"type": "aws_s3_bucket_replication_configuration",
						"name": "repl",
						"values": {
							"bucket": "my-source-bucket",
							"rule": [{
								"status": "Enabled",
								"destination": [{
									"bucket": "arn:aws:s3:::my-dest-bucket",
									"replication_time": [{"status": "Enabled"}]
								}]
							}]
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
		t.Fatalf("len(infra.Resources) = %d, want 1 (replication config nested under source bucket): %+v", len(infra.Resources), infra.Resources)
	}
	bucket := infra.Resources[0]
	if len(bucket.Children) != 1 {
		t.Fatalf("len(bucket.Children) = %d, want 1: %+v", len(bucket.Children), bucket.Children)
	}
	repl := bucket.Children[0]
	if repl.Type != "s3_bucket_replication" {
		t.Errorf("Type = %q, want s3_bucket_replication", repl.Type)
	}
	if !repl.S3ReplicationEnabled || !repl.S3ReplicationTimeControlEnabled {
		t.Errorf("repl = %+v, want S3ReplicationEnabled=true S3ReplicationTimeControlEnabled=true", repl)
	}
}

// TestBuildTerraformInfrastructureDynamoDBStreams covers the previously-
// unread stream_enabled/stream_view_type attributes.
func TestBuildTerraformInfrastructureDynamoDBStreams(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_dynamodb_table.events",
						"type": "aws_dynamodb_table",
						"name": "events",
						"values": {
							"billing_mode": "PAY_PER_REQUEST",
							"stream_enabled": true,
							"stream_view_type": "NEW_AND_OLD_IMAGES"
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
		t.Fatalf("len(infra.Resources) = %d, want 1", len(infra.Resources))
	}
	r := infra.Resources[0]
	if !r.DynamoDBStreamEnabled {
		t.Errorf("DynamoDBStreamEnabled = false, want true")
	}
	if r.DynamoDBStreamViewType != "NEW_AND_OLD_IMAGES" {
		t.Errorf("DynamoDBStreamViewType = %q, want NEW_AND_OLD_IMAGES", r.DynamoDBStreamViewType)
	}
}
