package parser

import "testing"

func TestMSKStorageModeReadInAllFormats(t *testing.T) {
	tf, err := buildTerraformInfrastructure([]byte(`{"planned_values":{"root_module":{"resources":[
		{"address":"aws_msk_cluster.k","type":"aws_msk_cluster","name":"k","values":{"storage_mode":"TIERED","number_of_broker_nodes":3,
			"broker_node_group_info":[{"instance_type":"kafka.m5.large"}]}}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfn, err := loadCloudFormationBytes([]byte(`{"Resources":{"K":{"Type":"AWS::MSK::Cluster","Properties":{"StorageMode":"TIERED","NumberOfBrokerNodes":3,
		"BrokerNodeGroupInfo":{"InstanceType":"kafka.m5.large"}}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := loadPulumiBytes([]byte(`{"deployment":{"resources":[{"urn":"urn:pulumi:s::p::aws:msk/cluster:Cluster::k",
		"type":"aws:msk/cluster:Cluster","custom":true,"inputs":{"storageMode":"tiered","numberOfBrokerNodes":3,
		"brokerNodeGroupInfo":{"instanceType":"kafka.m5.large"}}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for format, mode := range map[string]string{
		"terraform":      tf.Resources[0].MSKStorageMode,
		"cloudformation": cfn.Resources[0].MSKStorageMode,
		"pulumi":         pl.Resources[0].MSKStorageMode,
	} {
		if mode != "TIERED" {
			t.Errorf("%s: storage mode = %q, want TIERED", format, mode)
		}
	}
}
