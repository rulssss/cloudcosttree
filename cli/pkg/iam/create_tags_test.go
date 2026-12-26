package iam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func planInstances(t *testing.T, changes string) []ResourceInstance {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(p, []byte(`{"format_version":"1.2","resource_changes":[`+changes+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	scan, err := ScanTerraformPlan(p)
	if err != nil {
		t.Fatal(err)
	}
	return scan.Instances
}

func plannedActions(t *testing.T, typ, verb, before, after string) []string {
	t.Helper()
	return LookupInstances(planInstances(t, `{"address":"`+typ+`.x","type":"`+typ+`","name":"x","change":{"actions":["`+verb+`"],"before":`+before+`,"after":`+after+`,"after_unknown":{}}}`)).Actions
}

// AWS authorizes the tag action on a create that carries tags.
func TestCreateWithTagsGetsTheTagAction(t *testing.T) {
	for _, tt := range []struct{ typ, after, action string }{
		{"aws_db_instance", `{"tags":{"a":"b"}}`, "rds:AddTagsToResource"},
		{"aws_instance", `{"tags_all":{"a":"b"}}`, "ec2:CreateTags"}, // default_tags
		{"aws_autoscaling_group", `{"tag":[{"key":"a"}]}`, "autoscaling:CreateOrUpdateTags"},
		{"aws_ssm_activation", `{"tags":{"a":"b"}}`, "ssm:AddTagsToResource"},
		{"aws_ssoadmin_permission_set", `{"tags":{"a":"b"}}`, "sso:TagResource"},
	} {
		if got := plannedActions(t, tt.typ, "create", "null", tt.after); !contains(got, tt.action) {
			t.Errorf("%s created with tags lacks %s: %v", tt.typ, tt.action, got)
		}
		if got := plannedActions(t, tt.typ, "create", "null", `{"tags":{},"tags_all":{}}`); contains(got, tt.action) {
			t.Errorf("%s created without tags got %s", tt.typ, tt.action)
		}
		if got := plannedActions(t, tt.typ, "delete", tt.after, "null"); contains(got, tt.action) {
			t.Errorf("%s deleted got %s", tt.typ, tt.action)
		}
	}
	got := plannedActions(t, "aws_ecr_repository", "create", "null", `{"tags":{"a":"b"}}`)
	if !contains(got, "ecr:TagResource") || contains(got, "ecr:UntagResource") || contains(got, "ecr:PutImageTagMutability") {
		t.Errorf("only adding tags is needed: %v", got)
	}
}

func TestRDSSettingActions(t *testing.T) {
	const role = `"arn:aws:iam::111122223333:role/r"`
	for _, tt := range []struct {
		name, typ, verb, before, after string
		want, not                      string // space-separated
	}{
		{"monitoring role on create", "aws_db_instance", "create", "null", `{"monitoring_role_arn":` + role + `}`, "iam:PassRole", ""},
		{"no role", "aws_db_instance", "create", "null", `{"engine":"postgres"}`, "", "iam:PassRole"},
		{"monitoring role removed", "aws_db_instance", "update", `{"monitoring_role_arn":` + role + `}`, `{"monitoring_role_arn":null}`, "", "iam:PassRole"},
		{"an unrelated change", "aws_db_instance", "update", `{"monitoring_role_arn":` + role + `,"port":1}`, `{"monitoring_role_arn":` + role + `,"port":2}`, "", "iam:PassRole"},
		{"cluster member", "aws_rds_cluster_instance", "create", "null", `{"monitoring_role_arn":` + role + `}`, "iam:PassRole", ""},
		{"cluster roles on create", "aws_rds_cluster", "create", "null", `{"iam_roles":[` + role + `]}`, "rds:AddRoleToDBCluster iam:PassRole", "rds:RemoveRoleFromDBCluster"},
		{"cluster role removed", "aws_rds_cluster", "update", `{"iam_roles":[` + role + `]}`, `{"iam_roles":[]}`, "rds:RemoveRoleFromDBCluster iam:PassRole", ""},
		{"neptune roles", "aws_neptune_cluster", "create", "null", `{"iam_roles":[` + role + `]}`, "rds:AddRoleToDBCluster iam:PassRole", ""},
		{"data API turned on", "aws_rds_cluster", "update", `{"enable_http_endpoint":false}`, `{"enable_http_endpoint":true}`, "rds:EnableHttpEndpoint", ""},
		{"data API on create", "aws_rds_cluster", "create", "null", `{"enable_http_endpoint":true}`, "rds:CreateDBCluster", "rds:EnableHttpEndpoint"},
		{"replica promoted", "aws_rds_cluster", "update", `{"replication_source_identifier":"a"}`, `{"replication_source_identifier":""}`, "rds:PromoteReadReplicaDBCluster", ""},
		{"leaving a global cluster", "aws_docdb_cluster", "update", `{"global_cluster_identifier":"g"}`, `{"global_cluster_identifier":null}`, "rds:RemoveFromGlobalCluster", ""},
		{"deleting a global member", "aws_rds_cluster", "delete", `{"global_cluster_identifier":"g"}`, "null", "rds:RemoveFromGlobalCluster", ""},
		{"deleting a plain cluster", "aws_rds_cluster", "delete", `{"engine":"aurora-mysql"}`, "null", "", "rds:RemoveFromGlobalCluster"},
		{"last replica instance", "aws_rds_cluster_instance", "delete", `{"force_destroy":true}`, "null", "rds:PromoteReadReplicaDBCluster", ""},
		{"a member kept", "aws_rds_cluster_instance", "delete", `{"force_destroy":false}`, "null", "", "rds:PromoteReadReplicaDBCluster"},
		{"global cluster by force", "aws_rds_global_cluster", "delete", `{"force_destroy":true}`, "null", "rds:RemoveFromGlobalCluster", ""},
		{"docdb global cluster", "aws_docdb_global_cluster", "delete", `{}`, "null", "rds:RemoveFromGlobalCluster", ""},
		{"proxy", "aws_db_proxy", "create", "null", `{"role_arn":` + role + `}`, "iam:PassRole", ""},
	} {
		got := plannedActions(t, tt.typ, tt.verb, tt.before, tt.after)
		for _, a := range strings.Fields(tt.want) {
			if !contains(got, a) {
				t.Errorf("%s: lacks %s: %v", tt.name, a, got)
			}
		}
		for _, a := range strings.Fields(tt.not) {
			if contains(got, a) {
				t.Errorf("%s: got %s", tt.name, a)
			}
		}
	}
}

func TestOpenSearchVPCSetupNote(t *testing.T) {
	domain := func(verb, attrs string) []string {
		other := "null"
		before, after := other, attrs
		if verb == "delete" {
			before, after = attrs, other
		}
		return SetupNotes(LookupInstances(planInstances(t, `{"address":"aws_opensearch_domain.x","type":"aws_opensearch_domain","name":"x","change":{"actions":["`+verb+`"],"before":`+before+`,"after":`+after+`,"after_unknown":{}}}`)))
	}
	const vpc = `{"vpc_options":[{"subnet_ids":["s"]}]}`
	if n := domain("create", vpc); len(n) != 1 || !strings.Contains(n[0], "AWSServiceRoleForAmazonOpenSearchService") {
		t.Errorf("a new VPC domain: %v", n)
	}
	if n := domain("create", `{"domain_name":"d"}`); n != nil {
		t.Errorf("no VPC: %v", n)
	}
	if n := domain("delete", vpc); n != nil {
		t.Errorf("a delete: %v", n)
	}
	withRole := []ResourceInstance{
		{Type: "aws_opensearch_domain", Name: "x", Action: ActionAll, Declared: map[string]bool{"vpcoptions": true}},
		{Type: "aws_iam_service_linked_role", Name: "es", Action: ActionAll},
	}
	if n := SetupNotes(LookupInstances(withRole)); n != nil {
		t.Errorf("the role is in the code: %v", n)
	}
	withRole[1].Attrs = map[string]string{"awsservicename": "autoscaling.amazonaws.com"}
	if n := SetupNotes(LookupInstances(withRole)); len(n) != 1 {
		t.Errorf("another service's role: %v", n)
	}
}

// A real plan marks computed settings unknown when the code leaves them out.
func TestUnsetComputedSettingsBringNoAction(t *testing.T) {
	scan := func(expressions, providers string) []string {
		p := filepath.Join(t.TempDir(), "plan.json")
		if err := os.WriteFile(p, []byte(`{"format_version":"1.2","resource_changes":[{"address":"aws_db_instance.x","mode":"managed","type":"aws_db_instance","name":"x","change":{"actions":["create"],"before":null,"after":{"engine":"postgres"},"after_unknown":{"monitoring_role_arn":true,"tags_all":true}}}],
"configuration":{"provider_config":{`+providers+`},"root_module":{"resources":[{"address":"aws_db_instance.x","mode":"managed","type":"aws_db_instance","name":"x","expressions":{`+expressions+`}}]}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := ScanTerraformPlan(p)
		if err != nil {
			t.Fatal(err)
		}
		return LookupInstances(res.Instances).Actions
	}
	if got := scan(``, ``); contains(got, "iam:PassRole") || contains(got, "rds:AddTagsToResource") {
		t.Errorf("neither is set: %v", got)
	}
	if got := scan(`"monitoring_role_arn":{"references":["aws_iam_role.m.arn"]},"tags":{"references":["var.t"]}`, ``); !contains(got, "iam:PassRole") || !contains(got, "rds:AddTagsToResource") {
		t.Errorf("both are set: %v", got)
	}
	if got := scan(``, `"aws":{"name":"aws","expressions":{"default_tags":[{"tags":{"references":["var.t"]}}]}}`); !contains(got, "rds:AddTagsToResource") {
		t.Errorf("default_tags: %v", got)
	}
}

func TestDomainChangePassesItsRole(t *testing.T) {
	if got := plannedActions(t, "aws_db_instance", "update", `{"domain":"d-1","domain_iam_role_name":"ad"}`, `{"domain":"d-2","domain_iam_role_name":"ad"}`); !contains(got, "iam:PassRole") {
		t.Errorf("the role is sent with the domain: %v", got)
	}
}

// These creates call their own update: a first apply fails without its actions.
func TestCreateGetsTheActionsItsFollowUpCallsNeed(t *testing.T) {
	for typ, actions := range map[string][]string{
		"aws_security_group":              {"ec2:RevokeSecurityGroupEgress", "ec2:AuthorizeSecurityGroupIngress", "ec2:AuthorizeSecurityGroupEgress"},
		"aws_vpc":                         {"ec2:ModifyVpcAttribute"},
		"aws_subnet":                      {"ec2:ModifySubnetAttribute"},
		"aws_db_parameter_group":          {"rds:ModifyDBParameterGroup"},
		"aws_rds_cluster_parameter_group": {"rds:ModifyDBClusterParameterGroup"},
	} {
		got := plannedActions(t, typ, "create", "null", `{}`)
		for _, a := range actions {
			if !contains(got, a) {
				t.Errorf("%s create lacks %s: %v", typ, a, got)
			}
		}
	}
}

func TestDeleteLooksForLeftoverNetworkInterfaces(t *testing.T) {
	for _, typ := range []string{"aws_security_group", "aws_subnet", "aws_default_subnet"} {
		if got := plannedActions(t, typ, "delete", `{}`, "null"); !contains(got, "ec2:DescribeNetworkInterfaces") {
			t.Errorf("%s delete lacks ec2:DescribeNetworkInterfaces: %v", typ, got)
		}
	}
}
