package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// findResourceByName returns the first top-level resource with the given
// Name, or nil if none matches -- a small shared helper for this file's
// tests, which each assert on one specific named resource.
func findResourceByName(infra model.Infrastructure, name string) *model.Resource {
	for i := range infra.Resources {
		if infra.Resources[i].Name == name {
			return &infra.Resources[i]
		}
	}
	return nil
}

// TestBuildTerraformInfrastructureElasticBeanstalkLoadBalanced covers round
// 28's aws_elastic_beanstalk_environment fix: Beanstalk provisions a real
// hidden EC2 Auto Scaling group (and, for a load-balanced environment, a
// real load balancer) behind an internal CloudFormation nested stack that
// never shows up as a separate aws_instance/aws_lb resource in the plan --
// before this fix, aws_elastic_beanstalk_environment had no case at all, so
// it fell through the default/unmapped path and vanished from the resource
// tree entirely (a silent $0, not even a visible unpriced node). This covers
// the explicit, fully-declared load-balanced case: real InstanceType (via
// the legacy aws:autoscaling:launchconfiguration/InstanceType option), real
// MinSize/MaxSize, and a network load balancer (LoadBalancerType=network).
func TestBuildTerraformInfrastructureElasticBeanstalkLoadBalanced(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elastic_beanstalk_environment.app",
						"type": "aws_elastic_beanstalk_environment",
						"name": "app",
						"values": {
							"name": "app-env",
							"application": "app",
							"setting": [
								{"namespace": "aws:autoscaling:launchconfiguration", "name": "InstanceType", "value": "t3.medium"},
								{"namespace": "aws:autoscaling:asg", "name": "MinSize", "value": "2"},
								{"namespace": "aws:autoscaling:asg", "name": "MaxSize", "value": "6"},
								{"namespace": "aws:elasticbeanstalk:environment", "name": "EnvironmentType", "value": "LoadBalanced"},
								{"namespace": "aws:elasticbeanstalk:environment", "name": "LoadBalancerType", "value": "network"}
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

	r0 := findResourceByName(infra, "app")
	if r0 == nil {
		t.Fatal("app resource not found -- aws_elastic_beanstalk_environment vanished from the tree")
	}
	if r0.Type != "ec2" {
		t.Fatalf("app.Type = %q, want ec2 (InstanceType resolved from setting)", r0.Type)
	}
	if r0.InstanceType != "t3.medium" {
		t.Errorf("app.InstanceType = %q, want t3.medium", r0.InstanceType)
	}
	if r0.AutoScalingMin != 2 || r0.AutoScalingMax != 6 {
		t.Errorf("app AutoScalingMin/Max = %d/%d, want 2/6 (real declared MinSize/MaxSize)", r0.AutoScalingMin, r0.AutoScalingMax)
	}
	if r0.Count != 0 {
		t.Errorf("app.Count = %d, want 0 (LoadBalanced environments use the AutoScalingMax fallback, not a fixed Count)", r0.Count)
	}
	if len(r0.Children) != 1 {
		t.Fatalf("app children = %d, want 1 (the environment's real load balancer)", len(r0.Children))
	}
	lb := r0.Children[0]
	if lb.Type != "nlb" {
		t.Errorf("lb child Type = %q, want nlb (LoadBalancerType=network)", lb.Type)
	}
}

// TestBuildTerraformInfrastructureElasticBeanstalkSingleInstance covers a
// SingleInstance environment: AWS's own docs state plainly that a
// single-instance environment forces MinSize/MaxSize/desired capacity to 1
// regardless of any aws:autoscaling:asg setting, and has no load balancer at
// all -- this must win over the explicitly declared MinSize=2/MaxSize=6
// below, and no "lb" Children entry may be added.
func TestBuildTerraformInfrastructureElasticBeanstalkSingleInstance(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elastic_beanstalk_environment.dev",
						"type": "aws_elastic_beanstalk_environment",
						"name": "dev",
						"values": {
							"name": "dev-env",
							"application": "app",
							"setting": [
								{"namespace": "aws:autoscaling:launchconfiguration", "name": "InstanceType", "value": "t3.micro"},
								{"namespace": "aws:elasticbeanstalk:environment", "name": "EnvironmentType", "value": "SingleInstance"},
								{"namespace": "aws:autoscaling:asg", "name": "MinSize", "value": "2"},
								{"namespace": "aws:autoscaling:asg", "name": "MaxSize", "value": "6"}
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

	r0 := findResourceByName(infra, "dev")
	if r0 == nil {
		t.Fatal("dev resource not found")
	}
	if r0.Type != "ec2" || r0.InstanceType != "t3.micro" {
		t.Fatalf("dev = %+v, want Type=ec2 InstanceType=t3.micro", *r0)
	}
	if r0.Count != 1 {
		t.Errorf("dev.Count = %d, want 1 (SingleInstance forces exactly 1, ignoring MinSize/MaxSize)", r0.Count)
	}
	if r0.AutoScalingMax != 0 || r0.AutoScalingMin != 0 {
		t.Errorf("dev AutoScalingMax/Min = %d/%d, want 0/0 (must not read MinSize/MaxSize for SingleInstance)", r0.AutoScalingMax, r0.AutoScalingMin)
	}
	if len(r0.Children) != 0 {
		t.Errorf("dev children = %d, want 0 (SingleInstance has no load balancer)", len(r0.Children))
	}
}

// TestBuildTerraformInfrastructureElasticBeanstalkDefaults covers an
// environment declaring no relevant settings at all -- every dimension must
// fall back to AWS's own documented real defaults (EnvironmentType defaults
// to LoadBalanced, MinSize/MaxSize default to 1/4, LoadBalancerType defaults
// to classic/"elb"), and since neither real instance-type option is
// declared, InstanceType has no citable default and must stay unpriced
// (Type falls back to "elastic_beanstalk_environment_unresolved", mirroring
// aws_autoscaling_group's "autoscaling_group_unresolved" -- visible in the
// tree at $0 with an honest reason, not silently vanished the way this
// resource type used to be entirely).
func TestBuildTerraformInfrastructureElasticBeanstalkDefaults(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elastic_beanstalk_environment.bare",
						"type": "aws_elastic_beanstalk_environment",
						"name": "bare",
						"values": {
							"name": "bare-env",
							"application": "app"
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

	r0 := findResourceByName(infra, "bare")
	if r0 == nil {
		t.Fatal("bare resource not found -- must remain visible even fully unresolved")
	}
	if r0.Type != "elastic_beanstalk_environment_unresolved" {
		t.Errorf("bare.Type = %q, want elastic_beanstalk_environment_unresolved (no real instance-type default exists)", r0.Type)
	}
	if r0.AutoScalingMin != 1 || r0.AutoScalingMax != 4 {
		t.Errorf("bare AutoScalingMin/Max = %d/%d, want 1/4 (AWS's own documented LoadBalanced defaults)", r0.AutoScalingMin, r0.AutoScalingMax)
	}
	if len(r0.Children) != 1 || r0.Children[0].Type != "elb" {
		t.Fatalf("bare children = %+v, want one elb child (LoadBalancerType defaults to classic, EnvironmentType defaults to LoadBalanced)", r0.Children)
	}
}

// TestBuildTerraformInfrastructureElasticBeanstalkInstanceTypesPrecedence
// covers the real AWS-documented precedence rule: when both the newer
// aws:ec2:instances/InstanceTypes list and the older
// aws:autoscaling:launchconfiguration/InstanceType are declared, the newer
// option's first element wins.
func TestBuildTerraformInfrastructureElasticBeanstalkInstanceTypesPrecedence(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_elastic_beanstalk_environment.multi",
						"type": "aws_elastic_beanstalk_environment",
						"name": "multi",
						"values": {
							"name": "multi-env",
							"application": "app",
							"setting": [
								{"namespace": "aws:autoscaling:launchconfiguration", "name": "InstanceType", "value": "t2.micro"},
								{"namespace": "aws:ec2:instances", "name": "InstanceTypes", "value": "m5.large,m5.xlarge"}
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

	r0 := findResourceByName(infra, "multi")
	if r0 == nil {
		t.Fatal("multi resource not found")
	}
	if r0.InstanceType != "m5.large" {
		t.Errorf("multi.InstanceType = %q, want m5.large (the newer InstanceTypes option's first element wins over the legacy InstanceType)", r0.InstanceType)
	}
}

// TestConvertCFNElasticBeanstalkEnvironment covers CloudFormation's
// AWS::ElasticBeanstalk::Environment, whose OptionSettings list carries the
// same real Namespace/OptionName/Value triples as Terraform's setting block
// (confirmed against the real live CloudFormation registry schema).
func TestConvertCFNElasticBeanstalkEnvironment(t *testing.T) {
	data := []byte(`{
		"Resources": {
			"AppEnv": {
				"Type": "AWS::ElasticBeanstalk::Environment",
				"Properties": {
					"ApplicationName": "app",
					"OptionSettings": [
						{"Namespace": "aws:autoscaling:launchconfiguration", "OptionName": "InstanceType", "Value": "t3.small"},
						{"Namespace": "aws:elasticbeanstalk:environment", "OptionName": "EnvironmentType", "Value": "SingleInstance"}
					]
				}
			}
		}
	}`)

	infra, err := loadCloudFormationBytes(data, nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}

	r0 := findResourceByName(infra, "AppEnv")
	if r0 == nil {
		t.Fatal("AppEnv resource not found")
	}
	if r0.Type != "ec2" || r0.InstanceType != "t3.small" {
		t.Fatalf("AppEnv = %+v, want Type=ec2 InstanceType=t3.small", *r0)
	}
	if r0.Count != 1 {
		t.Errorf("AppEnv.Count = %d, want 1 (SingleInstance)", r0.Count)
	}
}

// TestConvertPulumiElasticBeanstalkEnvironment covers Pulumi's
// aws:elasticbeanstalk/environment:Environment, whose "settings" input
// carries the same real namespace/name/value triples as Terraform's setting
// block (pulumi-aws is generated straight from terraform-provider-aws).
func TestConvertPulumiElasticBeanstalkEnvironment(t *testing.T) {
	data := []byte(`{
		"deployment": {
			"resources": [
				{
					"urn": "urn:pulumi:stack::proj::aws:elasticbeanstalk/environment:Environment::app",
					"type": "aws:elasticbeanstalk/environment:Environment",
					"custom": true,
					"inputs": {
						"name": "app-env",
						"application": "app",
						"settings": [
							{"namespace": "aws:autoscaling:launchconfiguration", "name": "InstanceType", "value": "t3.large"},
							{"namespace": "aws:autoscaling:asg", "name": "MinSize", "value": "1"},
							{"namespace": "aws:autoscaling:asg", "name": "MaxSize", "value": "3"},
							{"namespace": "aws:elasticbeanstalk:environment", "name": "LoadBalancerType", "value": "application"}
						]
					}
				}
			]
		}
	}`)

	infra, err := loadPulumiBytes(data)
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}

	r0 := findResourceByName(infra, "app")
	if r0 == nil {
		t.Fatal("app resource not found")
	}
	if r0.Type != "ec2" || r0.InstanceType != "t3.large" {
		t.Fatalf("app = %+v, want Type=ec2 InstanceType=t3.large", *r0)
	}
	if r0.AutoScalingMin != 1 || r0.AutoScalingMax != 3 {
		t.Errorf("app AutoScalingMin/Max = %d/%d, want 1/3", r0.AutoScalingMin, r0.AutoScalingMax)
	}
	if len(r0.Children) != 1 || r0.Children[0].Type != "alb" {
		t.Fatalf("app children = %+v, want one alb child (LoadBalancerType=application)", r0.Children)
	}
}
