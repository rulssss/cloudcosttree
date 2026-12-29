package iam

import (
	"fmt"
	"os"
	"path/filepath"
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

// A loop is read like the resources it gives. When its collection isn't
// known, its permissions are still in the policy and nothing is narrowed.
func TestCloudFormationLoops(t *testing.T) {
	const body = `
Parameters:
  Names: {Type: CommaDelimitedList%s}
Resources:
  Fn::ForEach::All:
    - N
    - !Ref Names
    - Bucket${N}:
        Type: AWS::S3::Bucket
        Properties:
          BucketName: !Sub 'shop-${N}'
          Fn::ForEach::Props:
            - P
            - !Ref Names
            - ${P}: {}
      Role${N}:
        Type: AWS::IAM::Role
        Properties:
          Policies:
            - PolicyName: read
              PolicyDocument:
                Statement: [{Effect: Allow, Action: 'dynamodb:Scan', Resource: '*'}]
      Fn${N}:
        Type: AWS::Lambda::Function
        Properties:
          Role: !GetAtt 'Role${N}.Arn'
`
	scan := func(def string) (map[string]ResourceInstance, int) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "t.yaml")
		if err := os.WriteFile(path, []byte(fmt.Sprintf(body, def)), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := ScanCloudFormation(path)
		if err != nil {
			t.Fatal(err)
		}
		policies, err := DeclaredPoliciesCloudFormation(path)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]ResourceInstance{}
		for _, i := range result.Instances {
			out[i.Name] = i
		}
		return out, len(policies)
	}
	known, policies := scan(", Default: 'a,b'")
	if len(known) != 6 || policies != 2 || known["Bucketb"].Attrs["bucketname"] != "shop-b" ||
		!reflect.DeepEqual(known["Fnb"].Roles, []string{DeclaredRole + "Roleb"}) {
		t.Errorf("known: %d policies, %+v", policies, known)
	}
	unread, policies := scan("")
	bucket, fn := unread["Bucket${N}"], unread["Fn${N}"]
	if len(unread) != 3 || policies != 1 || bucket.Attrs["bucketname"] != "" || bucket.Declared != nil ||
		!reflect.DeepEqual(fn.Roles, []string{UnreadRole}) {
		t.Errorf("not known: %d policies, %+v", policies, unread)
	}
}
