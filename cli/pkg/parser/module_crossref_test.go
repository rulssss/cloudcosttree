package parser

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// wrapFixtureInModule rewrites a root-module `terraform show -json` fixture
// into the shape Terraform really emits when every resource is declared
// inside `module "<name>"`: planned_values addresses become fully qualified
// ("module.<name>.<type>.<name>") under child_modules, while the
// configuration side moves under module_calls.<name>.module with its
// addresses AND expression references left module-relative — exactly the
// asymmetry that made every config-graph cross-reference resolver miss
// resources declared in a module.
func wrapFixtureInModule(t *testing.T, data []byte, module string) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("fixture is not valid JSON: %v", err)
	}
	prefix := "module." + module + "."

	if pv, ok := doc["planned_values"].(map[string]any); ok {
		if root, ok := pv["root_module"].(map[string]any); ok {
			resources, _ := root["resources"].([]any)
			for _, r := range resources {
				res := r.(map[string]any)
				res["address"] = prefix + res["address"].(string)
			}
			pv["root_module"] = map[string]any{
				"child_modules": []any{map[string]any{
					"address":   "module." + module,
					"resources": resources,
				}},
			}
		}
	}
	if cfg, ok := doc["configuration"].(map[string]any); ok {
		if root, ok := cfg["root_module"].(map[string]any); ok {
			cfg["root_module"] = map[string]any{
				"module_calls": map[string]any{
					module: map[string]any{"module": root},
				},
			}
		}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal wrapped fixture: %v", err)
	}
	return out
}

func mustShow(t *testing.T, data []byte) terraformShow {
	t.Helper()
	var show terraformShow
	if err := json.Unmarshal(data, &show); err != nil {
		t.Fatalf("unmarshal show: %v", err)
	}
	return show
}

// crossRefCase is one config-graph resolver plus a minimal root-module
// fixture that makes it resolve something. run normalizes the resolver's
// result to address -> printable value; valuesAreAddresses marks resolvers
// whose values are themselves resource addresses (and so must also gain
// the module prefix).
type crossRefCase struct {
	name               string
	fixture            string
	run                func(terraformShow) map[string]string
	valuesAreAddresses bool
}

func stringify[V any](m map[string]V) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = fmt.Sprintf("%+v", v)
	}
	return out
}

var crossRefCases = []crossRefCase{
	{
		name: "association parent (lb listener -> lb)",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_lb.main", "type": "aws_lb", "name": "main", "values": {"load_balancer_type": "application"}},
				{"address": "aws_lb_listener.http", "type": "aws_lb_listener", "name": "http", "values": {"port": 80}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_lb_listener.http", "type": "aws_lb_listener", "expressions": {
					"load_balancer_arn": {"references": ["aws_lb.main.arn", "aws_lb.main"]}
				}}
			]}}
		}`,
		run:                func(s terraformShow) map[string]string { return associationReferenceParents(s) },
		valuesAreAddresses: true,
	},
	{
		name: "ECS service -> task definition (Fargate dedup)",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_ecs_task_definition.app", "type": "aws_ecs_task_definition", "name": "app", "values": {"family": "app", "cpu": "256", "memory": "512"}},
				{"address": "aws_ecs_service.app", "type": "aws_ecs_service", "name": "app", "values": {"desired_count": 1}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_ecs_service.app", "type": "aws_ecs_service", "expressions": {
					"task_definition": {"references": ["aws_ecs_task_definition.app.arn", "aws_ecs_task_definition.app"]}
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(referencedFargateTaskDefinitionAddresses(s)) },
	},
	{
		name: "Kinesis consumer -> stream shard count",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_kinesis_stream.s", "type": "aws_kinesis_stream", "name": "s", "values": {"shard_count": 4}},
				{"address": "aws_kinesis_stream_consumer.c", "type": "aws_kinesis_stream_consumer", "name": "c", "values": {}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_kinesis_stream_consumer.c", "type": "aws_kinesis_stream_consumer", "expressions": {
					"stream_arn": {"references": ["aws_kinesis_stream.s.arn", "aws_kinesis_stream.s"]}
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string {
			// The stream's own address is checked apart (it gets the module
			// prefix, see TestKinesisConsumerStreamAddress).
			out := map[string]int{}
			for consumer, ref := range kinesisConsumerShardCounts(s) {
				out[consumer] = ref.shards
			}
			return stringify(out)
		},
	},
	{
		name: "ASG -> launch template instance type",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_launch_template.lt", "type": "aws_launch_template", "name": "lt", "values": {"instance_type": "t3.micro"}},
				{"address": "aws_autoscaling_group.asg", "type": "aws_autoscaling_group", "name": "asg", "values": {"desired_capacity": 2}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_autoscaling_group.asg", "type": "aws_autoscaling_group", "expressions": {
					"launch_template": [{"id": {"references": ["aws_launch_template.lt.id", "aws_launch_template.lt"]}}]
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(asgLaunchTemplateInstanceTypes(s)) },
	},
	{
		name: "EIP -> instance (no double public IPv4)",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_instance.web", "type": "aws_instance", "name": "web", "values": {"instance_type": "t3.micro"}},
				{"address": "aws_eip.ip", "type": "aws_eip", "name": "ip", "values": {}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_eip.ip", "type": "aws_eip", "expressions": {
					"instance": {"references": ["aws_instance.web.id", "aws_instance.web"]}
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(eipAssociatedInstanceAddrs(s)) },
	},
	{
		name: "Client VPN association -> endpoint",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_ec2_client_vpn_endpoint.vpn", "type": "aws_ec2_client_vpn_endpoint", "name": "vpn", "values": {}},
				{"address": "aws_ec2_client_vpn_network_association.a", "type": "aws_ec2_client_vpn_network_association", "name": "a", "values": {}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_ec2_client_vpn_network_association.a", "type": "aws_ec2_client_vpn_network_association", "expressions": {
					"client_vpn_endpoint_id": {"references": ["aws_ec2_client_vpn_endpoint.vpn.id", "aws_ec2_client_vpn_endpoint.vpn"]}
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(clientVPNAssociationCounts(s)) },
	},
	{
		name: "RDS read replica -> source attributes",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_db_instance.src", "type": "aws_db_instance", "name": "src", "values": {"engine": "mysql", "allocated_storage": 100, "storage_type": "gp3", "instance_class": "db.t3.micro"}},
				{"address": "aws_db_instance.replica", "type": "aws_db_instance", "name": "replica", "values": {"instance_class": "db.t3.micro"}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_db_instance.src", "type": "aws_db_instance", "expressions": {}},
				{"address": "aws_db_instance.replica", "type": "aws_db_instance", "expressions": {
					"replicate_source_db": {"references": ["aws_db_instance.src.identifier", "aws_db_instance.src"]}
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(rdsReplicaSourceAttributes(s)) },
	},
	{
		name: "RDS proxy target -> instance class",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_db_proxy.p", "type": "aws_db_proxy", "name": "p", "values": {"engine_family": "MYSQL"}},
				{"address": "aws_db_instance.db", "type": "aws_db_instance", "name": "db", "values": {"instance_class": "db.r6g.large", "engine": "mysql"}},
				{"address": "aws_db_proxy_target.t", "type": "aws_db_proxy_target", "name": "t", "values": {}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_db_proxy_target.t", "type": "aws_db_proxy_target", "expressions": {
					"db_proxy_name": {"references": ["aws_db_proxy.p.name", "aws_db_proxy.p"]},
					"db_instance_identifier": {"references": ["aws_db_instance.db.identifier", "aws_db_instance.db"]}
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(rdsProxyTargetInstanceClasses(s)) },
	},
	{
		name: "Aurora cluster instance -> cluster storage type",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_rds_cluster.c", "type": "aws_rds_cluster", "name": "c", "values": {"engine": "aurora-postgresql", "storage_type": "aurora-iopt1"}},
				{"address": "aws_rds_cluster_instance.i", "type": "aws_rds_cluster_instance", "name": "i", "values": {"instance_class": "db.r6g.large"}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_rds_cluster_instance.i", "type": "aws_rds_cluster_instance", "expressions": {
					"cluster_identifier": {"references": ["aws_rds_cluster.c.id", "aws_rds_cluster.c"]}
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(rdsClusterInstanceStorageTypes(s)) },
	},
	{
		name: "Cloud Map service -> ECS task count",
		fixture: `{
			"planned_values": {"root_module": {"resources": [
				{"address": "aws_service_discovery_service.sd", "type": "aws_service_discovery_service", "name": "sd", "values": {}},
				{"address": "aws_ecs_service.svc", "type": "aws_ecs_service", "name": "svc", "values": {"desired_count": 3}}
			]}},
			"configuration": {"root_module": {"resources": [
				{"address": "aws_ecs_service.svc", "type": "aws_ecs_service", "expressions": {
					"service_registries": [{"registry_arn": {"references": ["aws_service_discovery_service.sd.arn", "aws_service_discovery_service.sd"]}}]
				}}
			]}}
		}`,
		run: func(s terraformShow) map[string]string { return stringify(cloudMapRegisteredInstances(s)) },
	},
	{
		name:    "API Gateway HTTP API -> simple Lambda proxy target",
		fixture: string(httpAPIFixture("", "", "")),
		run:     func(s terraformShow) map[string]string { return apiGatewayLambdaProxyTargets(s) },
	},
}

// TestCrossReferenceResolversWorkInsideModules pins that every config-graph
// cross-reference resolver gives the same answer for resources declared in
// a child module as for the same resources declared at the root, with
// addresses qualified by the module path. Before the fix every case below
// resolved nothing inside a module (the root-level fixture always did),
// which for ECS meant a modular service + task definition were each charged
// the full Fargate compute.
func TestCrossReferenceResolversWorkInsideModules(t *testing.T) {
	for _, tc := range crossRefCases {
		t.Run(tc.name, func(t *testing.T) {
			root := tc.run(mustShow(t, []byte(tc.fixture)))
			if len(root) == 0 {
				t.Fatalf("fixture resolves nothing even at the root module; fix the fixture first")
			}

			want := map[string]string{}
			for k, v := range root {
				if tc.valuesAreAddresses {
					v = "module.svc." + v
				}
				want["module.svc."+k] = v
			}

			got := tc.run(mustShow(t, wrapFixtureInModule(t, []byte(tc.fixture), "svc")))
			if fmt.Sprint(sortedPairs(got)) != fmt.Sprint(sortedPairs(want)) {
				t.Errorf("inside module.svc:\n got  %v\n want %v", sortedPairs(got), sortedPairs(want))
			}
		})
	}
}

func sortedPairs(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+" => "+v)
	}
	sort.Strings(out)
	return out
}

// TestModularECSServiceAndTaskDefinitionChargedOnce is the user-visible
// end-to-end form of the ECS case: a Fargate service and its task
// definition declared in a module (the real aws-dockerized-api layout that
// exposed this) must price the compute once, on the service.
func TestModularECSServiceAndTaskDefinitionChargedOnce(t *testing.T) {
	var ecs crossRefCase
	for _, tc := range crossRefCases {
		if strings.HasPrefix(tc.name, "ECS service") {
			ecs = tc
		}
	}
	infra, err := buildTerraformInfrastructure(wrapFixtureInModule(t, []byte(ecs.fixture), "ecs"))
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	var taskDef *model.Resource
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Address == "module.ecs.aws_ecs_task_definition.app" {
				taskDef = &rs[i]
			}
			walk(rs[i].Children)
		}
	}
	walk(infra.Resources)
	if taskDef == nil {
		t.Fatalf("task definition not found in parsed infrastructure")
	}
	if taskDef.Type != "ecs_task_definition_referenced" {
		t.Errorf("modular task definition Type = %q, want ecs_task_definition_referenced (priced through its service, not a second time)", taskDef.Type)
	}
}

func TestIsResourceReference(t *testing.T) {
	cases := map[string]bool{
		"aws_lb.main":                    true,
		"aws_lb.main.arn":                true,
		"aws_instance.web[0]":            true,
		"var.region":                     false,
		"local.name":                     false,
		"module.vpc.vpc_id":              false,
		"data.aws_iam_policy_document.x": false,
		"count.index":                    false,
		"each.key":                       false,
		"path.module":                    false,
		"self.id":                        false,
		"terraform.workspace":            false,
		"bare":                           false,
	}
	for ref, want := range cases {
		if got := isResourceReference(ref); got != want {
			t.Errorf("isResourceReference(%q) = %v, want %v", ref, got, want)
		}
	}
}
