package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Engine version (OpenSearch Extended Support) and gp3 throughput, in all
// three formats, copied to the master/warm children; the legacy
// Elasticsearch resources default to 1.5 when the version is absent (AWS's
// documented default) but never assume one for an unresolved value.
func TestOpenSearchEngineVersionReadInAllFormats(t *testing.T) {
	tf, err := buildTerraformInfrastructure([]byte(`{"planned_values":{"root_module":{"resources":[
		{"address":"aws_opensearch_domain.d","type":"aws_opensearch_domain","name":"d","values":{
			"engine_version":"OpenSearch_2.5",
			"cluster_config":[{"instance_type":"r6g.large.search","instance_count":2,"dedicated_master_enabled":true,"dedicated_master_type":"c6g.large.search","dedicated_master_count":3}],
			"ebs_options":[{"ebs_enabled":true,"volume_type":"gp3","volume_size":100,"iops":4000,"throughput":250}]}},
		{"address":"aws_elasticsearch_domain.legacy","type":"aws_elasticsearch_domain","name":"legacy","values":{
			"cluster_config":[{"instance_type":"r6g.large.search","instance_count":1}]}},
		{"address":"aws_elasticsearch_domain.v","type":"aws_elasticsearch_domain","name":"v","values":{
			"elasticsearch_version":"7.10","cluster_config":[{"instance_type":"r6g.large.search","instance_count":1}]}}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfn, err := loadCloudFormationBytes([]byte(`{"Resources":{
		"D":{"Type":"AWS::OpenSearchService::Domain","Properties":{"EngineVersion":"OpenSearch_2.5",
			"ClusterConfig":{"InstanceType":"r6g.large.search","InstanceCount":2,"DedicatedMasterEnabled":true,"DedicatedMasterType":"c6g.large.search","DedicatedMasterCount":3},
			"EBSOptions":{"EBSEnabled":true,"VolumeType":"gp3","VolumeSize":100,"Iops":4000,"Throughput":250}}},
		"Legacy":{"Type":"AWS::Elasticsearch::Domain","Properties":{"ElasticsearchClusterConfig":{"InstanceType":"r6g.large.search","InstanceCount":1}}},
		"V":{"Type":"AWS::Elasticsearch::Domain","Properties":{"ElasticsearchVersion":"7.10","ElasticsearchClusterConfig":{"InstanceType":"r6g.large.search","InstanceCount":1}}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := loadPulumiBytes([]byte(`{"deployment":{"resources":[
		{"urn":"urn:pulumi:s::p::aws:opensearch/domain:Domain::d","type":"aws:opensearch/domain:Domain","custom":true,"inputs":{
			"engineVersion":"OpenSearch_2.5",
			"clusterConfig":{"instanceType":"r6g.large.search","instanceCount":2,"dedicatedMasterEnabled":true,"dedicatedMasterType":"c6g.large.search","dedicatedMasterCount":3},
			"ebsOptions":{"ebsEnabled":true,"volumeType":"gp3","volumeSize":100,"iops":4000,"throughput":250}}},
		{"urn":"urn:pulumi:s::p::aws:elasticsearch/domain:Domain::legacy","type":"aws:elasticsearch/domain:Domain","custom":true,"inputs":{
			"clusterConfig":{"instanceType":"r6g.large.search","instanceCount":1}}},
		{"urn":"urn:pulumi:s::p::aws:elasticsearch/domain:Domain::v","type":"aws:elasticsearch/domain:Domain","custom":true,"inputs":{
			"elasticsearchVersion":"7.10","clusterConfig":{"instanceType":"r6g.large.search","instanceCount":1}}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for format, rs := range map[string][]model.Resource{"terraform": tf.Resources, "cloudformation": cfn.Resources, "pulumi": pl.Resources} {
		got := map[string]model.Resource{}
		for _, r := range rs {
			if r.Type == "opensearch_domain" {
				got[r.Name] = r
			}
		}
		var d, legacy, v model.Resource
		for name, r := range got {
			switch name {
			case "d", "D":
				d = r
			case "legacy", "Legacy":
				legacy = r
			case "v", "V":
				v = r
			}
		}
		if d.OpenSearchEngineVersion != "OpenSearch_2.5" || d.OpenSearchThroughput != 250 || d.OpenSearchIOPS != 4000 {
			t.Errorf("%s: domain version=%q throughput=%d iops=%d", format, d.OpenSearchEngineVersion, d.OpenSearchThroughput, d.OpenSearchIOPS)
		}
		if len(d.Children) != 1 || d.Children[0].OpenSearchEngineVersion != "OpenSearch_2.5" {
			t.Errorf("%s: master child must carry the version, children = %+v", format, d.Children)
		}
		if legacy.OpenSearchEngineVersion != "Elasticsearch_1.5" {
			t.Errorf("%s: legacy domain without a version = %q, want AWS's default Elasticsearch_1.5", format, legacy.OpenSearchEngineVersion)
		}
		if v.OpenSearchEngineVersion != "Elasticsearch_7.10" {
			t.Errorf("%s: legacy 7.10 = %q", format, v.OpenSearchEngineVersion)
		}
	}
}

func TestLegacyElasticsearchVersion(t *testing.T) {
	for _, c := range []struct {
		in      string
		present bool
		want    string
	}{
		{"", false, "Elasticsearch_1.5"},
		{"", true, ""}, // present but unresolved: never assumed
		{"6.8", true, "Elasticsearch_6.8"},
		{"Elasticsearch_7.10", true, "Elasticsearch_7.10"},
		{"OpenSearch_1.3", true, "OpenSearch_1.3"},
	} {
		if got := legacyElasticsearchVersion(c.in, c.present); got != c.want {
			t.Errorf("legacyElasticsearchVersion(%q, %v) = %q, want %q", c.in, c.present, got, c.want)
		}
	}
}
