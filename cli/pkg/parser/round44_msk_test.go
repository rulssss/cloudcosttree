package parser

import "testing"

// Round 44: aws_msk_cluster reads
// broker_node_group_info.storage_info.ebs_storage_info.provisioned_throughput
// { enabled, volume_throughput } into MSKProvisionedThroughputMibps (0 when
// not enabled) across all three formats.
func TestRound44MSKProvisionedThroughputAcrossFormats(t *testing.T) {
	t.Run("terraform", func(t *testing.T) {
		data := []byte(`{"planned_values": {"root_module": {"resources": [
			{"address": "aws_msk_cluster.on", "type": "aws_msk_cluster", "name": "on",
				"values": {"number_of_broker_nodes": 3, "broker_node_group_info": [{"instance_type": "kafka.m5.4xlarge",
					"storage_info": [{"ebs_storage_info": [{"volume_size": 1000,
						"provisioned_throughput": [{"enabled": true, "volume_throughput": 500}]}]}]}]}},
			{"address": "aws_msk_cluster.off", "type": "aws_msk_cluster", "name": "off",
				"values": {"number_of_broker_nodes": 3, "broker_node_group_info": [{"instance_type": "kafka.m5.large",
					"storage_info": [{"ebs_storage_info": [{"volume_size": 500,
						"provisioned_throughput": [{"enabled": false, "volume_throughput": 250}]}]}]}]}}
		]}}}`)
		infra, err := buildTerraformInfrastructure(data)
		if err != nil {
			t.Fatalf("buildTerraformInfrastructure: %v", err)
		}
		by := map[string]int{}
		for _, r := range infra.Resources {
			by[r.Name] = r.MSKProvisionedThroughputMibps
		}
		if by["on"] != 500 {
			t.Errorf("on MSKProvisionedThroughputMibps = %d, want 500", by["on"])
		}
		if by["off"] != 0 {
			t.Errorf("off (enabled=false) MSKProvisionedThroughputMibps = %d, want 0", by["off"])
		}
	})

	t.Run("cloudformation", func(t *testing.T) {
		const cfn = `{"Resources": {"C": {"Type": "AWS::MSK::Cluster", "Properties": {
			"NumberOfBrokerNodes": 3,
			"BrokerNodeGroupInfo": {"InstanceType": "kafka.m5.4xlarge",
				"StorageInfo": {"EBSStorageInfo": {"VolumeSize": 1000,
					"ProvisionedThroughput": {"Enabled": true, "VolumeThroughput": 500}}}}
		}}}}`
		infra, err := loadCloudFormationBytes([]byte(cfn), nil)
		if err != nil {
			t.Fatalf("loadCloudFormationBytes: %v", err)
		}
		for _, r := range infra.Resources {
			if r.Name == "C" && r.MSKProvisionedThroughputMibps != 500 {
				t.Errorf("CFN MSKProvisionedThroughputMibps = %d, want 500", r.MSKProvisionedThroughputMibps)
			}
		}
	})

	t.Run("pulumi", func(t *testing.T) {
		const pul = `{"deployment": {"resources": [
			{"urn": "urn:pulumi:s::p::aws:msk/cluster:Cluster::c", "type": "aws:msk/cluster:Cluster", "custom": true,
				"inputs": {"numberOfBrokerNodes": 3, "brokerNodeGroupInfo": {"instanceType": "kafka.m5.4xlarge",
					"storageInfo": {"ebsStorageInfo": {"volumeSize": 1000,
						"provisionedThroughput": {"enabled": true, "volumeThroughput": 500}}}}}}
		]}}`
		infra, err := loadPulumiBytes([]byte(pul))
		if err != nil {
			t.Fatalf("loadPulumiBytes: %v", err)
		}
		for _, r := range infra.Resources {
			if r.Name == "c" && r.MSKProvisionedThroughputMibps != 500 {
				t.Errorf("Pulumi MSKProvisionedThroughputMibps = %d, want 500", r.MSKProvisionedThroughputMibps)
			}
		}
	})
}
