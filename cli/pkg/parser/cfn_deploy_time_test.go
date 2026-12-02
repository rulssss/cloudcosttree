package parser

import "testing"

// Found with the FinanzasRosa CDK examples: CDK's custom-resource handlers
// (BucketDeployment, S3 auto-delete) were priced as if they served 1M
// requests a month, and every Lambda appeared nested under its role's IAM
// policy (CDK adds DependsOn: <policy> only to order the deploy).
func TestCFNCustomResourceHandlersAreDeployTimeAndIAMIsNotAParent(t *testing.T) {
	tmpl := []byte(`{
	  "Resources": {
	    "ApiRolePolicy": {"Type": "AWS::IAM::Policy", "Properties": {"PolicyName": "p", "PolicyDocument": {}}},
	    "Api": {"Type": "AWS::Lambda::Function", "DependsOn": ["ApiRolePolicy"],
	            "Properties": {"Runtime": "nodejs22.x", "Handler": "index.handler", "MemorySize": 128}},
	    "DeployHandler": {"Type": "AWS::Lambda::Function",
	            "Properties": {"Runtime": "python3.13", "Handler": "index.handler", "MemorySize": 128}},
	    "DeploySpa": {"Type": "Custom::CDKBucketDeployment",
	            "Properties": {"ServiceToken": {"Fn::GetAtt": ["DeployHandler", "Arn"]}}}
	  }
	}`)
	infra, err := loadCloudFormationBytes(tmpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]bool{} // name -> DeployTimeOnly, top-level only
	for _, r := range infra.Resources {
		byName[r.Name] = r.DeployTimeOnly
		if r.Name == "ApiRolePolicy" && len(r.Children) > 0 {
			t.Fatalf("the IAM policy has children %v; a DependsOn on IAM must not nest", r.Children)
		}
	}
	deploy, ok := byName["DeployHandler"]
	if !ok || !deploy {
		t.Errorf("DeployHandler: top-level=%v DeployTimeOnly=%v, want a top-level deploy-time handler", ok, deploy)
	}
	api, ok := byName["Api"]
	if !ok || api {
		t.Errorf("Api: top-level=%v DeployTimeOnly=%v, want a top-level regular function", ok, api)
	}
}
