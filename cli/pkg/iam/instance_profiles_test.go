package iam

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func actionsByName(scan ScanResult) map[string][]string {
	out := map[string][]string{}
	for _, ia := range LookupInstances(scan.Instances).PerInstance {
		out[ia.Instance.Name] = ia.Actions
	}
	return out
}

const profilesHCL = `
resource "aws_iam_instance_profile" "web" {
  name = "web"
  role = aws_iam_role.app.name
}
resource "aws_iam_instance_profile" "by_variable" { role = var.role }
resource "aws_launch_template" "tpl" {
  name = "tpl"
  iam_instance_profile { name = aws_iam_instance_profile.web.name }
  tag_specifications { resource_type = "instance" }
}
resource "aws_launch_template" "plain" { image_id = "ami-1" }
resource "aws_launch_template" "literal" {
  iam_instance_profile { arn = "arn:aws:iam::111122223333:instance-profile/ops/web" }
}
resource "aws_launch_template" "elsewhere" {
  iam_instance_profile { name = "not-here" }
}
resource "aws_launch_configuration" "lc" { iam_instance_profile = aws_iam_instance_profile.web.id }
resource "aws_autoscaling_group" "asg" {
  launch_template { id = aws_launch_template.tpl.id }
}
resource "aws_autoscaling_group" "by_name" {
  launch_template { name = "tpl" }
}
resource "aws_autoscaling_group" "no_role" {
  launch_template { id = aws_launch_template.plain.id }
}
resource "aws_autoscaling_group" "configuration" { launch_configuration = aws_launch_configuration.lc.name }
resource "aws_autoscaling_group" "mixed" {
  mixed_instances_policy {
    launch_template {
      launch_template_specification { launch_template_id = aws_launch_template.plain.id }
      override {
        launch_template_specification { launch_template_id = one(aws_launch_template.tpl[*].id) }
      }
    }
  }
}
resource "aws_autoscaling_group" "unknown" {
  launch_template { id = var.template }
}
resource "aws_ec2_fleet" "fleet" {
  launch_template_config {
    launch_template_specification { launch_template_id = aws_launch_template.tpl.id }
  }
}
resource "aws_instance" "from_template" {
  launch_template { id = aws_launch_template.tpl.id }
}
resource "aws_instance" "from_plain" {
  launch_template { id = aws_launch_template.plain.id }
}
resource "aws_instance" "own" { iam_instance_profile = aws_iam_instance_profile.by_variable.name }
resource "aws_instance" "role_as_profile" { iam_instance_profile = aws_iam_role.app.name }
resource "aws_imagebuilder_infrastructure_configuration" "builder" { instance_profile_name = "web" }
`

func TestRolesThroughProfilesHCL(t *testing.T) {
	scan, err := ScanTerraformHCL(filepath.Dir(writeScanInput(t, "main.tf", profilesHCL)))
	app := wantRoles{[]string{"declared:app"}, true}
	elsewhere := wantRoles{[]string{ProfileRole}, true}
	none := wantRoles{nil, false}
	checkRoles(t, scan, err, map[string]wantRoles{
		"tpl": app, "plain": none, "literal": app, "elsewhere": elsewhere, "lc": app,
		"asg": app, "by_name": app, "no_role": none, "configuration": none, "mixed": app, "unknown": elsewhere,
		"fleet": app, "from_template": app, "from_plain": none, "own": {[]string{UnreadRole}, true},
		"role_as_profile": elsewhere, "builder": app,
	})
	got := actionsByName(scan)
	for name, want := range map[string][2]bool{ // RunInstances, CreateTags
		"asg": {true, true}, "no_role": {true, false}, "mixed": {true, true}, "configuration": {false, false}, "unknown": {true, true},
	} {
		if run, tags := slices.Contains(got[name], "ec2:RunInstances"), slices.Contains(got[name], "ec2:CreateTags"); run != want[0] || tags != want[1] {
			t.Errorf("%s: RunInstances %v, CreateTags %v, want %v", name, run, tags, want)
		}
	}
	if !slices.Contains(got["builder"], "iam:GetInstanceProfile") {
		t.Error("Image Builder reads the profile")
	}
}

// What the plan leaves as it is still says which role a template has.
func TestRolesThroughProfilesPlan(t *testing.T) {
	scan, err := ScanTerraformPlan(writeScanInput(t, "plan.json", `{"format_version":"1.2","resource_changes":[
{"address":"aws_iam_instance_profile.web","mode":"managed","type":"aws_iam_instance_profile","name":"web","change":{"actions":["no-op"],"before":{"name":"web","role":"app"},"after":{"name":"web","role":"app"},"after_unknown":{}}},
{"address":"aws_launch_template.old","mode":"managed","type":"aws_launch_template","name":"old","change":{"actions":["no-op"],"before":{"id":"lt-1","name":"old","iam_instance_profile":[{"arn":"","name":"web"}],"tag_specifications":[]},"after":{},"after_unknown":{}}},
{"address":"aws_launch_template.new","mode":"managed","type":"aws_launch_template","name":"new","change":{"actions":["create"],"before":null,"after":{"image_id":"ami-1","iam_instance_profile":[]},"after_unknown":{"id":true,"name":true}}},
{"address":"aws_autoscaling_group.deployed","mode":"managed","type":"aws_autoscaling_group","name":"deployed","change":{"actions":["update"],"before":{"max_size":1,"launch_template":[{"id":"lt-1","name":"old"}]},"after":{"max_size":2,"launch_template":[{"id":"lt-1","name":"old"}]},"after_unknown":{}}},
{"address":"aws_autoscaling_group.created","mode":"managed","type":"aws_autoscaling_group","name":"created","change":{"actions":["create"],"before":null,"after":{"launch_template":[{"version":"1"}]},"after_unknown":{"launch_template":[{"id":true,"name":true}]}}}
],"configuration":{"root_module":{"resources":[
{"address":"aws_autoscaling_group.created","mode":"managed","type":"aws_autoscaling_group","name":"created","expressions":{"launch_template":[{"id":{"references":["aws_launch_template.new.id","aws_launch_template.new"]},"version":{"constant_value":"1"}}]}}
]}}}`))
	checkRoles(t, scan, err, map[string]wantRoles{
		"deployed": {[]string{"app"}, true},
		"created":  {nil, false},
		"new":      {nil, false},
	})
	if got := actionsByName(scan)["deployed"]; !slices.Contains(got, "ec2:RunInstances") || slices.Contains(got, "ec2:CreateTags") {
		t.Errorf("deployed: %v", got)
	}
}

func TestRolesThroughProfilesOtherFormats(t *testing.T) {
	scan, err := ScanTerraformState(writeScanInput(t, "terraform.tfstate", `{"version":4,"resources":[
{"mode":"managed","type":"aws_iam_instance_profile","name":"web","instances":[{"attributes":{"id":"web","name":"web","arn":"arn:aws:iam::1:instance-profile/web","role":"app"}}]},
{"mode":"managed","type":"aws_launch_template","name":"t","instances":[{"attributes":{"id":"lt-1","name":"t","iam_instance_profile":[{"arn":"arn:aws:iam::1:instance-profile/web","name":""}]}}]},
{"mode":"managed","type":"aws_autoscaling_group","name":"asg","instances":[{"attributes":{"launch_template":[{"id":"lt-1","name":"t"}]}}]}]}`))
	checkRoles(t, scan, err, map[string]wantRoles{"asg": {[]string{"app"}, true}, "t": {[]string{"app"}, true}})

	scan, err = ScanCloudFormation(writeScanInput(t, "template.json", `{"Resources":{
"App":{"Type":"AWS::IAM::Role","Properties":{}},
"Profile":{"Type":"AWS::IAM::InstanceProfile","Properties":{"Roles":[{"Ref":"App"}]}},
"Tpl":{"Type":"AWS::EC2::LaunchTemplate","Properties":{"LaunchTemplateData":{"IamInstanceProfile":{"Arn":{"Fn::GetAtt":["Profile","Arn"]}},"TagSpecifications":[{"ResourceType":"instance"}]}}},
"OwnTags":{"Type":"AWS::EC2::LaunchTemplate","Properties":{"LaunchTemplateData":{"ImageId":"x"},"TagSpecifications":[{"ResourceType":"launch-template"}]}},
"Asg":{"Type":"AWS::AutoScaling::AutoScalingGroup","Properties":{"LaunchTemplate":{"LaunchTemplateId":{"Ref":"Tpl"},"Version":{"Fn::GetAtt":["Tpl","LatestVersionNumber"]}}}},
"Untagged":{"Type":"AWS::AutoScaling::AutoScalingGroup","Properties":{"LaunchTemplate":{"LaunchTemplateId":{"Fn::GetAtt":"OwnTags.LaunchTemplateId"}}}},
"Host":{"Type":"AWS::EC2::Instance","Properties":{"IamInstanceProfile":{"Ref":"Profile"}}}}}`))
	checkRoles(t, scan, err, map[string]wantRoles{
		"Tpl": {[]string{"declared:App"}, true}, "Asg": {[]string{"declared:App"}, true}, "Host": {[]string{"declared:App"}, true},
		"OwnTags": {nil, false}, "Untagged": {nil, false},
	})
	got := actionsByName(scan)
	if !slices.Contains(got["Asg"], "ec2:CreateTags") || slices.Contains(got["Untagged"], "ec2:CreateTags") {
		t.Errorf("the template's own tags aren't the instances': %v, %v", got["Asg"], got["Untagged"])
	}

	scan, err = ScanPulumi(writeScanInput(t, "stack.json", `{"deployment":{"resources":[
{"urn":"urn:pulumi:dev::p::aws:iam/instanceProfile:InstanceProfile::web","custom":true,"type":"aws:iam/instanceProfile:InstanceProfile","id":"web-1a","outputs":{"name":"web-1a","role":"app"}},
{"urn":"urn:pulumi:dev::p::aws:ec2/instance:Instance::host","custom":true,"type":"aws:ec2/instance:Instance","inputs":{"iamInstanceProfile":"web-1a"}}]}}`))
	checkRoles(t, scan, err, map[string]wantRoles{"host": {[]string{"app"}, true}})
}

func TestRolesInJSONAndSettings(t *testing.T) {
	scan, err := ScanTerraformHCL(filepath.Dir(writeScanInput(t, "main.tf", `
resource "aws_batch_job_definition" "encoded" {
  container_properties = jsonencode({
    image            = var.image
    jobRoleArn       = aws_iam_role.job.arn
    executionRoleArn = "`+roleA+`"
  })
}
resource "aws_batch_job_definition" "text" {
  container_properties = "{\"jobRoleArn\": \"`+roleB+`\"}"
}
resource "aws_batch_job_definition" "nodes" {
  node_properties = jsonencode({ nodeRangeProperties = [{ container = { jobRoleArn = "`+roleA+`" } }] })
}
resource "aws_batch_job_definition" "file" { container_properties = file("job.json") }
resource "aws_batch_job_definition" "no_role" {
  container_properties = jsonencode({ image = var.image })
}
resource "aws_db_option_group" "backup" {
  option {
    option_name = "SQLSERVER_BACKUP_RESTORE"
    option_settings {
      name  = "IAM_ROLE_ARN"
      value = aws_iam_role.job.arn
    }
  }
}
resource "aws_db_option_group" "other" {
  option {
    option_name = "Timezone"
    option_settings {
      name  = "TIME_ZONE"
      value = var.zone
    }
  }
}
resource "aws_db_option_group" "dynamic" {
  option {
    dynamic "option_settings" {
      for_each = var.settings
      content {
        name  = option_settings.value.name
        value = option_settings.value.value
      }
    }
  }
}
`)))
	checkRoles(t, scan, err, map[string]wantRoles{
		"encoded": {[]string{roleA, "declared:job"}, true},
		"text":    {[]string{roleB}, true},
		"nodes":   {[]string{roleA}, true},
		"file":    {[]string{UnreadRole}, true},
		"no_role": {nil, false},
		"backup":  {[]string{"declared:job"}, true},
		"other":   {nil, false},
		"dynamic": {[]string{UnreadRole}, true},
	})

	scan, err = ScanTerraformPlan(writeScanInput(t, "plan.json", `{"format_version":"1.2","resource_changes":[
{"address":"aws_batch_job_definition.hidden","mode":"managed","type":"aws_batch_job_definition","name":"hidden","change":{"actions":["create"],"before":null,"after":{},"after_unknown":{"container_properties":true}}},
{"address":"aws_batch_job_definition.image","mode":"managed","type":"aws_batch_job_definition","name":"image","change":{"actions":["update"],"before":{"container_properties":"{\"image\":\"a\",\"jobRoleArn\":\"`+roleA+`\"}"},"after":{"container_properties":"{\"image\":\"b\",\"jobRoleArn\":\"`+roleA+`\"}"},"after_unknown":{}}},
{"address":"aws_db_option_group.new","mode":"managed","type":"aws_db_option_group","name":"new","change":{"actions":["create"],"before":null,"after":{"option":[{"option_settings":[{"name":"OTHER"},{"name":"IAM_ROLE_ARN"}]}]},"after_unknown":{"option":[{"option_settings":[{"value":true},{"value":true}]}]}}}
],"configuration":{"root_module":{"resources":[
{"address":"aws_batch_job_definition.hidden","mode":"managed","type":"aws_batch_job_definition","name":"hidden","expressions":{"container_properties":{"references":["aws_iam_role.job.arn","aws_iam_role.job"]}}},
{"address":"aws_db_option_group.new","mode":"managed","type":"aws_db_option_group","name":"new","expressions":{"option":[{"option_settings":[{"name":{"constant_value":"OTHER"},"value":{"references":["var.x"]}},{"name":{"constant_value":"IAM_ROLE_ARN"},"value":{"references":["aws_iam_role.job.arn","aws_iam_role.job"]}}]}]}}
]}}}`))
	checkRoles(t, scan, err, map[string]wantRoles{
		"hidden": {[]string{UnreadRole}, true},
		"image":  {[]string{roleA}, true},
		"new":    {[]string{"declared:job"}, true},
	})
	if got := actionsByName(scan)["image"]; !slices.Contains(got, "batch:RegisterJobDefinition") || !slices.Contains(got, "batch:DeregisterJobDefinition") {
		t.Errorf("an update registers a revision: %v", got)
	}

	scan, err = ScanCloudFormation(writeScanInput(t, "template.json", `{"Resources":{
"Role":{"Type":"AWS::IAM::Role","Properties":{}},
"Backup":{"Type":"AWS::RDS::OptionGroup","Properties":{"OptionConfigurations":[{"OptionName":"SQLSERVER_BACKUP_RESTORE","OptionSettings":[{"Name":"IAM_ROLE_ARN","Value":{"Fn::GetAtt":["Role","Arn"]}}]}]}},
"Zone":{"Type":"AWS::RDS::OptionGroup","Properties":{"OptionConfigurations":[{"OptionSettings":[{"Name":"TIME_ZONE","Value":{"Ref":"Zone"}}]}]}}}}`))
	checkRoles(t, scan, err, map[string]wantRoles{"Backup": {[]string{"declared:Role"}, true}, "Zone": {nil, false}})
}

func TestDynamoDBReplicas(t *testing.T) {
	scan, err := ScanTerraformHCL(filepath.Dir(writeScanInput(t, "main.tf", `
resource "aws_dynamodb_table" "global" {
  name = "g"
  replica { region_name = "us-west-2" }
}
resource "aws_dynamodb_table" "plain" { name = "p" }
`)))
	if err != nil {
		t.Fatal(err)
	}
	got := actionsByName(scan)
	for _, a := range []string{"dynamodb:CreateTableReplica", "dynamodb:DeleteTableReplica", "dynamodb:BatchWriteItem"} {
		if !slices.Contains(got["global"], a) || slices.Contains(got["plain"], a) {
			t.Errorf("%s: global %v, plain %v", a, slices.Contains(got["global"], a), slices.Contains(got["plain"], a))
		}
	}
	if slices.Contains(got["global"], "dynamodb:CreateGlobalTableWitness") {
		t.Error("no witness here")
	}
	notes := SetupNotes(LookupInstances(scan.Instances))
	if len(notes) != 1 || !strings.Contains(notes[0], "AWSServiceRoleForDynamoDBReplication") || !strings.Contains(notes[0], "aws_dynamodb_table.global") {
		t.Errorf("notes: %q", notes)
	}

	scan, err = ScanCloudFormation(writeScanInput(t, "template.json", `{"Resources":{"T":{"Type":"AWS::DynamoDB::GlobalTable","Properties":{"TableName":"t","Replicas":[{"Region":"us-east-1"},{"Region":"us-west-2"}]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := actionsByName(scan)["T"]; !slices.Contains(got, "dynamodb:CreateTableReplica") || slices.Contains(got, "application-autoscaling:PutScalingPolicy") {
		t.Errorf("CloudFormation's global table: %v", got)
	}
}

func TestLingeringInterfaces(t *testing.T) {
	const network = `
resource "aws_security_group" "sg" { name = "sg" }
resource "aws_subnet" "a" { vpc_id = "v" }
`
	for _, tt := range []struct {
		name, code string
		want       bool
	}{
		{"a function in the VPC", "resource \"aws_lambda_function\" \"f\" {\n  role = \"r\"\n  vpc_config {\n    subnet_ids = [aws_subnet.a.id]\n  }\n}\n", true},
		{"a function outside", `resource "aws_lambda_function" "f" { role = "r" }`, false},
		{"a database", `resource "aws_db_instance" "d" { engine = "mysql" }`, true},
		{"nothing else", "", false},
	} {
		scan, err := ScanTerraformHCL(filepath.Dir(writeScanInput(t, "main.tf", network+tt.code)))
		if err != nil {
			t.Fatal(err)
		}
		got := actionsByName(scan)
		for _, name := range []string{"sg", "a"} {
			if has := slices.Contains(got[name], "ec2:DeleteNetworkInterface"); has != tt.want {
				t.Errorf("%s: %s deletes interfaces = %v, want %v", tt.name, name, has, tt.want)
			}
		}
	}
	// Deleted together, in a plan.
	scan, err := ScanTerraformPlan(writeScanInput(t, "plan.json", `{"format_version":"1.2","resource_changes":[
{"address":"aws_security_group.sg","type":"aws_security_group","name":"sg","change":{"actions":["delete"],"before":{"name":"sg"},"after":null,"after_unknown":{}}},
{"address":"aws_db_instance.d","type":"aws_db_instance","name":"d","change":{"actions":["delete"],"before":{"engine":"mysql"},"after":null,"after_unknown":{}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := actionsByName(scan)["sg"]; !slices.Contains(got, "ec2:DeleteNetworkInterface") {
		t.Errorf("a planned destroy: %v", got)
	}
}
