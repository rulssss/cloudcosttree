package parser

import (
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// TestLoadCloudFormationAndPulumiReadFSxStorageCapacity covers a new round-20
// finding: AWS::FSx::FileSystem/aws:fsx/*FileSystem never read
// StorageCapacity/storageCapacity at all -- only FileSystemType/resource
// kind -- so a real CFN/Pulumi-declared FSx file system always fell back to
// the flat assumed-minimum-capacity rate (pkg/cost's fetchFallbackResourceHourly)
// regardless of the real declared size. Terraform's aws_fsx_*_file_system
// already read this correctly via storage_capacity into SizeGB.
func TestLoadCloudFormationAndPulumiReadFSxStorageCapacity(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "WinFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "WINDOWS", "StorageCapacity": 500}},
    "LustreFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "LUSTRE", "StorageCapacity": 1200}}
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
	if got := cfnByName["WinFS"]; got.Type != "fsx_windows_file_system" || got.SizeGB != 500 {
		t.Errorf("CFN WinFS: Type=%q SizeGB=%d, want fsx_windows_file_system/500", got.Type, got.SizeGB)
	}
	if got := cfnByName["LustreFS"]; got.Type != "fsx_lustre_file_system" || got.SizeGB != 1200 {
		t.Errorf("CFN LustreFS: Type=%q SizeGB=%d, want fsx_lustre_file_system/1200", got.Type, got.SizeGB)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:fsx/windowsFileSystem:WindowsFileSystem::winfs", "type": "aws:fsx/windowsFileSystem:WindowsFileSystem", "custom": true, "inputs": {"storageCapacity": 500}},
      {"urn": "urn:pulumi:stack::proj::aws:fsx/ontapFileSystem:OntapFileSystem::ontapfs", "type": "aws:fsx/ontapFileSystem:OntapFileSystem", "custom": true, "inputs": {"storageCapacity": 2048}}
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
	if got := pulumiByName["winfs"]; got.Type != "fsx_windows_file_system" || got.SizeGB != 500 {
		t.Errorf("Pulumi winfs: Type=%q SizeGB=%d, want fsx_windows_file_system/500", got.Type, got.SizeGB)
	}
	if got := pulumiByName["ontapfs"]; got.Type != "fsx_ontap_file_system" || got.SizeGB != 2048 {
		t.Errorf("Pulumi ontapfs: Type=%q SizeGB=%d, want fsx_ontap_file_system/2048", got.Type, got.SizeGB)
	}
}

// TestLoadPulumiReadsRoute53ResolverEndpointIPCount covers a new round-20
// finding: aws:route53/resolverEndpoint:ResolverEndpoint never read
// ipAddresses at all, so a real Pulumi-declared resolver endpoint always
// fell back to resourceCount's default-1 multiplier regardless of how many
// IPs/ENIs were really declared (typically 2+, one per AZ). Terraform and
// CloudFormation already read this correctly (ip_address/IpAddresses).
func TestLoadPulumiReadsRoute53ResolverEndpointIPCount(t *testing.T) {
	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:route53/resolverEndpoint:ResolverEndpoint::endpoint", "type": "aws:route53/resolverEndpoint:ResolverEndpoint", "custom": true, "inputs": {"direction": "INBOUND", "ipAddresses": [{"subnetId": "subnet-1"}, {"subnetId": "subnet-2"}, {"subnetId": "subnet-3"}]}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var endpoint model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "endpoint" {
			endpoint = r
		}
	}
	if endpoint.Type != "route53_resolver_endpoint" || endpoint.Count != 3 {
		t.Errorf("Pulumi endpoint: Type=%q Count=%d, want route53_resolver_endpoint/3", endpoint.Type, endpoint.Count)
	}
}

// TestACMPCAUsageModeShortLivedCertificate covers a new round-20 finding:
// aws_acmpca_certificate_authority/AWS::ACMPCA::CertificateAuthority/
// aws:acmpca/certificateAuthority:CertificateAuthority's real declared
// usage_mode/UsageMode/usageMode was never read at all -- every CA
// unconditionally dispatched to "acm_pca_general_purpose" ($400/mo)
// regardless of the real declared mode, so a real
// usage_mode="SHORT_LIVED_CERTIFICATE" CA (a documented mode for short-lived
// mTLS/service-mesh cert issuance, real rate $50/mo) was overcharged 8x.
func TestACMPCAUsageModeShortLivedCertificate(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_acmpca_certificate_authority.short_lived",
						"type": "aws_acmpca_certificate_authority",
						"name": "short_lived",
						"values": {"usage_mode": "SHORT_LIVED_CERTIFICATE", "type": "ROOT"}
					},
					{
						"address": "aws_acmpca_certificate_authority.general",
						"type": "aws_acmpca_certificate_authority",
						"name": "general",
						"values": {"type": "ROOT"}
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
	if got := byName["short_lived"].Type; got != "acm_pca_short_lived_certificate" {
		t.Errorf("short_lived: Type = %q, want acm_pca_short_lived_certificate", got)
	}
	if got := byName["general"].Type; got != "acm_pca_general_purpose" {
		t.Errorf("general: Type = %q, want acm_pca_general_purpose (unset usage_mode defaults to General Purpose)", got)
	}

	const cfnSample = `{
  "Resources": {
    "ShortLived": {"Type": "AWS::ACMPCA::CertificateAuthority", "Properties": {"Type": "ROOT", "UsageMode": "SHORT_LIVED_CERTIFICATE", "KeyAlgorithm": "RSA_2048", "SigningAlgorithm": "SHA256WITHRSA", "Subject": {"CommonName": "x"}}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnCA model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "ShortLived" {
			cfnCA = r
		}
	}
	if cfnCA.Type != "acm_pca_short_lived_certificate" {
		t.Errorf("CFN ShortLived: Type = %q, want acm_pca_short_lived_certificate", cfnCA.Type)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:acmpca/certificateAuthority:CertificateAuthority::shortlived", "type": "aws:acmpca/certificateAuthority:CertificateAuthority", "custom": true, "inputs": {"usageMode": "SHORT_LIVED_CERTIFICATE"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiCA model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "shortlived" {
			pulumiCA = r
		}
	}
	if pulumiCA.Type != "acm_pca_short_lived_certificate" {
		t.Errorf("Pulumi shortlived: Type = %q, want acm_pca_short_lived_certificate", pulumiCA.Type)
	}
}

// TestFSxDeploymentTypeMultiAZ covers a new round-20 finding:
// aws_fsx_windows_file_system/aws_fsx_openzfs_file_system/
// aws_fsx_ontap_file_system's real declared deployment_type was never read
// in any of the 3 formats, so a real Multi-AZ-declared file system silently
// priced at the cheaper Single-AZ storage rate (confirmed against the real
// bulk offer file: Windows ~1.77x, OpenZFS/ONTAP exactly 2x). FSx for
// Lustre has no Multi-AZ deployment type in the real AWS API, so it's
// excluded here.
func TestFSxDeploymentTypeMultiAZ(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_fsx_windows_file_system.multiaz",
						"type": "aws_fsx_windows_file_system",
						"name": "multiaz",
						"values": {"storage_capacity": 500, "deployment_type": "MULTI_AZ_1"}
					},
					{
						"address": "aws_fsx_openzfs_file_system.singleaz",
						"type": "aws_fsx_openzfs_file_system",
						"name": "singleaz",
						"values": {"storage_capacity": 100, "deployment_type": "SINGLE_AZ_1"}
					},
					{
						"address": "aws_fsx_ontap_file_system.multiaz",
						"type": "aws_fsx_ontap_file_system",
						"name": "multiaz_ontap",
						"values": {"storage_capacity": 1024, "deployment_type": "MULTI_AZ_2"}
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
	if got := byName["multiaz"]; !got.MultiAZ {
		t.Errorf("multiaz (Windows): MultiAZ = %v, want true (MULTI_AZ_1)", got.MultiAZ)
	}
	if got := byName["singleaz"]; got.MultiAZ {
		t.Errorf("singleaz (OpenZFS): MultiAZ = %v, want false (SINGLE_AZ_1)", got.MultiAZ)
	}
	if got := byName["multiaz_ontap"]; !got.MultiAZ {
		t.Errorf("multiaz_ontap (ONTAP): MultiAZ = %v, want true (MULTI_AZ_2)", got.MultiAZ)
	}

	const cfnSample = `{
  "Resources": {
    "WinFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "WINDOWS", "StorageCapacity": 500, "WindowsConfiguration": {"DeploymentType": "MULTI_AZ_1", "ThroughputCapacity": 8}}},
    "OpenZFS": {"Type": "AWS::FSx::FileSystem", "Properties": {"FileSystemType": "OPENZFS", "StorageCapacity": 100, "OpenZFSConfiguration": {"DeploymentType": "SINGLE_AZ_1"}}}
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
	if got := cfnByName["WinFS"]; !got.MultiAZ {
		t.Errorf("CFN WinFS: MultiAZ = %v, want true (nested WindowsConfiguration.DeploymentType)", got.MultiAZ)
	}
	if got := cfnByName["OpenZFS"]; got.MultiAZ {
		t.Errorf("CFN OpenZFS: MultiAZ = %v, want false (nested OpenZFSConfiguration.DeploymentType)", got.MultiAZ)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:fsx/windowsFileSystem:WindowsFileSystem::winfs", "type": "aws:fsx/windowsFileSystem:WindowsFileSystem", "custom": true, "inputs": {"storageCapacity": 500, "deploymentType": "MULTI_AZ_1"}},
      {"urn": "urn:pulumi:stack::proj::aws:fsx/ontapFileSystem:OntapFileSystem::ontapfs", "type": "aws:fsx/ontapFileSystem:OntapFileSystem", "custom": true, "inputs": {"storageCapacity": 1024, "deploymentType": "SINGLE_AZ_1"}}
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
	if got := pulumiByName["winfs"]; !got.MultiAZ {
		t.Errorf("Pulumi winfs: MultiAZ = %v, want true (flat deploymentType)", got.MultiAZ)
	}
	if got := pulumiByName["ontapfs"]; got.MultiAZ {
		t.Errorf("Pulumi ontapfs: MultiAZ = %v, want false (flat deploymentType)", got.MultiAZ)
	}
}

// TestTimestreamInfluxDBDeploymentTypeMultiAZ covers a new round-20 finding:
// aws_timestreaminfluxdb_db_instance's real declared deployment_type was never
// read in any of the 3 formats, so a real Multi-AZ-declared instance
// silently priced at the cheaper Single-AZ rate (confirmed against the real
// bulk offer file: exactly 2x for every instance type).
func TestTimestreamInfluxDBDeploymentTypeMultiAZ(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_timestreaminfluxdb_db_instance.multiaz",
						"type": "aws_timestreaminfluxdb_db_instance",
						"name": "multiaz",
						"values": {"db_instance_type": "db.influx.large", "deployment_type": "WITH_MULTIAZ_STANDBY"}
					},
					{
						"address": "aws_timestreaminfluxdb_db_instance.singleaz",
						"type": "aws_timestreaminfluxdb_db_instance",
						"name": "singleaz",
						"values": {"db_instance_type": "db.influx.large"}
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
	if got := byName["multiaz"]; !got.MultiAZ {
		t.Errorf("multiaz: MultiAZ = %v, want true (WITH_MULTIAZ_STANDBY)", got.MultiAZ)
	}
	if got := byName["singleaz"]; got.MultiAZ {
		t.Errorf("singleaz: MultiAZ = %v, want false (undeclared defaults to SINGLE_AZ)", got.MultiAZ)
	}

	const cfnSample = `{
  "Resources": {
    "MultiAZ": {"Type": "AWS::Timestream::InfluxDBInstance", "Properties": {"DbInstanceType": "db.influx.large", "DeploymentType": "WITH_MULTIAZ_STANDBY"}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	var cfnInstance model.Resource
	for _, r := range cfnInfra.Resources {
		if r.Name == "MultiAZ" {
			cfnInstance = r
		}
	}
	if !cfnInstance.MultiAZ {
		t.Errorf("CFN MultiAZ: MultiAZ = %v, want true", cfnInstance.MultiAZ)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:timestreaminfluxdb/dbInstance:DbInstance::multiaz", "type": "aws:timestreaminfluxdb/dbInstance:DbInstance", "custom": true, "inputs": {"dbInstanceType": "db.influx.large", "deploymentType": "WITH_MULTIAZ_STANDBY"}}
    ]
  }
}`
	pulumiInfra, err := loadPulumiBytes([]byte(pulumiSample))
	if err != nil {
		t.Fatalf("loadPulumiBytes: %v", err)
	}
	var pulumiInstance model.Resource
	for _, r := range pulumiInfra.Resources {
		if r.Name == "multiaz" {
			pulumiInstance = r
		}
	}
	if !pulumiInstance.MultiAZ {
		t.Errorf("Pulumi multiaz: MultiAZ = %v, want true", pulumiInstance.MultiAZ)
	}
}

// TestLoadCloudFormationCrossReferencesServerlessV2MinCapacity covers a
// round-21 finding: AWS::RDS::DBCluster's ServerlessV2ScalingConfiguration.
// MinCapacity and AWS::Neptune::DBCluster's differently-named
// ServerlessScalingConfiguration.MinCapacity (no "V2" -- confirmed against
// the live CloudFormation registry resource schemas, unlike Terraform's
// identical serverlessv2_scaling_configuration block for both) were never
// cross-referenced into their db.serverless AWS::RDS::DBInstance/
// AWS::Neptune::DBInstance children at all, so a real CFN-declared
// Serverless v2/Neptune Serverless cluster with a MinCapacity above the
// assumed 0.5 ACU/NCU floor silently underpriced every instance in it.
// Terraform and Pulumi already resolved this via the equivalent
// cluster_identifier/clusterIdentifier join.
func TestLoadCloudFormationCrossReferencesServerlessV2MinCapacity(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "AuroraCluster": {"Type": "AWS::RDS::DBCluster", "Properties": {"Engine": "aurora-postgresql", "ServerlessV2ScalingConfiguration": {"MinCapacity": 2, "MaxCapacity": 8}}},
    "AuroraInstance": {"Type": "AWS::RDS::DBInstance", "Properties": {"Engine": "aurora-postgresql", "DBInstanceClass": "db.serverless", "DBClusterIdentifier": {"Ref": "AuroraCluster"}}},
    "PlainInstance": {"Type": "AWS::RDS::DBInstance", "Properties": {"Engine": "aurora-postgresql", "DBInstanceClass": "db.r6g.large", "DBClusterIdentifier": {"Ref": "AuroraCluster"}}},
    "NeptuneCluster": {"Type": "AWS::Neptune::DBCluster", "Properties": {"ServerlessScalingConfiguration": {"MinCapacity": 4, "MaxCapacity": 16}}},
    "NeptuneInstance": {"Type": "AWS::Neptune::DBInstance", "Properties": {"DBInstanceClass": "db.serverless", "DBClusterIdentifier": {"Ref": "NeptuneCluster"}}}
  }
}`
	cfnInfra, err := loadCloudFormationBytes([]byte(cfnSample), nil)
	if err != nil {
		t.Fatalf("loadCloudFormationBytes: %v", err)
	}
	byName := map[string]model.Resource{}
	for _, r := range cfnInfra.Resources {
		byName[r.Name] = r
	}
	if got := byName["AuroraInstance"].MinCapacity; got != 2 {
		t.Errorf("AuroraInstance: MinCapacity = %v, want 2 (resolved via ServerlessV2ScalingConfiguration.MinCapacity)", got)
	}
	if got := byName["PlainInstance"].MinCapacity; got != 0 {
		t.Errorf("PlainInstance: MinCapacity = %v, want 0 (not db.serverless, must not resolve)", got)
	}
	if got := byName["NeptuneInstance"].MinCapacity; got != 4 {
		t.Errorf("NeptuneInstance: MinCapacity = %v, want 4 (resolved via ServerlessScalingConfiguration.MinCapacity, no V2)", got)
	}
}

// TestTerraformLBGatewayType covers a round-22 finding: aws_lb's
// load_balancer_type only ever checked for "network" (NLB); a real
// "gateway" value (Gateway Load Balancer, a genuinely separate, distinctly
// priced SKU) silently fell through to the "alb" default. CloudFormation
// and Pulumi already handled all 3 values correctly.
func TestTerraformLBGatewayType(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_lb.gwlb",
						"type": "aws_lb",
						"name": "gwlb",
						"values": {"load_balancer_type": "gateway"}
					},
					{
						"address": "aws_lb.nlb",
						"type": "aws_lb",
						"name": "nlb",
						"values": {"load_balancer_type": "network"}
					},
					{
						"address": "aws_lb.alb",
						"type": "aws_lb",
						"name": "alb",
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
	if got := byName["gwlb"].Type; got != "gwlb" {
		t.Errorf("gwlb: Type = %q, want gwlb", got)
	}
	if got := byName["nlb"].Type; got != "nlb" {
		t.Errorf("nlb: Type = %q, want nlb (unaffected by this fix)", got)
	}
	if got := byName["alb"].Type; got != "alb" {
		t.Errorf("alb: Type = %q, want alb (undeclared default, unaffected)", got)
	}
}

// TestTransitGatewayConnectPeeringCFNPulumiDispatch covers a round-22
// finding: AWS::EC2::TransitGatewayConnect/TransitGatewayPeeringAttachment
// and their Pulumi equivalents had no dispatch case at all in either
// format, so a real CFN/Pulumi-declared TGW Connect/Peering attachment fell
// through to the generic type normalizer and was silently priced $0.
// Terraform already dispatched both correctly.
func TestTransitGatewayConnectPeeringCFNPulumiDispatch(t *testing.T) {
	const cfnSample = `{
  "Resources": {
    "Connect": {"Type": "AWS::EC2::TransitGatewayConnect", "Properties": {"TransportTransitGatewayAttachmentId": "tgw-attach-1"}},
    "Peering": {"Type": "AWS::EC2::TransitGatewayPeeringAttachment", "Properties": {"TransitGatewayId": "tgw-1", "PeerTransitGatewayId": "tgw-2", "PeerAccountId": "123456789012", "PeerRegion": "us-west-2"}}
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
	if got := cfnByName["Connect"].Type; got != "transit_gateway_connect" {
		t.Errorf("CFN Connect: Type = %q, want transit_gateway_connect", got)
	}
	if got := cfnByName["Peering"].Type; got != "transit_gateway_peering" {
		t.Errorf("CFN Peering: Type = %q, want transit_gateway_peering", got)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2transitgateway/connect:Connect::connect", "type": "aws:ec2transitgateway/connect:Connect", "custom": true, "inputs": {"transportAttachmentId": "tgw-attach-1"}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2transitgateway/peeringAttachment:PeeringAttachment::peering", "type": "aws:ec2transitgateway/peeringAttachment:PeeringAttachment", "custom": true, "inputs": {"transitGatewayId": "tgw-1", "peerTransitGatewayId": "tgw-2"}}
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
	if got := pulumiByName["connect"].Type; got != "transit_gateway_connect" {
		t.Errorf("Pulumi connect: Type = %q, want transit_gateway_connect", got)
	}
	if got := pulumiByName["peering"].Type; got != "transit_gateway_peering" {
		t.Errorf("Pulumi peering: Type = %q, want transit_gateway_peering", got)
	}
}

// TestVPNConnectionTransitGatewayAttachment covers a round-22 finding:
// aws_vpn_connection's real declared transit_gateway_id (set instead of the
// default vpn_gateway_id) attaches the VPN to a Transit Gateway, which
// bills its own real, separate flat per-hour attachment fee -- never read
// in any of the 3 formats, so this real surcharge was silently missing.
// Modeled as a "transit_gateway" Children entry, reusing the exact same
// rate this catalog already fetches for the VPC-attachment case.
func TestVPNConnectionTransitGatewayAttachment(t *testing.T) {
	data := []byte(`{
		"planned_values": {
			"root_module": {
				"resources": [
					{
						"address": "aws_vpc.main",
						"type": "aws_vpc",
						"name": "main",
						"values": {"cidr_block": "10.0.0.0/16"}
					},
					{
						"address": "aws_vpn_connection.tgw_attached",
						"type": "aws_vpn_connection",
						"name": "tgw_attached",
						"values": {"transit_gateway_id": "tgw-0123456789abcdef0"}
					},
					{
						"address": "aws_vpn_connection.vgw_attached",
						"type": "aws_vpn_connection",
						"name": "vgw_attached",
						"values": {"vpn_gateway_id": "vgw-1"}
					}
				]
			}
		}
	}`)
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("buildTerraformInfrastructure: %v", err)
	}
	// The two vpn_connections nest under aws_vpc.main (both are VPC-scoped
	// "furniture" with no other dependency-resolved parent -- see
	// vpcScopedFurnitureTypes), so look them up recursively rather than
	// assuming they're top-level.
	byName := map[string]model.Resource{}
	var indexResources func([]model.Resource)
	indexResources = func(rs []model.Resource) {
		for _, r := range rs {
			byName[r.Name] = r
			indexResources(r.Children)
		}
	}
	indexResources(infra.Resources)
	tgwAttached := byName["tgw_attached"]
	if len(tgwAttached.Children) != 1 || tgwAttached.Children[0].Type != "transit_gateway" {
		t.Errorf("tgw_attached: Children = %+v, want 1 child of type transit_gateway", tgwAttached.Children)
	}
	if got := byName["vgw_attached"].Children; len(got) != 0 {
		t.Errorf("vgw_attached: Children = %+v, want none (VPN Gateway-attached, not Transit Gateway)", got)
	}

	const cfnSample = `{
  "Resources": {
    "TGWAttached": {"Type": "AWS::EC2::VPNConnection", "Properties": {"Type": "ipsec.1", "CustomerGatewayId": "cgw-1", "TransitGatewayId": {"Ref": "TGW"}, "StaticRoutesOnly": true}},
    "VGWAttached": {"Type": "AWS::EC2::VPNConnection", "Properties": {"Type": "ipsec.1", "CustomerGatewayId": "cgw-1", "VpnGatewayId": "vgw-1", "StaticRoutesOnly": true}}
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
	if got := cfnByName["TGWAttached"].Children; len(got) != 1 || got[0].Type != "transit_gateway" {
		t.Errorf("CFN TGWAttached: Children = %+v, want 1 child of type transit_gateway", got)
	}
	if got := cfnByName["VGWAttached"].Children; len(got) != 0 {
		t.Errorf("CFN VGWAttached: Children = %+v, want none", got)
	}

	const pulumiSample = `{
  "deployment": {
    "resources": [
      {"urn": "urn:pulumi:stack::proj::aws:ec2/vpnConnection:VpnConnection::tgwattached", "type": "aws:ec2/vpnConnection:VpnConnection", "custom": true, "inputs": {"transitGatewayId": "tgw-0123456789abcdef0"}},
      {"urn": "urn:pulumi:stack::proj::aws:ec2/vpnConnection:VpnConnection::vgwattached", "type": "aws:ec2/vpnConnection:VpnConnection", "custom": true, "inputs": {"vpnGatewayId": "vgw-1"}}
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
	if got := pulumiByName["tgwattached"].Children; len(got) != 1 || got[0].Type != "transit_gateway" {
		t.Errorf("Pulumi tgwattached: Children = %+v, want 1 child of type transit_gateway", got)
	}
	if got := pulumiByName["vgwattached"].Children; len(got) != 0 {
		t.Errorf("Pulumi vgwattached: Children = %+v, want none", got)
	}
}
