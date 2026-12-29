package cfnyaml

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func decoded(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%v in %s", err, data)
	}
	return v
}

func TestTemplateEqualsItsJSONTwin(t *testing.T) {
	got, err := ReadFile("testdata/shop.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/shop.json")
	if err != nil {
		t.Fatal(err)
	}
	if g, w := decoded(t, got), decoded(t, want); !reflect.DeepEqual(g, w) {
		t.Errorf("got  %v\nwant %v", g, w)
	}
	if same, err := ReadFile("testdata/shop.json"); err != nil || string(same) != string(want) {
		t.Errorf("a JSON template was changed (err %v)", err)
	}
}

func TestValues(t *testing.T) {
	for in, want := range map[string]string{
		`!GetAtt Nested.Outputs.Url`:   `{"Fn::GetAtt":["Nested","Outputs.Url"]}`,
		`!GetAtt [A, Arn]`:             `{"Fn::GetAtt":["A","Arn"]}`,
		`{"Fn::GetAtt": A.Arn}`:        `{"Fn::GetAtt":["A","Arn"]}`,
		`!GetAZs ""`:                   `{"Fn::GetAZs":""}`,
		`!Ref 123`:                     `{"Ref":"123"}`,
		`!If [C, !Ref A, !Ref B]`:      `{"Fn::If":["C",{"Ref":"A"},{"Ref":"B"}]}`,
		`!Transform {Name: M}`:         `{"Fn::Transform":{"Name":"M"}}`,
		`!FindInMap [M, !Ref R, k]`:    `{"Fn::FindInMap":["M",{"Ref":"R"},"k"]}`,
		`!Later x`:                     `{"Fn::Later":"x"}`,
		`2012-10-17`:                   `"2012-10-17"`,
		`2001-12-14T21:59:43Z`:         `"2001-12-14T21:59:43Z"`,
		`012345678901`:                 `"012345678901"`,
		`012345670123`:                 `"012345670123"`,
		`123456789012`:                 `123456789012`,
		`1.30`:                         `"1.30"`,
		`1.31`:                         `1.31`,
		`0`:                            `0`,
		`-5`:                           `-5`,
		`+5`:                           `5`,
		`0.5`:                          `0.5`,
		`.5`:                           `0.5`,
		`0x10`:                         `16`,
		`.inf`:                         `".inf"`,
		`"5"`:                          `"5"`,
		`!!str 5`:                      `"5"`,
		`yes`:                          `true`,
		`Off`:                          `false`,
		`"no"`:                         `"no"`,
		`TRUE`:                         `true`,
		`~`:                            `null`,
		`! plain`:                      `"plain"`,
		"[a, {b: [1, null]}]":          `["a",{"b":[1,null]}]`,
		"|\n  one\n  two":              `"one\ntwo\n"`,
		"{No: 1, 2012-10-17: x, 1: y}": `{"1":"y","2012-10-17":"x","No":1}`,
	} {
		got, err := ToJSON([]byte("v: " + in + "\n"))
		if err != nil {
			t.Errorf("%s: %v", in, err)
		} else if string(got) != `{"v":`+want+`}` {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
}

func TestErrorsNameTheLine(t *testing.T) {
	for in, want := range map[string]string{
		"a: &x 1\nb: *x\n":             "line 2: CloudFormation doesn't support YAML aliases (*x)",
		"a: &x {c: 1}\nb:\n  <<: *x\n": "line 3: CloudFormation doesn't support YAML merge keys",
		"a: 1\nb: 2\na: 3\n":           `line 3: "a" is repeated`,
		"a: !!binary aGk=\n":           "line 1: CloudFormation doesn't support the YAML tag !!binary",
		"? [a]\n: 1\n":                 "line 1: a key has to be plain text",
		"a: 1\n---\nb: 2\n":            "line 3: a second YAML document",
		"a: 1\nb: [1\nc: 2\n":          "isn't valid YAML: line ",
		"":                             "isn't valid YAML",
	} {
		if _, err := ToJSON([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
	if _, err := ToJSON([]byte("---\na: 1\n---\n")); err != nil {
		t.Errorf("a trailing separator: %v", err)
	}
}

func TestIs(t *testing.T) {
	for in, want := range map[string]bool{
		"Resources:\n  A:\n    Type: AWS::S3::Bucket\n":                                                  true,
		"Resources:\n  A:\n    Type: Custom::X\n  B: {Type: 'AWS::S3::Bucket'}":                          true,
		"Transform: AWS::Serverless-2016-10-31\nResources:\n  F:\n    Type: AWS::Serverless::Function\n": true,
		"Resources:\n  Fn::ForEach::L: [N, [a], {'Q${N}': {Type: AWS::SQS::Queue}}]\n":                   true,
		// Not valid YAML: still a template, so the error is about it.
		"Resources:\n  A:\n    Type: AWS::S3::Bucket\n    Properties: {a: [}\n": true,
		`{"Resources": {"A": {"Type": "AWS::S3::Bucket"}}}`:                     false,
		"resources:\n  Resources:\n    A:\n      Type: AWS::S3::Bucket\n":       false, // serverless.yml
		"name: x\nresources:\n  - {type: ec2, name: AWS::x}\n":                  false,
		"Resources: {a: {Type: other}} # AWS::\n":                               false,
		"Resources: AWS::\n":     false,
		"- AWS::\n- Resources\n": false,
		"":                       false,
	} {
		if got := Is([]byte(in)); got != want {
			t.Errorf("Is(%q) = %v", in, got)
		}
	}
}
