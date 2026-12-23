package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func loadPlanFixture(t *testing.T, parts ...string) model.Infrastructure {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, append(parts, "plan.json")...)...))
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatal(err)
	}
	return infra
}

func topLevelTypes(infra model.Infrastructure) map[string]bool {
	out := map[string]bool{}
	for _, r := range infra.Resources {
		out[r.Address] = true
	}
	return out
}

// With no VPC or subnet in the module, network furniture (an EIP, a
// security group) stays at the top level instead of nesting under the
// module's first resource (it used to land under the aws_amplify_app).
func TestNetworkFurnitureWithoutVPCStaysTopLevel(t *testing.T) {
	top := topLevelTypes(loadPlanFixture(t, "treeroot", "no-vpc"))
	for _, addr := range []string{"aws_amplify_app.site", "aws_eip.e", "aws_security_group.sg"} {
		if !top[addr] {
			t.Errorf("%s is not top-level", addr)
		}
	}
}

// With a VPC, the EIP still folds under it.
func TestNetworkFurnitureFoldsUnderVPC(t *testing.T) {
	infra := loadPlanFixture(t, "treeroot", "with-vpc")
	vpc, ok := findResourceByAddress(infra.Resources, "aws_vpc.main")
	if !ok {
		t.Fatal("no aws_vpc.main")
	}
	if _, ok := findResourceByAddress(vpc.Children, "aws_eip.e"); !ok {
		t.Error("aws_eip.e is not under aws_vpc.main")
	}
	if top := topLevelTypes(infra); !top["aws_amplify_app.site"] {
		t.Error("aws_amplify_app.site is not top-level")
	}
}

// An HTTP API, its Lambda, integration, route and permission inside a
// module with for_each: each module instance's API gets its own Lambda;
// the "big" instance's route uses AWS_IAM, so its API is disqualified.
func TestAPIGatewayLambdaProxyInModuleInstances(t *testing.T) {
	infra := loadPlanFixture(t, "apigwmodule")
	small, ok := findResourceByAddress(infra.Resources, `module.api["small"].aws_apigatewayv2_api.api`)
	if !ok {
		t.Fatal("no small API")
	}
	if got := small.APIGatewayLambdaProxySimpleTarget; got != "fn-small" {
		t.Errorf(`small API target = %q, want "fn-small"`, got)
	}
	big, ok := findResourceByAddress(infra.Resources, `module.api["big"].aws_apigatewayv2_api.api`)
	if !ok {
		t.Fatal("no big API")
	}
	if got := big.APIGatewayLambdaProxySimpleTarget; got != "" {
		t.Errorf("big API (AWS_IAM route) target = %q, want none", got)
	}
}
