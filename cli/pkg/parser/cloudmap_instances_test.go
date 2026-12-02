package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func findResource(rs []model.Resource, pred func(model.Resource) bool) (model.Resource, bool) {
	for _, r := range rs {
		if pred(r) {
			return r, true
		}
		if c, ok := findResource(r.Children, pred); ok {
			return c, true
		}
	}
	return model.Resource{}, false
}

// AWS bills a Cloud Map service per registered instance; for ECS that's one
// per running task (FinanzasRosa D: 1 Fargate task -> 1 instance).
func TestCFNCloudMapServiceGetsTheECSTaskCount(t *testing.T) {
	tmpl := []byte(`{
	  "Resources": {
	    "Disc": {"Type": "AWS::ServiceDiscovery::Service", "Properties": {"Name": "api"}},
	    "Other": {"Type": "AWS::ServiceDiscovery::Service", "Properties": {"Name": "unused"}},
	    "Svc": {"Type": "AWS::ECS::Service", "Properties": {"DesiredCount": 3, "LaunchType": "FARGATE",
	      "ServiceRegistries": [{"RegistryArn": {"Fn::GetAtt": ["Disc", "Arn"]}}]}}
	  }
	}`)
	infra, err := loadCloudFormationBytes(tmpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	disc, ok := findResource(infra.Resources, func(r model.Resource) bool { return r.Name == "Disc" })
	if !ok || !disc.CloudMapInstancesKnown || disc.CloudMapRegisteredInstances != 3 {
		t.Errorf("Disc: found=%v known=%v instances=%d; want 3 known", ok, disc.CloudMapInstancesKnown, disc.CloudMapRegisteredInstances)
	}
	other, _ := findResource(infra.Resources, func(r model.Resource) bool { return r.Name == "Other" })
	if other.CloudMapInstancesKnown {
		t.Errorf("a service nothing registers into must stay unknown")
	}
}

func TestTerraformCloudMapServiceGetsTheECSTaskCount(t *testing.T) {
	data := []byte(`{
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_service_discovery_service.api", "type": "aws_service_discovery_service", "name": "api", "values": {"name": "api"}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "name": "api", "values": {"desired_count": 2, "launch_type": "FARGATE"}}
		]}},
		"configuration": {"root_module": {"resources": [
			{"address": "aws_service_discovery_service.api", "type": "aws_service_discovery_service", "expressions": {}},
			{"address": "aws_ecs_service.api", "type": "aws_ecs_service", "expressions": {
				"desired_count": {"constant_value": 2},
				"service_registries": [
					{"registry_arn": {"references": ["aws_service_discovery_service.api.arn", "aws_service_discovery_service.api"]}}
				]
			}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	disc, ok := findResource(infra.Resources, func(r model.Resource) bool { return r.Address == "aws_service_discovery_service.api" })
	if !ok || !disc.CloudMapInstancesKnown || disc.CloudMapRegisteredInstances != 2 {
		t.Errorf("found=%v known=%v instances=%d (type %q); want 2 known", ok, disc.CloudMapInstancesKnown, disc.CloudMapRegisteredInstances, disc.Type)
	}
}

func TestCognitoUserPoolTierIsRead(t *testing.T) {
	infra, err := loadCloudFormationBytes([]byte(`{"Resources": {"Users": {"Type": "AWS::Cognito::UserPool", "Properties": {"UserPoolTier": "LITE"}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := findResource(infra.Resources, func(r model.Resource) bool { return r.Name == "Users" }); u.CognitoUserPoolTier != "LITE" {
		t.Errorf("CFN tier = %q, want LITE", u.CognitoUserPoolTier)
	}
	tf, err := buildTerraformInfrastructure([]byte(`{"planned_values": {"root_module": {"resources": [
		{"address": "aws_cognito_user_pool.users", "type": "aws_cognito_user_pool", "name": "users", "values": {"user_pool_tier": "PLUS"}}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := findResource(tf.Resources, func(r model.Resource) bool { return r.Name == "users" }); u.CognitoUserPoolTier != "PLUS" || u.Type != "cognito_user_pool" {
		t.Errorf("TF: type %q tier %q, want cognito_user_pool / PLUS", u.Type, u.CognitoUserPoolTier)
	}
}
