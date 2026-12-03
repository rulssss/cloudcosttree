package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// ebs_options.iops is read into OpenSearchIOPS (priced for io1 at
// OpenSearch's own ES:PIOPS rate), never the shared IOPS field.
func TestOpenSearchIOPSReadInAllFormats(t *testing.T) {
	tf, err := buildTerraformInfrastructure([]byte(`{"planned_values":{"root_module":{"resources":[
		{"address":"aws_opensearch_domain.d","type":"aws_opensearch_domain","name":"d","values":{
			"cluster_config":[{"instance_type":"r6g.large.search","instance_count":2}],
			"ebs_options":[{"ebs_enabled":true,"volume_type":"io1","volume_size":100,"iops":1000}]}}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfn, err := loadCloudFormationBytes([]byte(`{"Resources":{"D":{"Type":"AWS::OpenSearchService::Domain","Properties":{
		"ClusterConfig":{"InstanceType":"r6g.large.search","InstanceCount":2},
		"EBSOptions":{"EBSEnabled":true,"VolumeType":"io1","VolumeSize":100,"Iops":1000}}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := loadPulumiBytes([]byte(`{"deployment":{"resources":[{"urn":"urn:pulumi:s::p::aws:opensearch/domain:Domain::d",
		"type":"aws:opensearch/domain:Domain","custom":true,"inputs":{
		"clusterConfig":{"instanceType":"r6g.large.search","instanceCount":2},
		"ebsOptions":{"ebsEnabled":true,"volumeType":"io1","volumeSize":100,"iops":1000}}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		format string
		iops   int
		shared int
		n      int
	}{
		{"terraform", firstOpenSearch(tf.Resources).OpenSearchIOPS, firstOpenSearch(tf.Resources).IOPS, len(tf.Resources)},
		{"cloudformation", firstOpenSearch(cfn.Resources).OpenSearchIOPS, firstOpenSearch(cfn.Resources).IOPS, len(cfn.Resources)},
		{"pulumi", firstOpenSearch(pl.Resources).OpenSearchIOPS, firstOpenSearch(pl.Resources).IOPS, len(pl.Resources)},
	} {
		if c.iops != 1000 || c.shared != 0 {
			t.Errorf("%s: OpenSearchIOPS = %d (want 1000), shared IOPS = %d (want 0); %d resources", c.format, c.iops, c.shared, c.n)
		}
	}
}

func firstOpenSearch(rs []model.Resource) model.Resource {
	for _, r := range rs {
		if r.Type == "opensearch_domain" {
			return r
		}
	}
	return model.Resource{}
}
