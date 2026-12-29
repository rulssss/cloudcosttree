package iam

import (
	"reflect"
	"testing"
)

func TestCloudFormationYAMLScansLikeItsJSONTwin(t *testing.T) {
	const y, j = "../cfnyaml/testdata/shop.yaml", "../cfnyaml/testdata/shop.json"
	fromYAML, err := ScanCloudFormation(y)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := ScanCloudFormation(j)
	if err != nil {
		t.Fatal(err)
	}
	if len(fromYAML.Instances) != 9 || !reflect.DeepEqual(fromYAML, fromJSON) {
		t.Errorf("YAML %+v\nJSON %+v", fromYAML, fromJSON)
	}
	policiesYAML, err := DeclaredPoliciesCloudFormation(y)
	if err != nil {
		t.Fatal(err)
	}
	policiesJSON, err := DeclaredPoliciesCloudFormation(j)
	if err != nil {
		t.Fatal(err)
	}
	if len(policiesYAML) != 1 || !reflect.DeepEqual(policiesYAML, policiesJSON) {
		t.Errorf("YAML %+v\nJSON %+v", policiesYAML, policiesJSON)
	}
}
