package parser

import (
	"errors"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func namesOf(infra model.Infrastructure) map[string]model.Resource {
	out := map[string]model.Resource{}
	for _, r := range infra.Resources {
		out[r.Name] = r
	}
	return out
}

func TestCloudFormationLoopsArePriced(t *testing.T) {
	infra, err := LoadInfrastructure("../cfntemplate/testdata/reference.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	got := namesOf(infra)
	for name, size := range map[string]string{"InstanceA": "m5.xlarge", "InstanceB": "m5.4xlarge", "InstanceC": "c5.2xlarge"} {
		if got[name].InstanceType != size {
			t.Errorf("%s = %q, want %q", name, got[name].InstanceType, size)
		}
	}
	if n := TakeLoopNotice(); n != "" {
		t.Errorf("notice with every loop read: %q", n)
	}
}

func TestCloudFormationLoopNotRead(t *testing.T) {
	const loop = "Parameters:\n  Names: {Type: CommaDelimitedList}\nResources:\n  Fn::ForEach::Queues:\n    - N\n    - !Ref Names\n    - Queue${N}:\n        Type: AWS::SQS::Queue\n"
	infra, err := loadBody(t, "t.yaml", loop+"  Web:\n    Type: AWS::EC2::Instance\n    Properties: {InstanceType: m5.large}\n")
	if err != nil || len(infra.Resources) != 1 {
		t.Fatalf("%+v, %v", infra.Resources, err)
	}
	if n := TakeLoopNotice(); !strings.Contains(n, "Fn::ForEach::Queues") {
		t.Errorf("notice = %q", n)
	}
	if n := TakeLoopNotice(); n != "" {
		t.Errorf("notice not cleared: %q", n)
	}
	_, err = loadBody(t, "t.yaml", loop)
	if !errors.Is(err, ErrNoSupportedResources) || !strings.Contains(err.Error(), "Fn::ForEach::Queues") {
		t.Errorf("only that loop: %v", err)
	}
	TakeLoopNotice()
}

func TestCloudFormationListParameter(t *testing.T) {
	const tmpl = "Parameters:\n  Subnets: {Type: 'List<AWS::EC2::Subnet::Id>', Default: 'subnet-1, subnet-2,subnet-3'}\n  Text: {Type: String, Default: 'subnet-1,subnet-2'}\nResources:\n  E:\n    Type: AWS::EC2::VPCEndpoint\n    Properties: {VpcEndpointType: Interface, ServiceName: com.amazonaws.us-east-1.ssm, VpcId: vpc-1, SubnetIds: "
	for value, want := range map[string]int{"!Ref Subnets": 3, "!Split [',', !Ref Text]": 2, "[subnet-1]": 1} {
		infra, err := loadBody(t, "t.yaml", tmpl+value+"}\n")
		if err != nil {
			t.Fatal(err)
		}
		if got := infra.Resources[0]; got.Count != want {
			t.Errorf("%s: %d zones, want %d", value, got.Count, want)
		}
	}
}
