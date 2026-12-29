package parser

import (
	"encoding/json"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func infraFromShowJSON(t *testing.T, raw string) map[string]model.Resource {
	t.Helper()
	var show terraformShow
	if err := json.Unmarshal([]byte(raw), &show); err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructureFromShow(show)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		out[r.Address] = r
	}
	return out
}

// A plan that creates a bucket and its lifecycle configuration doesn't know
// the bucket's id yet: the two are joined by the reference, at the root, for
// each instance and inside a module instance.
func TestS3LifecycleOnABucketThePlanCreates(t *testing.T) {
	got := infraFromShowJSON(t, `{
"planned_values": {"root_module": {
 "resources": [
  {"address":"aws_s3_bucket.site","mode":"managed","type":"aws_s3_bucket","name":"site","values":{"bucket":"named"}},
  {"address":"aws_s3_bucket_lifecycle_configuration.site","mode":"managed","type":"aws_s3_bucket_lifecycle_configuration","name":"site","values":{}},
  {"address":"aws_s3_bucket.none","mode":"managed","type":"aws_s3_bucket","name":"none","values":{}},
  {"address":"aws_s3_bucket.pair[0]","mode":"managed","type":"aws_s3_bucket","name":"pair","values":{}},
  {"address":"aws_s3_bucket.pair[1]","mode":"managed","type":"aws_s3_bucket","name":"pair","values":{}},
  {"address":"aws_s3_bucket_lifecycle_configuration.second","mode":"managed","type":"aws_s3_bucket_lifecycle_configuration","name":"second","values":{}},
  {"address":"aws_s3_bucket.each[\"a.b\"]","mode":"managed","type":"aws_s3_bucket","name":"each","values":{}},
  {"address":"aws_s3_bucket.each[\"c\"]","mode":"managed","type":"aws_s3_bucket","name":"each","values":{}},
  {"address":"aws_s3_bucket_lifecycle_configuration.each[\"a.b\"]","mode":"managed","type":"aws_s3_bucket_lifecycle_configuration","name":"each","values":{}},
  {"address":"aws_s3_bucket_lifecycle_configuration.each[\"c\"]","mode":"managed","type":"aws_s3_bucket_lifecycle_configuration","name":"each","values":{}}
 ],
 "child_modules": [
  {"address":"module.m[\"x\"]","resources":[
   {"address":"module.m[\"x\"].aws_s3_bucket.b","mode":"managed","type":"aws_s3_bucket","name":"b","values":{}},
   {"address":"module.m[\"x\"].aws_s3_bucket_lifecycle_configuration.b[0]","mode":"managed","type":"aws_s3_bucket_lifecycle_configuration","name":"b","values":{}}]},
  {"address":"module.m[\"y\"]","resources":[
   {"address":"module.m[\"y\"].aws_s3_bucket.b","mode":"managed","type":"aws_s3_bucket","name":"b","values":{}}]}
 ]}},
"configuration": {"root_module": {
 "resources": [
  {"address":"aws_s3_bucket_lifecycle_configuration.site","type":"aws_s3_bucket_lifecycle_configuration","name":"site","expressions":{"bucket":{"references":["aws_s3_bucket.site.id","aws_s3_bucket.site"]}}},
  {"address":"aws_s3_bucket_lifecycle_configuration.second","type":"aws_s3_bucket_lifecycle_configuration","name":"second","expressions":{"bucket":{"references":["aws_s3_bucket.pair[1].id","aws_s3_bucket.pair[1]","aws_s3_bucket.pair"]}}},
  {"address":"aws_s3_bucket_lifecycle_configuration.each","type":"aws_s3_bucket_lifecycle_configuration","name":"each","expressions":{"bucket":{"references":["aws_s3_bucket.each","each.key"]}}}
 ],
 "module_calls": {"m": {"module": {"resources": [
  {"address":"aws_s3_bucket_lifecycle_configuration.b","type":"aws_s3_bucket_lifecycle_configuration","name":"b","expressions":{"bucket":{"references":["aws_s3_bucket.b.id","aws_s3_bucket.b"]}}}
 ]}}}}}}`)
	want := map[string]bool{
		"aws_s3_bucket.site":            true,
		"aws_s3_bucket.none":            false,
		"aws_s3_bucket.pair[0]":         false,
		"aws_s3_bucket.pair[1]":         true,
		`aws_s3_bucket.each["a.b"]`:     true,
		`aws_s3_bucket.each["c"]`:       true,
		`module.m["x"].aws_s3_bucket.b`: true,
		`module.m["y"].aws_s3_bucket.b`: false,
	}
	for address, lifecycle := range want {
		r, ok := got[address]
		if !ok || r.LifecycleConfigured != lifecycle {
			t.Errorf("%s: found %v, LifecycleConfigured = %v, want %v", address, ok, r.LifecycleConfigured, lifecycle)
		}
	}
}

// A data source read at apply time is in planned_values, but it isn't a
// resource: an instance it looks up must not be billed here, and a tag policy
// must not ask it for tags.
func TestPlanDataSourcesAreNotResources(t *testing.T) {
	got := infraFromShowJSON(t, `{"planned_values": {"root_module": {"resources": [
  {"address":"aws_instance.web","mode":"managed","type":"aws_instance","name":"web","values":{"instance_type":"t3.micro"}},
  {"address":"data.aws_instance.other","mode":"data","type":"aws_instance","name":"other","values":{"instance_type":"m5.4xlarge"}},
  {"address":"data.aws_iam_policy_document.p","mode":"data","type":"aws_iam_policy_document","name":"p","values":{}}
 ]}}}`)
	if _, ok := got["aws_instance.web"]; !ok {
		t.Error("the managed instance is missing")
	}
	for address := range got {
		if len(address) > 5 && address[:5] == "data." {
			t.Errorf("%s is in the tree", address)
		}
	}
}
