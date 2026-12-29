package cfntemplate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cfnyaml"
)

func resources(t *testing.T, tmpl Template) map[string]any {
	t.Helper()
	var doc struct{ Resources map[string]any }
	if err := json.Unmarshal(tmpl.JSON, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Resources
}

func forPrices(t *testing.T, body string, params map[string]any) (map[string]any, Template) {
	t.Helper()
	tmpl, err := ForPrices([]byte(body), params)
	if err != nil {
		t.Fatal(err)
	}
	return resources(t, tmpl), tmpl
}

// The examples of the Fn::ForEach page of the CloudFormation reference, in
// their two forms, against the template AWS says they become.
func TestAWSExamples(t *testing.T) {
	read := func(name string) map[string]any {
		data, err := cfnyaml.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tmpl, err := ForPrices(data, nil)
		if err != nil || len(tmpl.UnreadLoops) > 0 {
			t.Fatalf("%s: %v, unread %v", name, err, tmpl.UnreadLoops)
		}
		return resources(t, tmpl)
	}
	for _, name := range []string{"topics", "tables", "nat", "nested", "reference", "properties", "cidrs"} {
		want := read(name + ".want.yaml")
		for _, form := range []string{".json", ".yaml"} {
			got := read(name + form)
			if name == "properties" { // its JSON and YAML have a different UserData
				for _, m := range []map[string]any{got, want} {
					for _, r := range m {
						delete(r.(map[string]any)["Properties"].(map[string]any), "UserData")
					}
				}
			}
			if !reflect.DeepEqual(got, want) {
				g, _ := json.MarshalIndent(got, "", " ")
				w, _ := json.MarshalIndent(want, "", " ")
				t.Errorf("%s%s:\n%s\nwant\n%s", name, form, g, w)
			}
		}
	}
}

const loopOverParam = `{"Parameters":{"Names":{"Type":"CommaDelimitedList"%s}},"Resources":{
 "Fixed":{"Type":"AWS::SQS::Queue"},
 "Fn::ForEach::Queues":["N",{"Ref":"Names"},{"Queue${N}":{"Type":"AWS::SQS::Queue","Properties":{"QueueName":{"Fn::Sub":"q-${N}"}}}}]}}`

func TestLoopOverParameter(t *testing.T) {
	withDefault := strings.Replace(loopOverParam, "%s", `,"Default":"A, B"`, 1)
	noDefault := strings.Replace(loopOverParam, "%s", "", 1)
	got, _ := forPrices(t, withDefault, nil)
	if len(got) != 3 || got["QueueB"] == nil {
		t.Errorf("default: %v", got)
	}
	for _, override := range []any{"C,D,E", []any{"C", "D", "E"}} {
		if got, _ = forPrices(t, withDefault, map[string]any{"Names": override}); len(got) != 4 || got["QueueE"] == nil {
			t.Errorf("override %v: %v", override, got)
		}
	}
	got, tmpl := forPrices(t, noDefault, nil)
	if len(got) != 1 || !reflect.DeepEqual(tmpl.UnreadLoops, []string{"Fn::ForEach::Queues"}) {
		t.Errorf("no value: %v, unread %v", got, tmpl.UnreadLoops)
	}
	if _, tmpl = forPrices(t, noDefault, map[string]any{"Names": ""}); len(tmpl.UnreadLoops) != 1 {
		t.Errorf("blank value: unread %v", tmpl.UnreadLoops)
	}
}

func TestReadForPolicies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.json")
	read := func(body string) map[string]any {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		tmpl, err := ReadForPolicies(path)
		if err != nil {
			t.Fatal(err)
		}
		return resources(t, tmpl)
	}
	// Unknown collection: once, and no text with the variable is a literal.
	got := read(`{"Parameters":{"L":{"Type":"CommaDelimitedList"}},"Resources":{"Fn::ForEach::B":["N",{"Ref":"L"},{"B${N}":{"Type":"AWS::S3::Bucket","Properties":{"BucketName":"b-${N}","Other":{"Fn::Sub":"o-${N}"}}}}]}}`)
	want := map[string]any{"B${N}": map[string]any{"Type": "AWS::S3::Bucket", "Properties": map[string]any{
		"BucketName": map[string]any{"Fn::Sub": "b-${N}"}, "Other": map[string]any{"Fn::Sub": "o-${N}"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unread loop: %v", got)
	}
	// A parameter's default gives the loop, but no name.
	got = read(`{"Parameters":{"L":{"Type":"CommaDelimitedList","Default":"a"},"E":{"Type":"String","Default":"dev"}},
	 "Mappings":{"M":{"dev":{"N":"x"}}},"Resources":{"Fn::ForEach::B":["N",{"Ref":"L"},{"B${N}":{"Properties":{
	 "ByParam":{"Fn::FindInMap":["M",{"Ref":"E"},"N"]},"Sub":{"Fn::Sub":"${E}-${N}"},"ByKey":{"Fn::FindInMap":["M","dev","N"]}}}}]}}`)
	want = map[string]any{"Ba": map[string]any{"Properties": map[string]any{
		"ByParam": map[string]any{"Fn::FindInMap": []any{"M", map[string]any{"Ref": "E"}, "N"}},
		"Sub":     map[string]any{"Fn::Sub": "${E}-a"}, "ByKey": "x"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("defaults: %v", got)
	}
}

func TestFunctions(t *testing.T) {
	const head = `{"Parameters":{"Env":{"Type":"String","Default":"dev"},"Ids":{"Type":"List<AWS::EC2::Subnet::Id>","Default":"a, b,c"},
	 "Joined":{"Type":"String","Default":"x|dev"},"Ports":{"Type":"List<Number>","Default":80},"Ssm":{"Type":"AWS::SSM::Parameter::Value<List<String>>","Default":"/p,q"}},
	 "Mappings":{"M":{"dev":{"Size":"m5.large","Subnets":["s1","s2"],"Env":"prod","N":3},"prod":{"Size":"m5.xlarge"}}},
	 "Resources":{"R":{"Properties":{"P":`
	for _, c := range []struct{ in, want string }{
		{`{"Fn::FindInMap":["M",{"Ref":"Env"},"Size"]}`, `"m5.large"`},
		{`{"Fn::FindInMap":["M",{"Fn::FindInMap":["M",{"Ref":"Env"},"Env"]},"Size"]}`, `"m5.xlarge"`},
		{`{"Fn::FindInMap":["M",{"Fn::Select":[1,{"Fn::Split":["|",{"Ref":"Joined"}]}]},"Subnets"]}`, `["s1","s2"]`},
		{`{"Fn::FindInMap":["M","dev","N"]}`, `3`},
		{`{"Fn::FindInMap":["M","qa","Size",{"DefaultValue":"t3.micro"}]}`, `"t3.micro"`},
		{`{"Fn::FindInMap":["M","qa","Size",{"DefaultValue":{"Ref":"Other"}}]}`, `{"Ref":"Other"}`},
		{`{"Fn::FindInMap":["M","qa","Size",{"DefaultValue":{"Ref":"AWS::NoValue"}}]}`, ``},
		{`{"Fn::FindInMap":["M","qa","Size"]}`, `{"Fn::FindInMap":["M","qa","Size"]}`},
		// The default is for a key that isn't there, not for one that isn't known.
		{`{"Fn::FindInMap":["M",{"Ref":"AWS::Region"},"Size",{"DefaultValue":"t3.micro"}]}`, `{"Fn::FindInMap":["M",{"Ref":"AWS::Region"},"Size",{"DefaultValue":"t3.micro"}]}`},
		{`{"Fn::Split":[",",{"Fn::Join":[",",{"Ref":"Ids"}]}]}`, `["a","b","c"]`},
		{`{"Fn::Length":{"Ref":"Ids"}}`, `3`},
		{`{"Fn::Length":[{"Ref":"A"},{"Ref":"B"}]}`, `2`},
		{`{"Fn::Length":{"Ref":"Ports"}}`, `1`},
		{`{"Fn::Length":{"Ref":"Ssm"}}`, `{"Fn::Length":{"Ref":"Ssm"}}`},
		{`{"Fn::Sub":"${Env}-${!Env}-${Env}"}`, `"dev-${Env}-dev"`},
		{`{"Fn::Sub":["${A}-${Env}",{"A":{"Fn::FindInMap":["M","dev","Env"]}}]}`, `"prod-dev"`},
		{`{"Fn::Sub":"${Queue.Arn}/${Env}"}`, `{"Fn::Sub":"${Queue.Arn}/${Env}"}`},
		{`{"Fn::Select":[0,[{"Ref":"SubnetA"},"b"]]}`, `{"Ref":"SubnetA"}`},
		{`{"Fn::Select":["9",["a"]]}`, `{"Fn::Select":["9",["a"]]}`},
		{`{"Ref":"AWS::NoValue"}`, ``},
		{`["a",{"Ref":"AWS::NoValue"}]`, `["a"]`},
		{`{"Fn::If":["C",{"Ref":"AWS::NoValue"},{"A":{"Ref":"AWS::NoValue"},"B":1}]}`, `{"Fn::If":["C",{"Ref":"AWS::NoValue"},{"B":1}]}`},
		{`{"Fn::Unknown":["a"]}`, `{"Fn::Unknown":["a"]}`},
	} {
		got, _ := forPrices(t, head+c.in+`}}}}`, nil)
		p, set := got["R"].(map[string]any)["Properties"].(map[string]any)["P"]
		if c.want == "" {
			if set {
				t.Errorf("%s = %v, want it gone", c.in, p)
			}
			continue
		}
		var want any
		if err := json.Unmarshal([]byte(c.want), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(p, want) {
			t.Errorf("%s = %v, want %v", c.in, p, want)
		}
	}
}

func TestBadLoops(t *testing.T) {
	deep := `{"X${A}":1}`
	for range 9 {
		deep = `{"Fn::ForEach::L":["A",["1","2","3","4","5","6","7","8","9","${A}${A}"],` + deep + `]}`
	}
	for body, want := range map[string]string{
		`{"Fn::ForEach::L":["N",["a"]]}`:                                "needs a list of three",
		`{"Fn::ForEach::L":[{"Ref":"N"},["a"],{}]}`:                     "needs a list of three",
		`{"Fn::ForEach::L":["N",["a","b"],{"Same":{}}]}`:                `"Same" more than once`,
		`{"QA":{},"Fn::ForEach::L":["N",["A"],{"Q${N}":{}}]}`:           `"QA" more than once`,
		`{"Fn::ForEach::L":["N",["1","2"],{"X${N}":` + deep + `}]}`:     "more than once",
		`{"Fn::ForEach::L":["N",["a","b"],{"X${N}":` + bomb(30) + `}]}`: "more than CloudFormation accepts",
	} {
		if _, err := ForPrices([]byte(`{"Resources":`+body+`}`), nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.80s: %v, want %q", body, err, want)
		}
	}
}

// bomb nests loops with their own variable: 4^n resources.
func bomb(n int) string {
	key, open, end := "R", "", ""
	for i := range n {
		v := string(rune('a'+i%26)) + strings.Repeat("x", i/26)
		key += "${" + v + "}"
		open += `{"Fn::ForEach::L` + v + `":["` + v + `",["1","2","3","4"],`
		end += "]}"
	}
	return open + `{"` + key + `":{}}` + end
}
