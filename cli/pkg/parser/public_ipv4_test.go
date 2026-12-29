package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// AWS bills a public IPv4 address per enabled zone of an internet-facing load
// balancer, per Fargate task that asks for one and per public RDS instance.
func TestPublicIPv4CountTerraformPlan(t *testing.T) {
	got := infraFromShowJSON(t, `{
"planned_values": {"root_module": {"resources": [
 {"address":"aws_subnet.p[0]","type":"aws_subnet","name":"p","values":{}},
 {"address":"aws_subnet.p[1]","type":"aws_subnet","name":"p","values":{}},
 {"address":"aws_subnet.p[2]","type":"aws_subnet","name":"p","values":{}},
 {"address":"aws_subnet.a","type":"aws_subnet","name":"a","values":{}},
 {"address":"aws_lb.splat","type":"aws_lb","name":"splat","values":{"load_balancer_type":"application"}},
 {"address":"aws_lb.unread","type":"aws_lb","name":"unread","values":{"load_balancer_type":"application","internal":null}},
 {"address":"aws_lb.private","type":"aws_lb","name":"private","values":{"load_balancer_type":"application","internal":true}},
 {"address":"aws_lb.maybe","type":"aws_lb","name":"maybe","values":{"load_balancer_type":"application"}},
 {"address":"aws_lb.six","type":"aws_lb","name":"six","values":{"load_balancer_type":"application","internal":false,"ip_address_type":"dualstack-without-public-ipv4"}},
 {"address":"aws_lb.net","type":"aws_lb","name":"net","values":{"load_balancer_type":"network","internal":false}},
 {"address":"aws_lb.eip","type":"aws_lb","name":"eip","values":{"load_balancer_type":"network","subnet_mapping":[{}]}},
 {"address":"aws_lb.gw","type":"aws_lb","name":"gw","values":{"load_balancer_type":"gateway"}},
 {"address":"aws_lb.known","type":"aws_lb","name":"known","values":{"load_balancer_type":"application","subnets":["subnet-1","subnet-2","subnet-3","subnet-4"]}},
 {"address":"aws_elb.classic","type":"aws_elb","name":"classic","values":{"availability_zones":["us-east-1a","us-east-1b"]}},
 {"address":"aws_ecs_service.pub","type":"aws_ecs_service","name":"pub","values":{"launch_type":"FARGATE","desired_count":2,"network_configuration":[{"assign_public_ip":true}]}},
 {"address":"aws_ecs_service.priv","type":"aws_ecs_service","name":"priv","values":{"launch_type":"FARGATE","network_configuration":[{"assign_public_ip":false}]}},
 {"address":"aws_ecs_service.ec2","type":"aws_ecs_service","name":"ec2","values":{"launch_type":"EC2","network_configuration":[{"assign_public_ip":true}]}},
 {"address":"aws_db_instance.pub","type":"aws_db_instance","name":"pub","values":{"instance_class":"db.t4g.micro","engine":"postgres","allocated_storage":20,"publicly_accessible":true}},
 {"address":"aws_db_instance.priv","type":"aws_db_instance","name":"priv","values":{"instance_class":"db.t4g.micro","engine":"postgres","allocated_storage":20}}
]}},
"configuration": {"root_module": {"resources": [
 {"address":"aws_lb.splat","type":"aws_lb","expressions":{"subnets":{"references":["aws_subnet.p"]}}},
 {"address":"aws_lb.unread","type":"aws_lb","expressions":{"subnets":{"references":["var.subnets"]}}},
 {"address":"aws_lb.private","type":"aws_lb","expressions":{"internal":{"constant_value":true},"subnets":{"references":["aws_subnet.p"]}}},
 {"address":"aws_lb.maybe","type":"aws_lb","expressions":{"internal":{"references":["module.x.internal","module.x"]}}},
 {"address":"aws_lb.six","type":"aws_lb","expressions":{"internal":{"constant_value":false}}},
 {"address":"aws_lb.net","type":"aws_lb","expressions":{"internal":{"constant_value":false},"subnets":{"references":["aws_subnet.a.id","aws_subnet.a"]}}},
 {"address":"aws_lb.eip","type":"aws_lb","expressions":{"subnet_mapping":[{"subnet_id":{"references":["aws_subnet.a.id","aws_subnet.a"]},"allocation_id":{"references":["aws_eip.e.id","aws_eip.e"]}}]}},
 {"address":"aws_lb.gw","type":"aws_lb","expressions":{}},
 {"address":"aws_lb.known","type":"aws_lb","expressions":{"subnets":{"references":["var.subnets"]}}},
 {"address":"aws_elb.classic","type":"aws_elb","expressions":{}}
]}}}`)
	for address, want := range map[string]int{
		"aws_lb.splat": 3, "aws_lb.unread": 2, "aws_lb.private": 0, "aws_lb.maybe": 0, "aws_lb.six": 0,
		"aws_lb.net": 1, "aws_lb.eip": 0, "aws_lb.gw": 0, "aws_lb.known": 4, "aws_elb.classic": 2,
		"aws_ecs_service.pub": 1, "aws_ecs_service.priv": 0, "aws_ecs_service.ec2": 0,
		"aws_db_instance.pub": 1, "aws_db_instance.priv": 0,
	} {
		r, ok := got[address]
		if !ok {
			t.Errorf("%s is missing", address)
		} else if r.PublicIPv4Count != want {
			t.Errorf("%s (%s): %d public addresses, want %d", address, r.Type, r.PublicIPv4Count, want)
		}
	}
}

// State keeps both forms of the zones, and a static scan can't resolve every
// "internal".
func TestPublicIPv4CountFromValues(t *testing.T) {
	two := []interface{}{map[string]interface{}{"subnet_id": "a"}, map[string]interface{}{"subnet_id": "b"}}
	for name, tc := range map[string]struct {
		values map[string]interface{}
		want   int
	}{
		"both forms":           {map[string]interface{}{"internal": false, "subnets": []interface{}{"a", "b"}, "subnet_mapping": two}, 2},
		"unresolved internal":  {map[string]interface{}{"internal": unknownValue}, 0},
		"internal not written": {map[string]interface{}{}, 2},
	} {
		if got := terraformPublicIPv4Count("alb", tc.values); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

func TestPublicIPv4CountCloudFormationAndPulumi(t *testing.T) {
	cfn, err := loadCloudFormationBytes([]byte(`{"Resources": {
 "Public": {"Type":"AWS::ElasticLoadBalancingV2::LoadBalancer","Properties":{"Subnets":[{"Ref":"A"},{"Ref":"B"},{"Ref":"C"}]}},
 "Internal": {"Type":"AWS::ElasticLoadBalancingV2::LoadBalancer","Properties":{"Scheme":"internal","Subnets":["a","b"]}},
 "Unknown": {"Type":"AWS::ElasticLoadBalancingV2::LoadBalancer","Properties":{"Scheme":{"Fn::GetAtt":["X","Y"]}}},
 "Own": {"Type":"AWS::ElasticLoadBalancingV2::LoadBalancer","Properties":{"Type":"network","SubnetMappings":[{"SubnetId":"a","AllocationId":"e"}]}},
 "Classic": {"Type":"AWS::ElasticLoadBalancing::LoadBalancer","Properties":{"AvailabilityZones":["a","b"]}},
 "Db": {"Type":"AWS::RDS::DBInstance","Properties":{"DBInstanceClass":"db.t4g.micro","Engine":"postgres","AllocatedStorage":"20","PubliclyAccessible":true}},
 "Service": {"Type":"AWS::ECS::Service","Properties":{"LaunchType":"FARGATE","NetworkConfiguration":{"AwsvpcConfiguration":{"AssignPublicIp":"ENABLED"}}}}
}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	pulumi, err := loadPulumiBytes([]byte(`{"deployment": {"resources": [
 {"urn":"urn:pulumi:s::p::aws:lb/loadBalancer:LoadBalancer::Public","type":"aws:lb/loadBalancer:LoadBalancer","custom":true,"inputs":{"subnets":["a","b","c"]},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:lb/loadBalancer:LoadBalancer::Internal","type":"aws:lb/loadBalancer:LoadBalancer","custom":true,"inputs":{"internal":true,"subnets":["a","b"]},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:lb/loadBalancer:LoadBalancer::Own","type":"aws:lb/loadBalancer:LoadBalancer","custom":true,"inputs":{"loadBalancerType":"network","subnetMappings":[{"subnetId":"a","allocationId":"e"}]},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:rds/instance:Instance::Db","type":"aws:rds/instance:Instance","custom":true,"inputs":{"instanceClass":"db.t4g.micro","engine":"postgres","allocatedStorage":20,"publiclyAccessible":true},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:ecs/service:Service::Service","type":"aws:ecs/service:Service","custom":true,"inputs":{"launchType":"FARGATE","networkConfiguration":{"assignPublicIp":true}},"outputs":{}}
]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for format, tc := range map[string]struct {
		infra model.Infrastructure
		want  map[string]int
	}{
		"CloudFormation": {cfn, map[string]int{"Public": 3, "Internal": 0, "Unknown": 0, "Own": 0, "Classic": 2, "Db": 1, "Service": 1}},
		"Pulumi":         {pulumi, map[string]int{"Public": 3, "Internal": 0, "Own": 0, "Db": 1, "Service": 1}},
	} {
		seen := map[string]int{}
		for _, r := range flattenResources(tc.infra.Resources) {
			seen[r.Name] = r.PublicIPv4Count
		}
		for name, want := range tc.want {
			if got, ok := seen[name]; !ok || got != want {
				t.Errorf("%s %s: %d public addresses (found %v), want %d", format, name, got, ok, want)
			}
		}
	}
}

func TestPublicIPv4CountBeanstalkLoadBalancer(t *testing.T) {
	setting := func(ns, name, value string) beanstalkSetting {
		return beanstalkSetting{namespace: ns, name: name, value: value}
	}
	alb := setting("aws:elasticbeanstalk:environment", "LoadBalancerType", "application")
	for _, tc := range []struct {
		settings []beanstalkSetting
		want     int
	}{
		{[]beanstalkSetting{alb}, 2},
		{[]beanstalkSetting{alb, setting("aws:ec2:vpc", "ELBSubnets", "a, b,c")}, 3},
		{[]beanstalkSetting{alb, setting("aws:ec2:vpc", "ELBScheme", "internal")}, 0},
	} {
		if got := elasticBeanstalkEnvironmentResource(tc.settings, "e", "").Children[0].PublicIPv4Count; got != tc.want {
			t.Errorf("%v: %d, want %d", tc.settings, got, tc.want)
		}
	}
}
