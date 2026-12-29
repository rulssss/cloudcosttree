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

func TestSAMResourcesAreNamedNotPriced(t *testing.T) {
	const function = "Transform: AWS::Serverless-2016-10-31\nResources:\n  Api:\n    Type: AWS::Serverless::Function\n"
	infra, err := loadBody(t, "t.yaml", function+"  Queue:\n    Type: AWS::SQS::Queue\n")
	if err != nil || len(infra.Resources) != 1 {
		t.Fatalf("%d resources, %v", len(infra.Resources), err)
	}
	if n := TakeSAMNotice(); !strings.Contains(n, "Api (Function)") || strings.Contains(n, "Queue") {
		t.Errorf("notice = %q", n)
	}
	if n := TakeSAMNotice(); n != "" {
		t.Errorf("notice not cleared: %q", n)
	}

	_, err = loadBody(t, "t.yaml", function)
	if !errors.Is(err, ErrNoSupportedResources) || !strings.Contains(err.Error(), "Api (Function)") {
		t.Errorf("only SAM resources: %v", err)
	}
	TakeSAMNotice()

	_, err = loadBody(t, "t.json", `{"Resources":{"F":{"Type":"AWS::Serverless::Function"},"Q":{"Type":"AWS::SQS::Queue"}}}`)
	if n := TakeSAMNotice(); err != nil || !strings.Contains(n, "F (Function)") {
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
