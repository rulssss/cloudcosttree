package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Resources whose AWS schema has no tags (a bucket policy, a route table
// association) are marked Untaggable, so a "required tags" policy doesn't
// flag something that can never carry a tag. Found verifying the default
// policies.yaml on FinanzasRosa D: 12 of its 55 resources could never pass.
func TestUntaggableFromSourceSchema(t *testing.T) {
	const tfState = `{"version":4,"resources":[
	  {"mode":"managed","type":"aws_s3_bucket","name":"site","instances":[{"attributes":{"bucket":"site"}}]},
	  {"mode":"managed","type":"aws_s3_bucket_policy","name":"site_policy","instances":[{"attributes":{"bucket":"site"}}]},
	  {"mode":"managed","type":"aws_route_table_association","name":"a","instances":[{"attributes":{}}]}
	]}`
	const cfn = `{"Resources":{
	  "Site":{"Type":"AWS::S3::Bucket","Properties":{}},
	  "SitePolicy":{"Type":"AWS::S3::BucketPolicy","Properties":{"Bucket":"site"}},
	  "Inline":{"Type":"AWS::IAM::Policy","Properties":{"PolicyName":"p"}}
	}}`
	const pulumi = `{"deployment":{"resources":[
	  {"urn":"urn:pulumi:dev::p::aws:s3/bucket:Bucket::site","custom":true,"type":"aws:s3/bucket:Bucket","inputs":{}},
	  {"urn":"urn:pulumi:dev::p::aws:s3/bucketPolicy:BucketPolicy::sitePolicy","custom":true,"type":"aws:s3/bucketPolicy:BucketPolicy","inputs":{"bucket":"site"}}
	]}}`

	tf, err := loadTerraformStateBytes([]byte(tfState))
	if err != nil {
		t.Fatalf("terraform state: %v", err)
	}
	cf, err := loadCloudFormationBytes([]byte(cfn), nil)
	if err != nil {
		t.Fatalf("cloudformation: %v", err)
	}
	pu, err := loadPulumiBytes([]byte(pulumi))
	if err != nil {
		t.Fatalf("pulumi: %v", err)
	}

	check := func(label string, infra model.Infrastructure, expect map[string]bool) {
		t.Helper()
		got := map[string]bool{}
		var walk func([]model.Resource)
		walk = func(rs []model.Resource) {
			for _, r := range rs {
				got[r.Name] = r.Untaggable
				walk(r.Children)
			}
		}
		walk(infra.Resources)
		for name, untaggable := range expect {
			v, ok := got[name]
			if !ok {
				t.Errorf("%s: resource %q not found (have %v)", label, name, got)
				continue
			}
			if v != untaggable {
				t.Errorf("%s: %q Untaggable = %v, want %v", label, name, v, untaggable)
			}
		}
	}
	check("terraform", tf, map[string]bool{"site": false, "site_policy": true, "a": true})
	check("cloudformation", cf, map[string]bool{"Site": false, "SitePolicy": true, "Inline": true})
	check("pulumi", pu, map[string]bool{"site": false, "sitePolicy": true})
}
