package iam

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const otherAccount = "in another account, where iam:PassRole doesn't reach"

// notPassed are the arguments with a role's name that roleArguments leaves
// out, normalized, wherever they are in the resource (CloudFormation's
// included).
var notPassed = map[string]map[string]string{
	"aws_db_instance":                                  {"associatedroles": "the block around the roles"},
	"aws_rds_cluster":                                  {"associatedroles": "the block around the roles"},
	"aws_neptune_cluster":                              {"associatedroles": "the block around the roles"},
	"aws_kendra_data_source":                           {"credentials": "a secret"},
	"aws_pipes_pipe":                                   {"credentials": "the block around a secret"},
	"aws_arcregionswitch_plan":                         {"crossaccountrole": otherAccount, "approvalrole": "who may approve, not a role the service runs as"},
	"aws_bedrockagent_flow":                            {"role": "a chat message's author"},
	"aws_budgets_budget_action":                        {"roles": "the roles the action attaches a policy to"},
	"aws_chatbot_slack_channel_configuration":          {"userrolerequired": "a switch"},
	"aws_chatbot_teams_channel_configuration":          {"userrolerequired": "a switch"},
	"aws_cloudformation_stack_set":                     {"executionrolename": otherAccount},
	"aws_codebuild_project":                            {"approverroles": "GitHub roles"},
	"aws_cognito_identity_pool_roles_attachment":       {"ambiguousroleresolution": "a mode", "rolemappings": "the block around the roles"},
	"aws_datazone_environment_blueprint_configuration": {"environmentrolepermissionboundary": "a policy"},
	"aws_ecr_pull_through_cache_rule":                  {"upstreamrolearn": otherAccount},
	"aws_eks_capability":                               {"role": "an Argo CD role", "rbacrolemappings": "Argo CD roles"},
	"aws_elasticsearch_domain_saml_options":            {"masterbackendrole": "an OpenSearch role", "roleskey": "a SAML attribute"},
	"aws_emr_cluster":                                  {"instancerole": "an instance group"},
	"aws_gamelift_fleet":                               {"instancerolecredentialsprovider": "a mode"},
	"aws_grafana_workspace":                            {"organizationrolename": otherAccount, "role": "a SAML attribute", "rolevalues": "Grafana roles"},
	"aws_iam_instance_profile":                         {"instanceprofilename": "its own name"},
	"aws_iot_role_alias":                               {"rolealias": "a name"},
	"aws_kinesis_firehose_delivery_stream":             {"snowflakerole": "a Snowflake role", "snowflakeroleconfiguration": "the block around it"},
	"aws_medialive_channel":                            {"audiodashroles": "DASH roles", "captiondashroles": "DASH roles"},
	"aws_mq_broker":                                    {"rolebase": "LDAP", "rolename": "LDAP", "rolesearchmatching": "LDAP", "rolesearchsubtree": "LDAP", "userrolename": "LDAP"},
	"aws_opensearch_domain":                            {"roleskey": "a token attribute", "masterbackendrole": "an OpenSearch role"},
	"aws_opensearch_domain_saml_options":               {"masterbackendrole": "an OpenSearch role", "roleskey": "a SAML attribute"},
	"aws_prometheus_scraper":                           {"targetrolearn": otherAccount, "roleconfiguration": "the block around the roles"},
	"aws_quicksight_data_source":                       {"credentials": "a user and password, or a secret", "consumeraccountrolearn": otherAccount, "databaseaccesscontrolrole": "a database role"},
	"aws_resiliencehubv2_service":                      {"crossaccountrolearn": otherAccount},
	"aws_rolesanywhere_profile":                        {"acceptrolesessionname": "a switch"},
	"aws_sagemaker_domain":                             {"assumablerolearns": "assumed by the execution role", "crossaccountmodelregisterrolearn": otherAccount, "executionroleidentityconfig": "a mode"},
	"aws_sagemaker_user_profile":                       {"assumablerolearns": "assumed by the execution role", "crossaccountmodelregisterrolearn": otherAccount},
}

// insideOthers are the types whose arguments the reference can't list by name:
// a role in a JSON string or in a list of settings, and a profile named by a
// block's "name" or "arn". Read in the provider's source.
var insideOthers = []string{"aws_batch_job_definition", "aws_db_option_group", "aws_launch_template"}

type passRoleReference struct {
	Operations     []string
	Arguments      map[string][]string
	Required       map[string][]string
	Cloudformation map[string][]string
}

func readPassRoleReference(t *testing.T) passRoleReference {
	t.Helper()
	data, err := os.ReadFile("testdata/pass_role_reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var ref passRoleReference
	if err := json.Unmarshal(data, &ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

// Every argument of a mapped type that looks like a role is either in the
// table or in notPassed, when AWS lists iam:PassRole for one of its calls.
func TestRoleArgumentsMatchTheReference(t *testing.T) {
	ref := readPassRoleReference(t)
	checks := map[string]bool{}
	for _, a := range ref.Operations {
		checks[a] = true
	}
	calls := func(tfType string, on Action) bool {
		for _, a := range Lookup(map[string]Action{tfType: on}).Actions {
			if checks[a] && !slices.Contains(Mappings[tfType].Read, a) {
				return true
			}
		}
		return false
	}
	excluded := map[string]bool{}
	left := func(tfType, path string) bool {
		leaf := normAttrKey(path[strings.LastIndex(path, ".")+1:])
		if notPassed[tfType][leaf] == "" {
			return false
		}
		excluded[tfType+" "+leaf] = true
		return true
	}

	for tfType, args := range ref.Arguments {
		spec, listed := roleArguments[tfType]
		if !listed && !calls(tfType, ActionCreate) && !calls(tfType, ActionUpdate) {
			continue
		}
		have := append(slices.Clone(spec.args), spec.profiles...)
		for _, a := range args {
			if !slices.Contains(have, a) && !left(tfType, a) {
				t.Errorf("%s: %s isn't in roleArguments or notPassed", tfType, a)
			}
		}
		for _, a := range have {
			if !slices.Contains(args, a) {
				t.Errorf("%s: the provider has no argument %s", tfType, a)
			}
			if left(tfType, a) {
				t.Errorf("%s: %s is in both roleArguments and notPassed", tfType, a)
			}
		}
	}
	for tfType, spec := range roleArguments {
		if ref.Arguments[tfType] == nil && !slices.Contains(insideOthers, tfType) && len(spec.args)+len(spec.profiles) > 0 {
			t.Errorf("%s isn't in the reference", tfType)
		}
		if slices.Contains(Mappings[tfType].Create, "iam:PassRole") || slices.Contains(Mappings[tfType].Update, "iam:PassRole") {
			t.Errorf("%s has iam:PassRole in Mappings too, role or not", tfType)
		}
		required := slices.ContainsFunc(ref.Required[tfType], func(a string) bool { return slices.Contains(spec.args, a) })
		if required != spec.required {
			t.Errorf("%s: required is %v, and in the provider's schema it's %v", tfType, spec.required, required)
		}
		update := false
		for _, a := range Mappings[tfType].Update {
			update = update || checks[a]
		}
		if update != spec.update && !spec.rules {
			t.Errorf("%s: update is %v, and AWS lists iam:PassRole for its update calls: %v", tfType, spec.update, update)
		}
	}

	for cfnType, props := range ref.Cloudformation {
		tfType := cfnTypeToTerraform[cfnType]
		if _, listed := roleArguments[tfType]; !listed {
			continue
		}
		spec := cfnRoleArguments[cfnType]
		have := append(slices.Clone(spec.args), spec.profiles...)
		for _, p := range props {
			if !slices.Contains(have, p) && !left(tfType, p) {
				t.Errorf("%s: %s isn't in cfnRoleArguments or notPassed", cfnType, p)
			}
		}
		for _, p := range have {
			if !slices.Contains(props, p) && p != "DeliverLogsPermissionArn" && !strings.Contains(p, "=") {
				t.Errorf("%s has no property %s", cfnType, p)
			}
		}
	}
	for cfnType := range cfnRoleArguments {
		if !PassesRoles(cfnTypeToTerraform[cfnType]) {
			t.Errorf("%s: %q isn't in roleArguments", cfnType, cfnTypeToTerraform[cfnType])
		}
	}
	for tfType, names := range notPassed {
		for name := range names {
			if !excluded[tfType+" "+name] {
				t.Errorf("notPassed: %s has no %s to leave out", tfType, name)
			}
		}
	}
}

func writeScanInput(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

type wantRoles struct {
	roles  []string
	passes bool
}

func checkRoles(t *testing.T, scan ScanResult, err error, want map[string]wantRoles) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ia := range LookupInstances(scan.Instances).PerInstance {
		w, ok := want[ia.Instance.Name]
		if !ok {
			continue
		}
		seen++
		if got := ia.Instance.PassedRoles(); !slices.Equal(got, w.roles) {
			t.Errorf("%s: roles %q, want %q", ia.Instance.Name, got, w.roles)
		}
		if got := slices.Contains(ia.Actions, "iam:PassRole"); got != w.passes {
			t.Errorf("%s: iam:PassRole = %v, want %v", ia.Instance.Name, got, w.passes)
		}
	}
	if seen != len(want) {
		t.Errorf("scanned %d of the %d resources", seen, len(want))
	}
}

const roleA, roleB = "arn:aws:iam::111122223333:role/a", "arn:aws:iam::111122223333:role/b"

func TestPassedRolesHCL(t *testing.T) {
	dir := filepath.Dir(writeScanInput(t, "main.tf", `
resource "aws_iam_role" "app" { name = "app" }
resource "aws_lambda_function" "literal" { role = "`+roleA+`" }
resource "aws_lambda_function" "declared" { role = aws_iam_role.app.arn }
resource "aws_lambda_function" "counted" { role = "${aws_iam_role.app[0].arn}" }
resource "aws_lambda_function" "splat" { role = one(aws_iam_role.app[*].arn) }
resource "aws_lambda_function" "variable" {
  role = var.role
  environment {
    variables = { ROLE = "`+roleB+`" }
  }
  tags = { role = "web" }
}
resource "aws_lambda_function" "either" { role = var.own ? aws_iam_role.app.arn : "`+roleA+`" }
resource "aws_lambda_function" "incomplete" { function_name = "x" }
resource "aws_ecs_task_definition" "none" { family = "x" }
resource "aws_ecs_task_definition" "null" { task_role_arn = null }
resource "aws_ecs_task_definition" "empty" { task_role_arn = "" }
resource "aws_ecs_task_definition" "maybe" { task_role_arn = var.on ? "`+roleA+`" : null }
resource "aws_ecs_service" "nested" {
  volume_configuration {
    managed_ebs_volume { role_arn = "`+roleA+`" }
  }
  dynamic "load_balancer" {
    for_each = var.lbs
    content {
      advanced_configuration { role_arn = "`+roleB+`" }
    }
  }
}
resource "aws_ecs_service" "no_role" {
  load_balancer { target_group_arn = var.tg }
}
resource "aws_eks_pod_identity_association" "attr" { role_arn = "`+roleA+`" }
resource "aws_cognito_identity_pool_roles_attachment" "map" {
  roles = { authenticated = "`+roleA+`", (var.k) = "`+roleB+`" }
}
resource "aws_redshift_cluster" "list" { iam_roles = ["`+roleA+`", var.r] }
resource "aws_appconfig_environment" "object" {
  monitor = [{ alarm_role_arn = "`+roleA+`" }]
}
resource "aws_appconfig_environment" "unread" { monitor = var.monitors }
resource "aws_emr_cluster" "profile" {
  service_role = "emr"
  ec2_attributes { instance_profile = "nodes" }
}
resource "aws_servicecatalog_service_action" "launch" {
  definition { assume_role = "LAUNCH_ROLE" }
}
resource "aws_api_gateway_integration" "integration" { credentials = "`+roleA+`" }
resource "aws_api_gateway_integration" "caller" { credentials = "arn:aws:iam::*:user/*" }
resource "aws_api_gateway_method" "method" { http_method = "GET" }
resource "aws_cognito_user_pool" "sms" {
  sms_configuration { sns_caller_arn = aws_iam_role.app.arn }
}
resource "aws_cognito_user_pool" "no_sms" { name = "x" }
resource "aws_mq_broker" "ldap" {
  ldap_server_metadata { role_base = "dc=x" }
}
`))
	scan, err := ScanTerraformHCL(dir)
	checkRoles(t, scan, err, map[string]wantRoles{
		"literal":    {[]string{roleA}, true},
		"declared":   {[]string{"declared:app"}, true},
		"counted":    {[]string{"declared:app"}, true},
		"splat":      {[]string{"declared:app"}, true},
		"variable":   {[]string{UnreadRole}, true},
		"either":     {[]string{roleA, "declared:app"}, true},
		"incomplete": {[]string{UnreadRole}, true},
		"none":       {nil, false},
		"null":       {nil, false},
		"empty":      {nil, false},
		"maybe":      {[]string{roleA}, true},
		"nested":     {[]string{roleA, roleB}, true},
		"no_role":    {nil, false},
		"attr":       {[]string{roleA}, true},
		"map":        {[]string{roleA, roleB}, true},
		"list":       {[]string{UnreadRole, roleA}, true},
		"object":     {[]string{roleA}, true},
		"unread":     {[]string{UnreadRole}, true},
		"profile":    {[]string{"emr", ProfileRole}, true},
		"launch":     {nil, false},
		"ldap":       {nil, false},
	})
}

func TestPassedRolesPlan(t *testing.T) {
	change := func(tfType, name, actions, before, after, unknown string) string {
		return `{"address":"` + tfType + `.` + name + `","mode":"managed","type":"` + tfType + `","name":"` + name + `","change":{"actions":[` + actions + `],"before":` + before + `,"after":` + after + `,"after_unknown":` + unknown + `}}`
	}
	scan, err := ScanTerraformPlan(writeScanInput(t, "plan.json", `{"format_version":"1.2","resource_changes":[`+strings.Join([]string{
		change("aws_lambda_function", "new", `"create"`, `null`, `{"role":"`+roleA+`"}`, `{"arn":true}`),
		change("aws_lambda_function", "new_role", `"create"`, `null`, `{}`, `{"role":true}`),
		change("aws_lambda_function", "memory", `"update"`, `{"role":"`+roleA+`","memory_size":1}`, `{"role":"`+roleA+`","memory_size":2}`, `{}`),
		change("aws_lambda_function", "gone", `"delete"`, `{"role":"`+roleA+`"}`, `null`, `{}`),
		change("aws_api_gateway_account", "filled_in", `"create"`, `null`, `{}`, `{"cloudwatch_role_arn":true}`),
		change("aws_api_gateway_account", "set", `"create"`, `null`, `{}`, `{"cloudwatch_role_arn":true}`),
		change("aws_api_gateway_account", "either", `"create"`, `null`, `{}`, `{"cloudwatch_role_arn":true}`),
		change("aws_ecs_service", "block", `"create"`, `null`, `{"volume_configuration":[{"managed_ebs_volume":[{}]}]}`, `{"volume_configuration":[{"managed_ebs_volume":[{"role_arn":true}]}]}`),
		change("aws_ecs_service", "dynamic", `"create"`, `null`, `{"volume_configuration":[{"managed_ebs_volume":[{}]}]}`, `{"volume_configuration":[{"managed_ebs_volume":[{"role_arn":true}]}]}`),
		change("aws_autoscaling_group", "linked", `"update"`, `{}`, `{"service_linked_role_arn":"arn:aws:iam::111122223333:role/aws-service-role/autoscaling.amazonaws.com/AWSServiceRoleForAutoScaling","max_size":2}`, `{}`),
		change("aws_ecs_service", "nested", `"create"`, `null`, `{"volume_configuration":[{"managed_ebs_volume":[{}]}]}`, `{"id":true,"volume_configuration":[{"managed_ebs_volume":[{"role_arn":true}]}]}`),
		change("aws_ecs_service", "plain", `"create"`, `null`, `{"load_balancer":[{}]}`, `{"triggers":true,"load_balancer":[{"target_group_arn":true}]}`),
		change("aws_eks_node_group", "resized", `"update"`, `{"node_role_arn":"`+roleA+`"}`, `{"node_role_arn":"`+roleA+`"}`, `{}`),
		change("aws_transfer_server", "role_removed", `"update"`, `{"logging_role":"`+roleA+`"}`, `{"logging_role":null}`, `{}`),
		change("aws_redshift_cluster_iam_roles", "swapped", `"update"`, `{"iam_role_arns":["`+roleA+`"]}`, `{"iam_role_arns":["`+roleB+`"]}`, `{}`),
		change("aws_redshift_cluster_iam_roles", "deleted", `"delete"`, `{"iam_role_arns":["`+roleA+`"]}`, `null`, `{}`),
	}, ",")+`],"configuration":{"root_module":{"resources":[
		{"address":"aws_api_gateway_account.filled_in","mode":"managed","type":"aws_api_gateway_account","name":"filled_in","expressions":{}},
		{"address":"aws_api_gateway_account.set","mode":"managed","type":"aws_api_gateway_account","name":"set","expressions":{"cloudwatch_role_arn":{"references":["aws_iam_role.x.arn","aws_iam_role.x"]}}},
		{"address":"aws_api_gateway_account.either","mode":"managed","type":"aws_api_gateway_account","name":"either","expressions":{"cloudwatch_role_arn":{"references":["var.own","aws_iam_role.x[0].arn","aws_iam_role.x[0]","aws_iam_role.x"]}}},
		{"address":"aws_ecs_service.block","mode":"managed","type":"aws_ecs_service","name":"block","expressions":{"volume_configuration":[{"managed_ebs_volume":[{"role_arn":{"references":["aws_iam_role.x[0].arn","aws_iam_role.x[0]","aws_iam_role.x"]}}]}]}},
		{"address":"aws_ecs_service.dynamic","mode":"managed","type":"aws_ecs_service","name":"dynamic","expressions":{}},
		{"address":"aws_autoscaling_group.linked","mode":"managed","type":"aws_autoscaling_group","name":"linked","expressions":{"max_size":{"constant_value":2}}}
	]}}}`))
	checkRoles(t, scan, err, map[string]wantRoles{
		"new":          {[]string{roleA}, true},
		"new_role":     {[]string{UnreadRole}, true},
		"memory":       {[]string{roleA}, true}, // the update sends the role again
		"gone":         {nil, false},
		"filled_in":    {nil, false},
		"set":          {[]string{"declared:x"}, true},
		"either":       {[]string{UnreadRole}, true},
		"block":        {[]string{"declared:x"}, true},
		"dynamic":      {[]string{UnreadRole}, true},
		"linked":       {nil, false},
		"nested":       {[]string{UnreadRole}, true},
		"plain":        {nil, false},
		"resized":      {[]string{roleA}, false}, // no update call takes it
		"role_removed": {nil, false},
		"swapped":      {[]string{roleA, roleB}, true},
		"deleted":      {[]string{roleA}, true},
	})
}

func TestPassedRolesState(t *testing.T) {
	want := map[string]wantRoles{
		"fn":     {[]string{roleA}, true},
		"linked": {nil, false},
		"suffix": {[]string{"arn:aws:iam::1:role/aws-service-role/autoscaling.amazonaws.com/AWSServiceRoleForAutoScaling_mine"}, true},
		"svc":    {[]string{roleB}, true},
	}
	attrs := map[string][2]string{
		"fn":     {"aws_lambda_function", `{"role":"` + roleA + `"}`},
		"linked": {"aws_ecs_service", `{"iam_role":"/aws-service-role/ecs.amazonaws.com/AWSServiceRoleForECS"}`},
		"suffix": {"aws_autoscaling_group", `{"service_linked_role_arn":"arn:aws:iam::1:role/aws-service-role/autoscaling.amazonaws.com/AWSServiceRoleForAutoScaling_mine"}`},
		"svc":    {"aws_ecs_service", `{"volume_configuration":[{"managed_ebs_volume":[{"role_arn":"` + roleB + `"}]}]}`},
	}
	var raw, show []string
	for name, a := range attrs {
		raw = append(raw, `{"mode":"managed","type":"`+a[0]+`","name":"`+name+`","instances":[{"attributes":`+a[1]+`}]}`)
		show = append(show, `{"address":"`+a[0]+`.`+name+`","mode":"managed","type":"`+a[0]+`","name":"`+name+`","values":`+a[1]+`}`)
	}
	scan, err := ScanTerraformState(writeScanInput(t, "terraform.tfstate", `{"version":4,"resources":[`+strings.Join(raw, ",")+`]}`))
	checkRoles(t, scan, err, want)
	scan, err = ScanTerraformState(writeScanInput(t, "state.json", `{"values":{"root_module":{"resources":[`+strings.Join(show, ",")+`]}}}`))
	checkRoles(t, scan, err, want)
}

func TestPassedRolesCloudFormation(t *testing.T) {
	fn := func(role string) string {
		return `{"Type":"AWS::Lambda::Function","Properties":{"Role":` + role + `}}`
	}
	scan, err := ScanCloudFormation(writeScanInput(t, "template.json", `{"Resources":{
"App":{"Type":"AWS::IAM::Role","Properties":{"RoleName":"app"}},
"Literal":`+fn(`"`+roleA+`"`)+`,
"GetAtt":`+fn(`{"Fn::GetAtt":["App","Arn"]}`)+`,
"GetAttText":`+fn(`{"Fn::GetAtt":"App.Arn"}`)+`,
"Sub":`+fn(`{"Fn::Sub":"${App.Arn}"}`)+`,
"SubName":`+fn(`{"Fn::Sub":"arn:aws:iam::${AWS::AccountId}:role/x"}`)+`,
"Parameter":`+fn(`{"Ref":"RoleArn"}`)+`,
"If":`+fn(`{"Fn::If":["C",{"Fn::GetAtt":["App","Arn"]},"`+roleB+`"]}`)+`,
"NoRole":{"Type":"AWS::ECS::TaskDefinition","Properties":{"TaskRoleArn":{"Ref":"AWS::NoValue"}}},
"Topic":{"Type":"AWS::SNS::Topic","Properties":{"DeliveryStatusLogging":[{"Protocol":"sqs","FailureFeedbackRoleArn":"`+roleA+`"}],"Tags":[{"Key":"Role","Value":"x"}]}},
"Flow":{"Type":"AWS::EC2::FlowLog","Properties":{"DeliverLogsPermissionArn":"`+roleA+`"}},
"Method":{"Type":"AWS::ApiGateway::Method","Properties":{"HttpMethod":"GET","Integration":{"Type":"AWS","Credentials":{"Fn::GetAtt":["App","Arn"]}}}},
"Mock":{"Type":"AWS::ApiGateway::Method","Properties":{"HttpMethod":"GET","Integration":{"Type":"MOCK"}}},
"Emr":{"Type":"AWS::EMR::Cluster","Properties":{"ServiceRole":"emr","JobFlowRole":{"Ref":"Profile"}}},
"Pool":{"Type":"AWS::Cognito::IdentityPoolRoleAttachment","Properties":{"RoleMappings":{"p":{"AmbiguousRoleResolution":"Deny","RulesConfiguration":{"Rules":[{"RoleARN":"`+roleB+`"}]}}}}}
}}`))
	checkRoles(t, scan, err, map[string]wantRoles{
		"Literal":    {[]string{roleA}, true},
		"GetAtt":     {[]string{"declared:App"}, true},
		"GetAttText": {[]string{"declared:App"}, true},
		"Sub":        {[]string{"declared:App"}, true},
		"SubName":    {[]string{UnreadRole}, true},
		"Parameter":  {[]string{UnreadRole}, true},
		"If":         {[]string{roleB, "declared:App"}, true},
		"NoRole":     {nil, false},
		"Topic":      {[]string{roleA}, true},
		"Flow":       {[]string{roleA}, true},
		"Method":     {[]string{"declared:App"}, true},
		"Mock":       {nil, false},
		"Emr":        {[]string{"emr", ProfileRole}, true},
		"Pool":       {[]string{roleB}, true},
	})
}

func TestPassedRolesPulumi(t *testing.T) {
	res := func(token, name, inputs, outputs string) string {
		return `{"urn":"urn:pulumi:dev::p::` + token + `::` + name + `","custom":true,"type":"` + token + `","inputs":` + inputs + `,"outputs":` + outputs + `}`
	}
	scan, err := ScanPulumi(writeScanInput(t, "stack.json", `{"deployment":{"resources":[`+strings.Join([]string{
		res("aws:lambda/function:Function", "fn", `{"role":"`+roleA+`"}`, `{"role":"`+roleA+`"}`),
		res("aws:ecs/service:Service", "svc", `{"loadBalancers":[{"advancedConfiguration":{"roleArn":"`+roleA+`"}}]}`, `{"iamRole":"/aws-service-role/ecs.amazonaws.com/AWSServiceRoleForECS"}`),
		res("aws:iot/topicRule:TopicRule", "rule", `{"kineses":[{"roleArn":"`+roleA+`"}],"lambdas":[{"functionArn":"x"}]}`, `{}`),
		res("aws:ecs/taskDefinition:TaskDefinition", "none", `{"family":"x"}`, `{"family":"x","taskRoleArn":""}`),
		res("aws:lambda/function:Function", "secret", `{"role":{"4dabf18193072939515e22adb298388d":"1b47061264138c4ac30d75fd1eb44270","ciphertext":"x"}}`, `{}`),
	}, ",")+`]}}`))
	checkRoles(t, scan, err, map[string]wantRoles{
		"fn":     {[]string{roleA}, true},
		"svc":    {[]string{roleA}, true},
		"rule":   {[]string{roleA}, true},
		"none":   {nil, false},
		"secret": {[]string{UnreadRole}, true},
	})
}

// A setting the code turns on is in the policy even if what is deployed
// doesn't have it, and a file the scan can't read keeps the permission.
func TestPassedRolesAcrossVersions(t *testing.T) {
	code := ResourceInstance{Type: "aws_ecs_task_definition", Action: ActionAll, Declared: map[string]bool{"family": true}, Roles: []string{roleA}}
	state := ResourceInstance{Type: "aws_ecs_task_definition", Action: ActionAll, Declared: map[string]bool{"family": true}, Sources: []ResourceInstance{code}}
	if len(passRoleActions(state)) == 0 {
		t.Error("a role the code adds isn't passed")
	}
	if len(passRoleActions(ResourceInstance{Type: "aws_ecs_task_definition", Action: ActionCreate})) == 0 {
		t.Error("no iam:PassRole for a resource the scan can't read")
	}
	if len(passRoleActions(ResourceInstance{Type: "aws_lambda_function", Action: ActionRead, Roles: []string{roleA}, Declared: map[string]bool{}})) != 0 {
		t.Error("iam:PassRole to only read a resource")
	}
}

func TestRoleUpdatesOutsideTheTable(t *testing.T) {
	update := func(tfType string, changed ...string) []string {
		c := map[string]bool{}
		for _, k := range changed {
			c[k] = true
		}
		return LookupInstances([]ResourceInstance{{Type: tfType, Action: ActionUpdate, Declared: c, Changed: c, Planned: c, Roles: []string{roleA}}}).Actions
	}
	for _, tt := range []struct {
		tfType, changed, action string
	}{
		{"aws_iam_instance_profile", "role", "iam:AddRoleToInstanceProfile"},
		{"aws_redshift_cluster", "iamroles", "redshift:ModifyClusterIamRoles"},
		{"aws_s3_bucket", "replicationconfiguration", "s3:PutReplicationConfiguration"},
	} {
		if got := update(tt.tfType, tt.changed); !slices.Contains(got, tt.action) || !slices.Contains(got, "iam:PassRole") {
			t.Errorf("%s changing %s: %v", tt.tfType, tt.changed, got)
		}
		if got := update(tt.tfType, "tags"); slices.Contains(got, tt.action) || slices.Contains(got, "iam:PassRole") {
			t.Errorf("%s changing its tags: %v", tt.tfType, got)
		}
	}
}
