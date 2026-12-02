package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestBuildTerraformInfrastructureReadsDirectoryServiceAttributes covers
// round 17's Directory Service gap: aws_directory_service_directory's real
// declared type/size/edition were never captured at all, so every directory
// silently priced at one flat "Microsoft AD"/"Standard" benchmark rate
// regardless of what was actually declared.
func TestBuildTerraformInfrastructureReadsDirectoryServiceAttributes(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_directory_service_directory.simple",
						"type": "aws_directory_service_directory",
						"name": "simple",
						"values": {"type": "SimpleAD", "size": "Small"}
					},
					{
						"address": "aws_directory_service_directory.msad",
						"type": "aws_directory_service_directory",
						"name": "msad",
						"values": {"type": "MicrosoftAD", "edition": "Standard"}
					},
					{
						"address": "aws_directory_service_directory.default",
						"type": "aws_directory_service_directory",
						"name": "default",
						"values": {}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	simple := byName["simple"]
	if simple.DirectoryServiceType != "SimpleAD" || simple.DirectoryServiceSize != "Small" {
		t.Errorf("simple: type=%q size=%q, want SimpleAD/Small", simple.DirectoryServiceType, simple.DirectoryServiceSize)
	}
	msad := byName["msad"]
	if msad.DirectoryServiceType != "MicrosoftAD" || msad.DirectoryServiceEdition != "Standard" {
		t.Errorf("msad: type=%q edition=%q, want MicrosoftAD/Standard", msad.DirectoryServiceType, msad.DirectoryServiceEdition)
	}
	// No explicit type/size/edition declared -- must not be silently guessed
	// at parse time (empty is the honest signal; HourlyRate applies
	// Terraform's own real documented defaults, see pkg/cost's round17 test).
	def := byName["default"]
	if def.DirectoryServiceType != "" || def.DirectoryServiceSize != "" || def.DirectoryServiceEdition != "" {
		t.Errorf("default: got type=%q size=%q edition=%q, want all empty", def.DirectoryServiceType, def.DirectoryServiceSize, def.DirectoryServiceEdition)
	}
}

// TestBuildTerraformInfrastructureReadsMQBrokerEngineAndDeploymentMode
// covers round 17's MQ Broker gap: aws_mq_broker's real declared
// engine_type/deployment_mode were never captured, so pricing picked
// "whichever matching product for a given instance type was seen first"
// during catalog generation -- an arbitrary choice between up to 4 real,
// separately-priced combinations.
func TestBuildTerraformInfrastructureReadsMQBrokerEngineAndDeploymentMode(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_mq_broker.active_standby",
						"type": "aws_mq_broker",
						"name": "active_standby",
						"values": {"host_instance_type": "mq.m5.large", "engine_type": "ActiveMQ", "deployment_mode": "ACTIVE_STANDBY_MULTI_AZ"}
					},
					{
						"address": "aws_mq_broker.rabbit_cluster",
						"type": "aws_mq_broker",
						"name": "rabbit_cluster",
						"values": {"host_instance_type": "mq.m5.large", "engine_type": "RabbitMQ", "deployment_mode": "CLUSTER_MULTI_AZ"}
					},
					{
						"address": "aws_mq_broker.single",
						"type": "aws_mq_broker",
						"name": "single",
						"values": {"host_instance_type": "mq.t3.micro", "engine_type": "ActiveMQ"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range infra.Resources {
		byName[r.Name] = r
	}

	activeStandby := byName["active_standby"]
	if activeStandby.MQEngineType != "ActiveMQ" || !activeStandby.MultiAZ {
		t.Errorf("active_standby: engine=%q multiAZ=%v, want ActiveMQ/true", activeStandby.MQEngineType, activeStandby.MultiAZ)
	}
	rabbitCluster := byName["rabbit_cluster"]
	if rabbitCluster.MQEngineType != "RabbitMQ" || !rabbitCluster.MultiAZ {
		t.Errorf("rabbit_cluster: engine=%q multiAZ=%v, want RabbitMQ/true", rabbitCluster.MQEngineType, rabbitCluster.MultiAZ)
	}
	single := byName["single"]
	if single.MQEngineType != "ActiveMQ" || single.MultiAZ {
		t.Errorf("single: engine=%q multiAZ=%v, want ActiveMQ/false (no deployment_mode declared -- must not default to Multi-AZ)", single.MQEngineType, single.MultiAZ)
	}
}

// TestLoadCloudFormationAndPulumiReadDirectoryServiceAndMQBroker covers
// round 17's Directory Service + MQ Broker gaps for CloudFormation and
// Pulumi input.
func TestLoadCloudFormationAndPulumiReadDirectoryServiceAndMQBroker(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "MsAD": {"Type": "AWS::DirectoryService::MicrosoftAD", "Properties": {"Name": "corp.example.com", "Password": "x", "Edition": "Standard", "VpcSettings": {"VpcId": "vpc-1", "SubnetIds": ["subnet-1", "subnet-2"]}}},
    "SimpleAD": {"Type": "AWS::DirectoryService::SimpleAD", "Properties": {"Name": "corp2.example.com", "Size": "Small", "VpcSettings": {"VpcId": "vpc-1", "SubnetIds": ["subnet-1", "subnet-2"]}}},
    "Broker": {"Type": "AWS::AmazonMQ::Broker", "Properties": {"HostInstanceType": "mq.m5.large", "EngineType": "RABBITMQ", "DeploymentMode": "CLUSTER_MULTI_AZ"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	cfnByName := map[string]model.Resource{}
	for _, r := range cfnInfra.Resources {
		cfnByName[r.Name] = r
	}
	msad := cfnByName["MsAD"]
	if msad.DirectoryServiceType != "MicrosoftAD" || msad.DirectoryServiceEdition != "Standard" {
		t.Errorf("CFN MsAD: type=%q edition=%q, want MicrosoftAD/Standard", msad.DirectoryServiceType, msad.DirectoryServiceEdition)
	}
	simple := cfnByName["SimpleAD"]
	if simple.DirectoryServiceType != "SimpleAD" || simple.DirectoryServiceSize != "Small" {
		t.Errorf("CFN SimpleAD: type=%q size=%q, want SimpleAD/Small", simple.DirectoryServiceType, simple.DirectoryServiceSize)
	}
	broker := cfnByName["Broker"]
	if broker.MQEngineType != "RABBITMQ" || !broker.MultiAZ {
		t.Errorf("CFN Broker: engine=%q multiAZ=%v, want RABBITMQ/true", broker.MQEngineType, broker.MultiAZ)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:directoryservice/directory:Directory::msad", "type": "aws:directoryservice/directory:Directory", "custom": true, "inputs": {"type": "MicrosoftAD", "edition": "Enterprise"}},
      {"urn": "urn:pulumi:stack::proj::aws:mq/broker:Broker::broker", "type": "aws:mq/broker:Broker", "custom": true, "inputs": {"hostInstanceType": "mq.m5.large", "engineType": "ActiveMQ", "deploymentMode": "ACTIVE_STANDBY_MULTI_AZ"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	pulumiByName := map[string]model.Resource{}
	for _, r := range pulumiInfra.Resources {
		pulumiByName[r.Name] = r
	}
	pMsad := pulumiByName["msad"]
	if pMsad.DirectoryServiceType != "MicrosoftAD" || pMsad.DirectoryServiceEdition != "Enterprise" {
		t.Errorf("Pulumi msad: type=%q edition=%q, want MicrosoftAD/Enterprise", pMsad.DirectoryServiceType, pMsad.DirectoryServiceEdition)
	}
	pBroker := pulumiByName["broker"]
	if pBroker.MQEngineType != "ActiveMQ" || !pBroker.MultiAZ {
		t.Errorf("Pulumi broker: engine=%q multiAZ=%v, want ActiveMQ/true", pBroker.MQEngineType, pBroker.MultiAZ)
	}
}

// TestBuildTerraformInfrastructureCrossReferencesClusterStorageType covers
// round 17's DocDB/Neptune storage_type gap: docdb_cluster_instance/
// neptune_cluster_instance have no storage_type concept of their own --
// their owning cluster's real declared storage_type is cross-referenced by
// cluster_identifier, the same join buildClusterServerlessACUIndex already
// uses for Serverless v2 MinCapacity.
func TestBuildTerraformInfrastructureCrossReferencesClusterStorageType(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_docdb_cluster.docdb",
						"type": "aws_docdb_cluster",
						"name": "docdb",
						"values": {"cluster_identifier": "my-docdb", "storage_type": "iopt1"}
					},
					{
						"address": "aws_docdb_cluster_instance.docdb_instance",
						"type": "aws_docdb_cluster_instance",
						"name": "docdb_instance",
						"values": {"instance_class": "db.r5.large", "cluster_identifier": "my-docdb"}
					},
					{
						"address": "aws_neptune_cluster.neptune",
						"type": "aws_neptune_cluster",
						"name": "neptune",
						"values": {"cluster_identifier": "my-neptune"}
					},
					{
						"address": "aws_neptune_cluster_instance.neptune_instance",
						"type": "aws_neptune_cluster_instance",
						"name": "neptune_instance",
						"values": {"instance_class": "db.r5.large", "cluster_identifier": "my-neptune"}
					}
				]
			}
		}
	}`)

	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	// docdb_cluster_instance/neptune_cluster_instance nest under their own
	// cluster in the tree (see buildClusterInstanceParentIndex), so a
	// resource-type assertion needs to search the whole tree, not just the
	// top-level slice.
	byName := map[string]model.Resource{}
	for _, r := range flattenResources(infra.Resources) {
		byName[r.Name] = r
	}

	docdbInstance := byName["docdb_instance"]
	if docdbInstance.ClusterStorageType != "iopt1" {
		t.Errorf("docdb_cluster_instance: ClusterStorageType = %q, want iopt1 (cross-referenced from aws_docdb_cluster.docdb)", docdbInstance.ClusterStorageType)
	}
	// Neptune's cluster declares no storage_type at all -- must stay empty
	// (Terraform's own real default, resolved at HourlyRate time), not
	// guessed at parse time.
	neptuneInstance := byName["neptune_instance"]
	if neptuneInstance.ClusterStorageType != "" {
		t.Errorf("neptune_cluster_instance: ClusterStorageType = %q, want empty (cluster declared no storage_type)", neptuneInstance.ClusterStorageType)
	}
}

// TestLoadCloudFormationAndPulumiCrossReferenceClusterStorageType covers
// round 17's DocDB/Neptune storage_type gap for CloudFormation and Pulumi
// input. CloudFormation's AWS::Neptune::DBCluster has no StorageType
// property at all (confirmed against the live CloudFormation registry
// resource schema) -- only DocDB is exercised on the CFN side.
func TestLoadCloudFormationAndPulumiCrossReferenceClusterStorageType(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Cluster": {"Type": "AWS::DocDB::DBCluster", "Properties": {"StorageType": "iopt1"}},
    "Instance": {"Type": "AWS::DocDB::DBInstance", "Properties": {"DBInstanceClass": "db.r5.large", "DBClusterIdentifier": {"Ref": "Cluster"}}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnInstance model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "Instance" {
			cfnInstance = r
		}
	}
	if cfnInstance.ClusterStorageType != "iopt1" {
		t.Errorf("CFN Instance: ClusterStorageType = %q, want iopt1", cfnInstance.ClusterStorageType)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:docdb/cluster:Cluster::cluster", "type": "aws:docdb/cluster:Cluster", "custom": true, "inputs": {"clusterIdentifier": "my-docdb", "storageType": "iopt1"}},
      {"urn": "urn:pulumi:stack::proj::aws:docdb/clusterInstance:ClusterInstance::instance", "type": "aws:docdb/clusterInstance:ClusterInstance", "custom": true, "inputs": {"instanceClass": "db.r5.large", "clusterIdentifier": "my-docdb"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiInstance model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "instance" {
			pulumiInstance = r
		}
	}
	if pulumiInstance.ClusterStorageType != "iopt1" {
		t.Errorf("Pulumi instance: ClusterStorageType = %q, want iopt1", pulumiInstance.ClusterStorageType)
	}
}
