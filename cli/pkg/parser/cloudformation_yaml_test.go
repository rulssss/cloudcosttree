package parser

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func loadBody(t *testing.T, name, body string) (model.Infrastructure, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadInfrastructure(path, "")
}

func TestCloudFormationYAMLLoadsLikeItsJSONTwin(t *testing.T) {
	fromYAML, err := LoadInfrastructure("../cfnyaml/testdata/shop.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := LoadInfrastructure("../cfnyaml/testdata/shop.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromYAML, fromJSON) {
		t.Errorf("YAML %+v\nJSON %+v", fromYAML, fromJSON)
	}
	byName := map[string]model.Resource{}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for _, r := range rs {
			byName[r.Name] = r
			walk(r.Children)
		}
	}
	walk(fromYAML.Resources)
	if web := byName["Web"]; web.InstanceType != "m5.large" {
		t.Errorf("Web = %+v, want the parameter's default", web)
	}
	// An unquoted version still counts (Extended Support is priced by it).
	if db := byName["Db"]; db.DBEngineVersion != "11.22" || !db.MultiAZ {
		t.Errorf("Db engine version %q, multi-AZ %v", db.DBEngineVersion, db.MultiAZ)
	}
	if notice := TakeSAMNotice(); notice != "" {
		t.Errorf("notice without SAM: %q", notice)
	}
}

func TestCloudFormationYAMLParamsFile(t *testing.T) {
	dir := t.TempDir()
	tmpl, params := filepath.Join(dir, "t.yaml"), filepath.Join(dir, "p.json")
	for path, body := range map[string]string{
		tmpl:   "Parameters:\n  Size: {Type: String}\nResources:\n  Web:\n    Type: AWS::EC2::Instance\n    Properties:\n      InstanceType: !Ref Size\n",
		params: `{"Size": "c5.xlarge"}`,
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	infra, err := LoadInfrastructure(tmpl, params)
	if err != nil || infra.Resources[0].InstanceType != "c5.xlarge" {
		t.Errorf("%+v, %v", infra, err)
	}
}

func TestSAMResourcesArePriced(t *testing.T) {
	infra, err := loadBody(t, "t.yaml", `
Transform: AWS::Serverless-2016-10-31
Globals:
  Function: {MemorySize: 512, Architectures: [arm64], Tags: {team: core}}
  Api: {CacheClusterEnabled: true, CacheClusterSize: "0.5"}
  HttpApi: {Tags: {team: web}}
Resources:
  F:
    Type: AWS::Serverless::Function
    Properties:
      AutoPublishAlias: live
      ProvisionedConcurrencyConfig: {ProvisionedConcurrentExecutions: 2}
      Events: {Get: {Type: Api, Properties: {Path: /, Method: get}}}
  S: {Type: AWS::Serverless::StateMachine, Properties: {Type: EXPRESS}}
  T: {Type: AWS::Serverless::SimpleTable, Properties: {ProvisionedThroughput: {ReadCapacityUnits: 10, WriteCapacityUnits: 5}}}
  W: {Type: AWS::Serverless::HttpApi}
`)
	if err != nil {
		t.Fatal(err)
	}
	if n := TakeSAMNotice(); n != "" {
		t.Errorf("notice with everything priced: %q", n)
	}
	got := map[string]model.Resource{}
	for _, r := range infra.Resources {
		got[r.Name] = r
	}
	if f := got["F"]; f.Type != "lambda_function" || f.LambdaMemoryMB != 512 || f.LambdaArchitecture != "arm64" || f.Tags["team"] != "core" {
		t.Errorf("function: %+v", f)
	}
	if a := got["FAliaslive"]; a.Type != "lambda_provisioned_concurrency_config" || a.Count != 2 || a.LambdaArchitecture != "arm64" {
		t.Errorf("alias: %+v", a)
	}
	if s := got["ServerlessRestApiProdStage"]; s.Type != "api_gateway_stage_cache" || s.InstanceType != "0.5" {
		t.Errorf("implicit API's stage: %+v", s)
	}
	if s := got["S"]; s.Type != "step_functions" || s.StepFunctionsType != "EXPRESS" {
		t.Errorf("state machine: %+v", s)
	}
	if w := got["W"]; w.APIGatewayType != "HTTP" || w.Tags["team"] != "web" {
		t.Errorf("HTTP API: %+v", w)
	}
	if d := got["T"]; !strings.HasPrefix(d.Type, "dynamodb") {
		t.Errorf("table: %+v", d)
	}
}

// What SAM makes of these isn't known: a nested application's template is
// somewhere else, for example. The queue, the function and its role are read.
func TestOtherSAMResourcesAreNamedNotPriced(t *testing.T) {
	const app = "Transform: AWS::Serverless-2016-10-31\nResources:\n  Nested:\n    Type: AWS::Serverless::Application\n"
	infra, err := loadBody(t, "t.yaml", app+"  Queue:\n    Type: AWS::SQS::Queue\n  Link:\n    Type: AWS::Serverless::Connector\n  F:\n    Type: AWS::Serverless::Function\n")
	if err != nil || len(infra.Resources) != 3 {
		t.Fatalf("%d resources, %v", len(infra.Resources), err)
	}
	if n := TakeSAMNotice(); !strings.HasSuffix(n, "missing: Nested (Application).") {
		t.Errorf("notice = %q", n)
	}
	if n := TakeSAMNotice(); n != "" {
		t.Errorf("notice not cleared: %q", n)
	}

	_, err = loadBody(t, "t.yaml", app)
	if !errors.Is(err, ErrNoSupportedResources) || !strings.Contains(err.Error(), "Nested (Application)") {
		t.Errorf("only SAM resources: %v", err)
	}
	TakeSAMNotice()

	_, err = loadBody(t, "t.json", `{"Resources":{"N":{"Type":"AWS::Serverless::Application"},"Q":{"Type":"AWS::SQS::Queue"}}}`)
	if n := TakeSAMNotice(); err != nil || !strings.Contains(n, "N (Application)") {
		t.Errorf("JSON: notice %q, %v", n, err)
	}
}

func TestOtherYAMLIsStillItself(t *testing.T) {
	infra, err := loadBody(t, "infra.yaml", "name: shop\nprovider: aws\nregion: us-east-1\nresources:\n  - {type: ec2, name: web, instance_type: m5.large}\n")
	if err != nil || infra.Name != "shop" {
		t.Errorf("own schema: %+v, %v", infra, err)
	}
	if _, err := loadBody(t, "infra.yaml", "name: x\nResources: {a: {Type: other}}\n"); err == nil || strings.Contains(err.Error(), "CloudFormation") {
		t.Errorf("Resources of another kind: %v", err)
	}
	if _, err := loadBody(t, "t.yaml", "Resources:\n  A:\n    Type: AWS::SQS::Queue\n    Properties: {a: [}\n"); err == nil || !strings.Contains(err.Error(), "template isn't valid YAML: line ") {
		t.Errorf("broken template: %v", err)
	}
}
