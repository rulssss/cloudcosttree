package parser

import (
	"os"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestEKSAMITypeOS(t *testing.T) {
	cases := []struct {
		amiType   string
		wantOS    string
		wantKnown bool
	}{
		{"", "", true}, // AWS default family: Amazon Linux
		{"AL2_x86_64", "", true},
		{"AL2_ARM_64", "", true},
		{"AL2023_x86_64_STANDARD", "", true},
		{"AL2023_ARM_64_NVIDIA", "", true},
		{"BOTTLEROCKET_x86_64", "", true},
		{"BOTTLEROCKET_ARM_64_FIPS", "", true},
		{"WINDOWS_CORE_2022_x86_64", "windows", true},
		{"WINDOWS_FULL_2019_x86_64", "windows", true},
		{"windows_core_2025_x86_64", "windows", true},
		{"CUSTOM", "", false},
		{"SOMETHING_NEW_x86_64", "", false},
	}
	for _, c := range cases {
		os, known := eksAMITypeOS(c.amiType)
		if os != c.wantOS || known != c.wantKnown {
			t.Errorf("eksAMITypeOS(%q) = (%q, %v), want (%q, %v)", c.amiType, os, known, c.wantOS, c.wantKnown)
		}
	}
}

// TestEKSNodeGroupAMITypeSetsOS: a Windows managed node group was priced at
// the Linux rate in all three parsers because ami_type was never read.
func TestEKSNodeGroupAMITypeSetsOS(t *testing.T) {
	byName := func(rs []model.Resource) map[string]model.Resource {
		out := map[string]model.Resource{}
		for _, r := range rs {
			out[r.Name] = r
		}
		return out
	}
	check := func(t *testing.T, got map[string]model.Resource, win, linux string) {
		t.Helper()
		if os := got[win].OS; os != "windows" {
			t.Errorf("%s.OS = %q, want windows", win, os)
		}
		if os := got[linux].OS; os != "" {
			t.Errorf("%s.OS = %q, want empty (Linux rate)", linux, os)
		}
	}

	t.Run("terraform", func(t *testing.T) {
		data := []byte(`{"planned_values": {"root_module": {"resources": [
			{"address": "aws_eks_node_group.win", "type": "aws_eks_node_group", "name": "win",
			 "values": {"ami_type": "WINDOWS_CORE_2022_x86_64", "instance_types": ["m5.large"], "scaling_config": {"desired_size": 2}}},
			{"address": "aws_eks_node_group.al", "type": "aws_eks_node_group", "name": "al",
			 "values": {"ami_type": "AL2023_x86_64_STANDARD", "instance_types": ["m5.large"], "scaling_config": {"desired_size": 2}}}
		]}}}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatal(err)
		}
		check(t, byName(infra.Resources), "win", "al")
	})

	t.Run("cloudformation", func(t *testing.T) {
		const tpl = `{"Resources": {
			"Win": {"Type": "AWS::EKS::Nodegroup", "Properties": {"NodeRole": "arn:aws:iam::1:role/x", "AmiType": "WINDOWS_FULL_2022_x86_64", "InstanceTypes": ["m5.large"]}},
			"Al": {"Type": "AWS::EKS::Nodegroup", "Properties": {"NodeRole": "arn:aws:iam::1:role/x", "InstanceTypes": ["m5.large"]}}
		}}`
		infra, err := loadCloudFormationBytes([]byte(tpl), nil)
		if err != nil {
			t.Fatal(err)
		}
		check(t, byName(infra.Resources), "Win", "Al")
	})

	t.Run("pulumi", func(t *testing.T) {
		const state = `{"deployment": {"resources": [
			{"urn": "urn:pulumi:s::p::aws:eks/nodeGroup:NodeGroup::win", "type": "aws:eks/nodeGroup:NodeGroup", "custom": true, "inputs": {"amiType": "WINDOWS_CORE_2019_x86_64", "instanceTypes": ["m5.large"]}},
			{"urn": "urn:pulumi:s::p::aws:eks/nodeGroup:NodeGroup::al", "type": "aws:eks/nodeGroup:NodeGroup", "custom": true, "inputs": {"amiType": "BOTTLEROCKET_x86_64", "instanceTypes": ["m5.large"]}}
		]}}`
		infra, err := loadPulumiBytes([]byte(state))
		if err != nil {
			t.Fatal(err)
		}
		check(t, byName(infra.Resources), "win", "al")
	})
}

func TestPlatformFromUsageOperation(t *testing.T) {
	cases := []struct {
		op, details string
		want        amiPlatform
		ok          bool
	}{
		{"RunInstances", "Linux/UNIX", amiPlatform{}, true},
		{"RunInstances:00g0", "Red Hat BYOL Linux", amiPlatform{}, true},
		{"RunInstances:0002", "Windows", amiPlatform{os: "windows"}, true},
		{"RunInstances:0010", "Red Hat Enterprise Linux", amiPlatform{os: "rhel"}, true},
		{"RunInstances:000g", "SUSE Linux", amiPlatform{os: "sles"}, true},
		{"RunInstances:0006", "Windows with SQL Server Standard", amiPlatform{unsupported: "Windows with SQL Server Standard"}, true},
		{"RunInstances:0g00", "Ubuntu Pro Linux", amiPlatform{unsupported: "Ubuntu Pro Linux"}, true},
		{"RunInstances:1010", "Red Hat Enterprise Linux with HA", amiPlatform{unsupported: "Red Hat Enterprise Linux with HA"}, true},
		{"RunInstances:0800", "", amiPlatform{unsupported: "usage operation RunInstances:0800"}, true},
		{"", "Windows", amiPlatform{}, false},
	}
	for _, c := range cases {
		got, ok := platformFromUsageOperation(c.op, c.details)
		if got != c.want || ok != c.ok {
			t.Errorf("platformFromUsageOperation(%q, %q) = (%+v, %v), want (%+v, %v)", c.op, c.details, got, ok, c.want, c.ok)
		}
	}
}

func TestPlatformFromPublicAMIParameter(t *testing.T) {
	cases := []struct {
		ref  string
		want amiPlatform
		ok   bool
	}{
		{"/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base", amiPlatform{os: "windows"}, true},
		{"resolve:ssm:/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base", amiPlatform{os: "windows"}, true},
		{"{{resolve:ssm:/aws/service/ami-windows-latest/TPM-Windows_Server-2025-English-Core-Base:3}}", amiPlatform{os: "windows"}, true},
		{"/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-SQL_2022_Standard", amiPlatform{unsupported: "Windows with SQL Server (Windows_Server-2022-English-Full-SQL_2022_Standard)"}, true},
		{"/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64", amiPlatform{}, true},
		{"/aws/service/ecs/optimized-ami/amazon-linux-2023/recommended/image_id", amiPlatform{}, true},
		{"/aws/service/eks/optimized-ami/1.31/amazon-linux-2023/x86_64/standard/recommended/image_id", amiPlatform{}, true},
		{"/aws/service/bottlerocket/aws-k8s-1.31/x86_64/latest/image_id", amiPlatform{}, true},
		{"/aws/service/canonical/ubuntu/server/24.04/stable/current/amd64/hvm/ebs-gp3/ami-id", amiPlatform{}, true},
		{"/aws/service/canonical/ubuntu/pro-server/24.04/stable/current/amd64/hvm/ebs-gp3/ami-id", amiPlatform{unsupported: "Ubuntu Pro"}, true},
		{"/aws/service/suse/sles/15-sp6/x86_64/latest", amiPlatform{os: "sles"}, true},
		{"/aws/service/suse/sles-sap/15-sp6/x86_64/latest", amiPlatform{}, false},
		{"/aws/service/eks/optimized-ami/1.31/something-else/image_id", amiPlatform{}, false},
		{"/my/private/ami", amiPlatform{}, false},
		{"ami-0123456789abcdef0", amiPlatform{}, false},
	}
	for _, c := range cases {
		got, ok := platformFromPublicAMIParameter(c.ref)
		if got != c.want || ok != c.ok {
			t.Errorf("platformFromPublicAMIParameter(%q) = (%+v, %v), want (%+v, %v)", c.ref, got, ok, c.want, c.ok)
		}
	}
}

func TestBuildAMIPlatformIndexDropsConflicts(t *testing.T) {
	idx := buildAMIPlatformIndex([]terraformResource{
		{Mode: "data", Type: "aws_ami", Values: map[string]interface{}{"id": "ami-1", "usage_operation": "RunInstances:0002"}},
		{Mode: "data", Type: "aws_ssm_parameter", Values: map[string]interface{}{"name": "/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base", "value": "ami-1"}},
		{Mode: "data", Type: "aws_ami", Values: map[string]interface{}{"id": "ami-2", "usage_operation": "RunInstances:0002"}},
		{Mode: "data", Type: "aws_ssm_parameter", Values: map[string]interface{}{"name": "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64", "value": "ami-2"}},
		{Mode: "data", Type: "aws_ssm_parameter", Values: map[string]interface{}{"name": "/team/golden-ami", "value": "ami-3"}},
	})
	if p, ok := idx["ami-1"]; !ok || p.os != "windows" {
		t.Errorf("ami-1 = (%+v, %v), want windows (both sources agree)", p, ok)
	}
	if p, ok := idx["ami-2"]; ok {
		t.Errorf("ami-2 = %+v, want dropped (the two sources disagree)", p)
	}
	if p, ok := idx["ami-3"]; ok {
		t.Errorf("ami-3 = %+v, want absent (private parameter path)", p)
	}
}

type osWant struct {
	os, unsupported string
	assumed         bool
}

func checkOS(t *testing.T, rs []model.Resource, want map[string]osWant) {
	t.Helper()
	got := map[string]model.Resource{}
	for _, r := range rs {
		if r.Type == "ec2" {
			got[r.Name] = r
		}
	}
	for name, w := range want {
		r, ok := got[name]
		if !ok {
			t.Errorf("%s: no ec2 node", name)
			continue
		}
		if r.OS != w.os || r.OSUnsupported != w.unsupported || r.OSAssumed != w.assumed {
			t.Errorf("%s: OS=%q OSUnsupported=%q OSAssumed=%v, want %q %q %v", name, r.OS, r.OSUnsupported, r.OSAssumed, w.os, w.unsupported, w.assumed)
		}
		if r.ImageID != "" {
			t.Errorf("%s: ImageID = %q left after the pass", name, r.ImageID)
		}
	}
}

// TestAMIPlatformRealPlan prices nothing: it checks the OS each instance
// gets from a real plan (terraform + provider aws 6.66.0, us-east-1,
// 2026-12-22; data sources read during the plan, trimmed to the sections
// the parser reads).
func TestAMIPlatformRealPlan(t *testing.T) {
	data, err := os.ReadFile("testdata/planjson/ami_platform_plan.json")
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	checkOS(t, infra.Resources, map[string]osWant{
		"al2023":      {},
		"ssm_al":      {},
		"rhel":        {os: "rhel"},
		"suse":        {os: "sles"},
		"windows":     {os: "windows"},
		"ssm_win":     {os: "windows"},
		"win_data":    {os: "windows"}, // ASG <- launch template image_id = data.aws_ami
		"win_resolve": {os: "windows"}, // ASG <- launch template image_id = resolve:ssm:
		"win":         {os: "windows"}, // EKS ami_type
		"sql":         {unsupported: "Windows with SQL Server Standard"},
		"ubuntu_pro":  {unsupported: "Ubuntu Pro Linux"},
		"hardcoded":   {assumed: true},
	})
}

// TestAMIPlatformRealState: the same data sources as a deployed state keeps
// them (a real data-only apply), plus synthetic managed resources.
func TestAMIPlatformRealState(t *testing.T) {
	data, err := os.ReadFile("testdata/planjson/ami_platform.tfstate")
	if err != nil {
		t.Fatal(err)
	}
	infra, err := loadTerraformStateBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	checkOS(t, infra.Resources, map[string]osWant{
		"windows":   {os: "windows"},
		"suse":      {os: "sles"},
		"sql":       {unsupported: "Windows with SQL Server Standard"},
		"hardcoded": {assumed: true},
		"rhel":      {os: "rhel"}, // ASG <- launch template by id
	})
}

func TestAMIPlatformTerraformJoins(t *testing.T) {
	data := []byte(`{
		"prior_state": {"values": {"root_module": {"resources": [
			{"address": "data.aws_ami.win", "mode": "data", "type": "aws_ami", "name": "win",
			 "values": {"id": "ami-0win", "usage_operation": "RunInstances:0002", "platform_details": "Windows"}}
		]}}},
		"planned_values": {"root_module": {"resources": [
			{"address": "aws_launch_configuration.lc", "mode": "managed", "type": "aws_launch_configuration", "name": "lc",
			 "values": {"name": "win-lc", "image_id": "ami-0win", "instance_type": "m5.large"}},
			{"address": "aws_autoscaling_group.by_lc", "mode": "managed", "type": "aws_autoscaling_group", "name": "by_lc",
			 "values": {"launch_configuration": "win-lc", "desired_capacity": 2}},
			{"address": "aws_launch_template.lt", "mode": "managed", "type": "aws_launch_template", "name": "lt",
			 "values": {"id": "lt-0abc", "name": "win-lt", "image_id": "ami-0win", "instance_type": "m5.large"}},
			{"address": "aws_instance.from_lt", "mode": "managed", "type": "aws_instance", "name": "from_lt",
			 "values": {"instance_type": "m5.large", "launch_template": [{"id": "lt-0abc"}]}},
			{"address": "aws_eks_node_group.custom", "mode": "managed", "type": "aws_eks_node_group", "name": "custom",
			 "values": {"ami_type": "CUSTOM", "launch_template": [{"name": "win-lt", "version": "1"}], "scaling_config": [{"desired_size": 1}]}},
			{"address": "aws_eks_node_group.custom_no_image", "mode": "managed", "type": "aws_eks_node_group", "name": "custom_no_image",
			 "values": {"ami_type": "CUSTOM", "instance_types": ["m5.large"], "scaling_config": [{"desired_size": 1}]}},
			{"address": "aws_instance.after_apply", "mode": "managed", "type": "aws_instance", "name": "after_apply",
			 "values": {"instance_type": "m5.large"}}
		]}}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	checkOS(t, infra.Resources, map[string]osWant{
		"by_lc":           {os: "windows"},
		"from_lt":         {os: "windows"},
		"custom":          {os: "windows"},
		"custom_no_image": {assumed: true},
		"after_apply":     {assumed: true}, // ami only known after apply
	})
}

func TestAMIPlatformCloudFormation(t *testing.T) {
	const tpl = `{
  "Parameters": {
    "WinAmi": {"Type": "AWS::SSM::Parameter::Value<AWS::EC2::Image::Id>", "Default": "/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base"},
    "LinuxAmi": {"Type": "AWS::SSM::Parameter::Value<AWS::EC2::Image::Id>", "Default": "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64"},
    "NoDefault": {"Type": "AWS::EC2::Image::Id"}
  },
  "Mappings": {"Region": {"us-east-1": {"Ami": "ami-0123456789abcdef0"}}},
  "Resources": {
    "Resolve": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "ImageId": "{{resolve:ssm:/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base}}"}},
    "SqlResolve": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "ImageId": "{{resolve:ssm:/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-SQL_2022_Standard}}"}},
    "WinParam": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "ImageId": {"Ref": "WinAmi"}}},
    "LinuxParam": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "ImageId": {"Ref": "LinuxAmi"}}},
    "Literal": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "ImageId": "ami-0123456789abcdef0"}},
    "FindInMap": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "ImageId": {"Fn::FindInMap": ["Region", {"Ref": "AWS::Region"}, "Ami"]}}},
    "Unset": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "ImageId": {"Ref": "NoDefault"}}},
    "WinLt": {"Type": "AWS::EC2::LaunchTemplate", "Properties": {"LaunchTemplateData": {"InstanceType": "m5.large", "ImageId": {"Ref": "WinAmi"}}}},
    "FromLt": {"Type": "AWS::EC2::Instance", "Properties": {"InstanceType": "m5.large", "LaunchTemplate": {"LaunchTemplateId": {"Ref": "WinLt"}, "Version": "1"}}},
    "Asg": {"Type": "AWS::AutoScaling::AutoScalingGroup", "Properties": {"MinSize": "2", "MaxSize": "2", "DesiredCapacity": "2", "LaunchTemplate": {"LaunchTemplateId": {"Ref": "WinLt"}, "Version": "1"}}},
    "WinLc": {"Type": "AWS::AutoScaling::LaunchConfiguration", "Properties": {"InstanceType": "m5.large", "ImageId": "{{resolve:ssm:/aws/service/suse/sles/15-sp6/x86_64/latest}}"}},
    "AsgLc": {"Type": "AWS::AutoScaling::AutoScalingGroup", "Properties": {"MinSize": "1", "MaxSize": "1", "LaunchConfigurationName": {"Ref": "WinLc"}}},
    "Custom": {"Type": "AWS::EKS::Nodegroup", "Properties": {"NodeRole": "arn:aws:iam::1:role/x", "AmiType": "CUSTOM", "LaunchTemplate": {"Id": {"Ref": "WinLt"}}}}
  }
}`
	infra, err := loadCloudFormationBytes([]byte(tpl), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkOS(t, infra.Resources, map[string]osWant{
		"Resolve":    {os: "windows"},
		"SqlResolve": {unsupported: "Windows with SQL Server (Windows_Server-2022-English-Full-SQL_2022_Standard)"},
		"WinParam":   {os: "windows"},
		"LinuxParam": {},
		"Literal":    {assumed: true},
		"FindInMap":  {assumed: true},
		"Unset":      {assumed: true},
		"FromLt":     {os: "windows"},
		"Asg":        {os: "windows"},
		"AsgLc":      {os: "sles"},
		"Custom":     {os: "windows"},
	})
}

func TestAMIPlatformPulumi(t *testing.T) {
	const state = `{"deployment": {"resources": [
		{"urn": "urn:pulumi:s::p::aws:ec2/instance:Instance::literal", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {"ami": "ami-0123456789abcdef0", "instanceType": "m5.large"}},
		{"urn": "urn:pulumi:s::p::aws:ec2/instance:Instance::resolve", "type": "aws:ec2/instance:Instance", "custom": true, "inputs": {"ami": "resolve:ssm:/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base", "instanceType": "m5.large"}},
		{"urn": "urn:pulumi:s::p::aws:ec2/launchTemplate:LaunchTemplate::lt", "type": "aws:ec2/launchTemplate:LaunchTemplate", "custom": true, "inputs": {"instanceType": "m5.large", "imageId": "ami-0abc"}, "outputs": {"id": "lt-0abc"}},
		{"urn": "urn:pulumi:s::p::aws:autoscaling/group:Group::asg", "type": "aws:autoscaling/group:Group", "custom": true, "inputs": {"desiredCapacity": 2, "launchTemplate": {"id": "lt-0abc"}}}
	]}}`
	infra, err := loadPulumiBytes([]byte(state))
	if err != nil {
		t.Fatal(err)
	}
	checkOS(t, infra.Resources, map[string]osWant{
		"literal": {assumed: true},
		"resolve": {os: "windows"},
		"asg":     {assumed: true},
	})
}
