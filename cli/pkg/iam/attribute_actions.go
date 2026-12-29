package iam

import "sort"

// attributeRule adds actions to a type's Mappings entry only for a resource
// that declares one of the given attributes or blocks: calls the provider
// makes for that setting and no other, so a resource without it doesn't get
// the permission.
type attributeRule struct {
	// on is the lifecycle set the actions belong to (ActionCreate,
	// ActionUpdate or ActionDelete).
	on Action
	// when lists the attributes and blocks, normalized (see normAttrKey),
	// in Terraform's, CloudFormation's and Pulumi's spelling.
	when []string
	// exceptLiteral is a literal value of a when attribute that doesn't
	// need the actions. A plan spells out defaults (source_dest_check =
	// true), which would otherwise count as declared.
	exceptLiteral string
	// needsValue marks an update rule for setting the attribute, not for
	// removing it.
	needsValue bool
	// blueGreen marks the rule that follows RunsBlueGreen, not when. The
	// other update rules need the setting itself to change, when a plan says
	// what does.
	blueGreen bool
	actions   []string
}

// attributeActions holds each type's rules. Every action was read in the
// source of the Terraform AWS provider v6.75.0 (internal/service/ec2,
// rds, docdb, neptune), except iam:PassRole on launch, which AWS documents
// ("permission to launch an Amazon EC2 instance with an IAM role",
// docs.aws.amazon.com/AWSEC2/latest/UserGuide/permission-to-pass-iam-roles.html),
// and the actions AWS lists for a blue/green deployment
// (docs.aws.amazon.com/AmazonRDS/latest/UserGuide/blue-green-deployments-authorizing-access.html).
// The RDS calls that need iam:PassRole, removing a role included, are the
// ones AWS's Service Reference lists it for
// (servicereference.us-east-1.amazonaws.com/v1/rds/rds.json, Operations),
// and CloudFormation's own calls come from its resource schemas' handlers.
//
// arncodegen reads this file with -extra-mappings: keep its layout.
var attributeActions = map[string][]attributeRule{
	"aws_instance": {
		// Granting PassRole to every instance, on Resource "*", is the
		// privilege-escalation path privesc.go warns about.
		{on: ActionCreate, when: []string{"iaminstanceprofile", "launchtemplate"}, actions: []string{"iam:PassRole"}},
		{on: ActionUpdate, when: []string{"iaminstanceprofile"}, actions: []string{"ec2:DescribeIamInstanceProfileAssociations", "ec2:DisassociateIamInstanceProfile"}},
		{on: ActionUpdate, when: []string{"iaminstanceprofile"}, needsValue: true, actions: []string{"ec2:AssociateIamInstanceProfile", "ec2:ReplaceIamInstanceProfileAssociation", "iam:PassRole"}},
		// The provider sets these three right after RunInstances.
		{on: ActionCreate, when: []string{"monitoring"}, exceptLiteral: "false", actions: []string{"ec2:MonitorInstances"}},
		{on: ActionCreate, when: []string{"sourcedestcheck"}, exceptLiteral: "true", actions: []string{"ec2:ModifyInstanceAttribute"}},
		{on: ActionCreate, when: []string{"instanceinitiatedshutdownbehavior"}, actions: []string{"ec2:ModifyInstanceAttribute"}},
		{on: ActionUpdate, when: []string{"monitoring"}, actions: []string{"ec2:MonitorInstances", "ec2:UnmonitorInstances"}},
		{on: ActionUpdate, when: []string{"rootblockdevice"}, actions: []string{"ec2:ModifyVolume", "ec2:DescribeVolumesModifications"}},
		{on: ActionUpdate, when: []string{"metadataoptions"}, actions: []string{"ec2:ModifyInstanceMetadataOptions"}},
		{on: ActionUpdate, when: []string{"creditspecification"}, actions: []string{"ec2:ModifyInstanceCreditSpecification"}},
		{on: ActionUpdate, when: []string{"maintenanceoptions"}, actions: []string{"ec2:ModifyInstanceMaintenanceOptions"}},
		// CloudFormation also moves an instance between hosts in place; the
		// Terraform provider replaces it.
		{on: ActionUpdate, when: []string{"placementgroup", "placementgroupname", "placementgroupid", "placementpartitionnumber", "hostid", "tenancy", "affinity"}, actions: []string{"ec2:ModifyInstancePlacement"}},
		{on: ActionUpdate, when: []string{"capacityreservationspecification"}, actions: []string{"ec2:ModifyInstanceCapacityReservationAttributes"}},
		{on: ActionUpdate, when: []string{"privatednsnameoptions"}, actions: []string{"ec2:ModifyPrivateDnsNameOptions"}},
		{on: ActionUpdate, when: []string{"cpuoptions"}, actions: []string{"ec2:ModifyInstanceCpuOptions"}},
		// Security groups are changed on the primary network interface.
		{on: ActionUpdate, when: []string{"vpcsecuritygroupids", "securitygroupids", "enableprimaryipv6"}, actions: []string{"ec2:ModifyNetworkInterfaceAttribute"}},
		{on: ActionUpdate, when: []string{"secondaryprivateips"}, actions: []string{"ec2:AssignPrivateIpAddresses", "ec2:UnassignPrivateIpAddresses"}},
		{on: ActionUpdate, when: []string{"ipv6addresscount"}, actions: []string{"ec2:AssignIpv6Addresses", "ec2:UnassignIpv6Addresses"}},
		{on: ActionDelete, when: []string{"forcedestroy"}, exceptLiteral: "false", actions: []string{"ec2:ModifyInstanceAttribute"}},
		{on: ActionDelete, when: []string{"instancemarketoptions", "instancelifecycle"}, actions: []string{"ec2:CancelSpotInstanceRequests"}},
	},
	"aws_db_instance": {
		// A replica or a restore can't take every setting: the provider
		// modifies the new instance, and reboots a replica whose parameter
		// group it changed.
		{on: ActionCreate, when: []string{"replicatesourcedb", "replicatesourcedbcluster", "sourcedbinstanceidentifier", "sourcedbclusteridentifier"}, actions: []string{"rds:CreateDBInstanceReadReplica", "rds:ModifyDBInstance", "rds:RebootDBInstance"}},
		{on: ActionCreate, when: []string{"snapshotidentifier", "dbsnapshotidentifier", "dbclustersnapshotidentifier"}, actions: []string{"rds:RestoreDBInstanceFromDBSnapshot", "rds:ModifyDBInstance"}},
		{on: ActionCreate, when: []string{"restoretopointintime", "restoretime", "uselatestrestorabletime"}, actions: []string{"rds:RestoreDBInstanceToPointInTime", "rds:ModifyDBInstance"}},
		{on: ActionCreate, when: []string{"s3import"}, actions: []string{"rds:RestoreDBInstanceFromS3"}},
		{on: ActionCreate, when: []string{"cacertidentifier"}, actions: []string{"rds:ModifyDBInstance"}},
		{on: ActionCreate, when: []string{"multitenant"}, exceptLiteral: "false", actions: []string{"rds:ModifyDBInstance"}},
		{on: ActionUpdate, when: []string{"replicatesourcedb", "replicatesourcedbcluster", "sourcedbinstanceidentifier", "sourcedbclusteridentifier"}, actions: []string{"rds:PromoteReadReplica"}},
		{on: ActionUpdate, when: []string{"bluegreenupdate"}, blueGreen: true, actions: []string{
			"rds:CreateBlueGreenDeployment",
			"rds:DescribeBlueGreenDeployments",
			"rds:SwitchoverBlueGreenDeployment",
			"rds:DeleteBlueGreenDeployment",
			"rds:CreateDBInstanceReadReplica",
			"rds:PromoteReadReplica",
			"rds:DeleteDBInstance",
		}},
		// Changing the domain sends its role again.
		{on: ActionCreate, when: []string{"monitoringrolearn", "domainiamrolename", "s3import"}, actions: []string{"iam:PassRole"}},
		{on: ActionUpdate, when: []string{"monitoringrolearn", "domainiamrolename", "domain"}, needsValue: true, actions: []string{"iam:PassRole"}},
		// CloudFormation only.
		{on: ActionCreate, when: []string{"associatedroles"}, actions: []string{"rds:AddRoleToDBInstance", "iam:PassRole"}},
		{on: ActionUpdate, when: []string{"associatedroles"}, actions: []string{"rds:AddRoleToDBInstance", "rds:RemoveRoleFromDBInstance", "iam:PassRole"}},
		// Turns deletion protection off first.
		{on: ActionDelete, when: []string{"applyimmediately"}, exceptLiteral: "false", actions: []string{"rds:ModifyDBInstance"}},
	},
	"aws_rds_cluster_instance": {
		{on: ActionCreate, when: []string{"cacertidentifier"}, actions: []string{"rds:ModifyDBInstance", "rds:RebootDBInstance"}},
		{on: ActionCreate, when: []string{"monitoringrolearn"}, actions: []string{"iam:PassRole"}},
		{on: ActionUpdate, when: []string{"monitoringrolearn"}, needsValue: true, actions: []string{"iam:PassRole"}},
		// The last instance of a replica cluster can't be deleted.
		{on: ActionDelete, when: []string{"forcedestroy"}, exceptLiteral: "false", actions: []string{"rds:PromoteReadReplicaDBCluster"}},
	},
	"aws_rds_global_cluster": {
		{on: ActionDelete, when: []string{"forcedestroy"}, exceptLiteral: "false", actions: []string{"rds:RemoveFromGlobalCluster"}},
	},
	"aws_ssm_activation": {
		// No update: its tags are only set on create.
		{on: ActionCreate, when: []string{"tags", "tagsall"}, actions: []string{"ssm:AddTagsToResource"}},
	},
	"aws_rds_cluster": {
		{on: ActionCreate, when: []string{"snapshotidentifier"}, actions: []string{"rds:RestoreDBClusterFromSnapshot", "rds:ModifyDBCluster"}},
		{on: ActionCreate, when: []string{"restoretopointintime", "sourcedbclusteridentifier"}, actions: []string{"rds:RestoreDBClusterToPointInTime", "rds:ModifyDBCluster"}},
		{on: ActionCreate, when: []string{"s3import"}, actions: []string{"rds:RestoreDBClusterFromS3", "rds:ModifyDBCluster"}},
		{on: ActionDelete, when: []string{"applyimmediately"}, exceptLiteral: "false", actions: []string{"rds:ModifyDBCluster"}},
		// Changing the domain sends its role again.
		{on: ActionCreate, when: []string{"monitoringrolearn", "domainiamrolename", "s3import"}, actions: []string{"iam:PassRole"}},
		{on: ActionUpdate, when: []string{"monitoringrolearn", "domainiamrolename", "domain"}, needsValue: true, actions: []string{"iam:PassRole"}},
		{on: ActionCreate, when: []string{"iamroles", "associatedroles"}, actions: []string{"rds:AddRoleToDBCluster", "iam:PassRole"}},
		{on: ActionUpdate, when: []string{"iamroles", "associatedroles"}, actions: []string{"rds:AddRoleToDBCluster", "rds:RemoveRoleFromDBCluster", "iam:PassRole"}},
		// On create the setting goes in CreateDBCluster.
		{on: ActionUpdate, when: []string{"enablehttpendpoint"}, actions: []string{"rds:EnableHttpEndpoint", "rds:DisableHttpEndpoint"}},
		{on: ActionUpdate, when: []string{"replicationsourceidentifier"}, actions: []string{"rds:PromoteReadReplicaDBCluster"}},
		{on: ActionUpdate, when: []string{"globalclusteridentifier"}, actions: []string{"rds:RemoveFromGlobalCluster"}},
		{on: ActionDelete, when: []string{"globalclusteridentifier"}, actions: []string{"rds:RemoveFromGlobalCluster"}},
	},
	"aws_iam_instance_profile": {
		{on: ActionUpdate, when: []string{"role", "roles"}, actions: []string{"iam:RemoveRoleFromInstanceProfile"}},
		{on: ActionUpdate, when: []string{"role", "roles"}, needsValue: true, actions: []string{"iam:AddRoleToInstanceProfile", "iam:PassRole"}},
	},
	"aws_redshift_cluster": {
		// Lists iam:PassRole for the roles it removes too.
		{on: ActionUpdate, when: []string{"iamroles", "defaultiamrolearn"}, actions: []string{"redshift:ModifyClusterIamRoles", "iam:PassRole"}},
	},
	"aws_s3_bucket": {
		{on: ActionUpdate, when: []string{"replicationconfiguration"}, needsValue: true, actions: []string{"s3:PutReplicationConfiguration", "iam:PassRole"}},
	},
	"aws_docdb_cluster": {
		{on: ActionUpdate, when: []string{"globalclusteridentifier"}, actions: []string{"rds:RemoveFromGlobalCluster"}},
		{on: ActionDelete, when: []string{"globalclusteridentifier"}, actions: []string{"rds:RemoveFromGlobalCluster"}},
		{on: ActionCreate, when: []string{"snapshotidentifier"}, actions: []string{"rds:RestoreDBClusterFromSnapshot", "rds:ModifyDBCluster"}},
		{on: ActionCreate, when: []string{"restoretopointintime", "sourcedbclusteridentifier"}, actions: []string{"rds:RestoreDBClusterToPointInTime", "rds:ModifyDBCluster"}},
	},
	"aws_neptune_cluster": {
		{on: ActionCreate, when: []string{"iamroles", "associatedroles"}, actions: []string{"rds:AddRoleToDBCluster", "iam:PassRole"}},
		{on: ActionUpdate, when: []string{"iamroles", "associatedroles"}, actions: []string{"rds:AddRoleToDBCluster", "rds:RemoveRoleFromDBCluster", "iam:PassRole"}},
		{on: ActionUpdate, when: []string{"globalclusteridentifier"}, actions: []string{"rds:RemoveFromGlobalCluster"}},
		{on: ActionDelete, when: []string{"globalclusteridentifier"}, actions: []string{"rds:RemoveFromGlobalCluster"}},
		// CloudFormation only.
		{on: ActionCreate, when: []string{"sourcedbclusteridentifier"}, actions: []string{"rds:RestoreDBClusterToPointInTime"}},
		{on: ActionCreate, when: []string{"snapshotidentifier"}, actions: []string{"rds:RestoreDBClusterFromSnapshot", "rds:ModifyDBCluster"}},
	},
}

// actionsForAttributes returns the attributeActions inst needs, sorted.
// When the scan couldn't tell which attributes are declared (Declared ==
// nil), every rule applies: a missing permission fails the apply.
func actionsForAttributes(inst ResourceInstance) []string {
	set := map[string]bool{}
	for _, r := range attributeActions[inst.Type] {
		if (inst.Action == ActionAll || inst.Action == r.on) && r.applies(inst) {
			for _, a := range r.actions {
				set[a] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for a := range set {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// excepted reports whether the attribute has the literal that needs no
// action everywhere the scan saw it: a state shows the deployed value, and
// the code may be changing it.
func (r attributeRule) excepted(inst ResourceInstance, name string) bool {
	if r.exceptLiteral == "" {
		return false
	}
	for _, src := range append([]ResourceInstance{inst}, inst.Sources...) {
		if v := attrOf(src, name); v != r.exceptLiteral && (v != "" || src.Declared == nil || src.Declared[name]) {
			return false
		}
	}
	return true
}

func (r attributeRule) applies(inst ResourceInstance) bool {
	if r.blueGreen {
		runs, known := inst.RunsBlueGreen()
		return runs || !known
	}
	if inst.Declared == nil {
		return true
	}
	set := inst.Declared
	if r.on == ActionCreate && inst.Planned != nil {
		set = inst.Planned // a replacement is created with the new values
	}
	if r.on == ActionDelete && inst.Prior != nil {
		set = inst.Prior // and deleted with the old ones
	}
	if r.on == ActionUpdate && inst.Changed != nil {
		if !inst.UpdatesInPlace() {
			return false
		}
		set = inst.Changed
	}
	for _, name := range r.when {
		if r.needsValue && inst.Changed != nil && inst.Planned != nil && !inst.Planned[name] {
			continue
		}
		if set[name] && !r.excepted(inst, name) {
			return true
		}
	}
	return false
}
