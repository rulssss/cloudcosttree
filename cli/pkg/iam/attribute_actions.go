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
	// with is an attribute the resource must have too, changed or not: any
	// change of its code makes the function read it from s3_bucket again.
	// With no when, every update of a resource that has it counts.
	with string
	// exceptLiteral is a literal value of a when or with attribute that doesn't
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

// lambdaCode are the changes that send a function's code again
// (needsFunctionCodeUpdate in the provider).
var lambdaCode = []string{"filename", "codesha256", "sourcecodehash", "s3bucket", "s3key", "s3objectversion", "sourcekmskeyarn", "imageuri", "architectures"}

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
	// AWS makes a trial launch from the template on every create and update
	// (docs.aws.amazon.com/autoscaling/ec2/userguide/ec2-auto-scaling-launch-template-permissions.html).
	"aws_autoscaling_group": {
		{on: ActionCreate, when: []string{"launchtemplate", "mixedinstancespolicy"}, actions: []string{"ec2:RunInstances"}},
		{on: ActionUpdate, with: "launchtemplate", actions: []string{"ec2:RunInstances"}},
		{on: ActionUpdate, with: "mixedinstancespolicy", actions: []string{"ec2:RunInstances"}},
		{on: ActionCreate, when: []string{"templatetags"}, actions: []string{"ec2:CreateTags"}},
		{on: ActionUpdate, with: "templatetags", actions: []string{"ec2:CreateTags"}},
	},
	"aws_ec2_fleet": {
		{on: ActionCreate, when: []string{"templatetags"}, actions: []string{"ec2:CreateTags"}},
	},
	// See markLingeringInterfaces.
	"aws_security_group": {
		{on: ActionDelete, when: []string{"lingeringinterfaces"}, actions: []string{"ec2:DetachNetworkInterface", "ec2:DeleteNetworkInterface"}},
	},
	"aws_subnet": {
		{on: ActionDelete, when: []string{"lingeringinterfaces"}, actions: []string{"ec2:DetachNetworkInterface", "ec2:DeleteNetworkInterface"}},
	},
	"aws_default_subnet": {
		{on: ActionDelete, when: []string{"lingeringinterfaces"}, actions: []string{"ec2:DetachNetworkInterface", "ec2:DeleteNetworkInterface"}},
	},
	// What AWS checks in the regions of the replicas
	// (docs.aws.amazon.com/amazondynamodb/latest/developerguide/globaltables-security.html).
	"aws_dynamodb_table": {
		{on: ActionCreate, when: []string{"replica", "replicas"}, actions: []string{"dynamodb:UpdateTable", "dynamodb:CreateTableReplica", "dynamodb:Query", "dynamodb:Scan", "dynamodb:UpdateItem", "dynamodb:PutItem", "dynamodb:GetItem", "dynamodb:DeleteItem", "dynamodb:BatchWriteItem"}},
		{on: ActionUpdate, when: []string{"replica", "replicas"}, actions: []string{"dynamodb:CreateTable", "dynamodb:CreateTableReplica", "dynamodb:Query", "dynamodb:Scan", "dynamodb:UpdateItem", "dynamodb:PutItem", "dynamodb:GetItem", "dynamodb:DeleteItem", "dynamodb:BatchWriteItem", "dynamodb:DeleteTable", "dynamodb:DeleteTableReplica"}},
		{on: ActionDelete, when: []string{"replica", "replicas"}, actions: []string{"dynamodb:UpdateTable", "dynamodb:DeleteTableReplica"}},
		{on: ActionCreate, when: []string{"globaltablewitness", "globaltablewitnesses"}, actions: []string{"dynamodb:CreateGlobalTableWitness"}},
		{on: ActionUpdate, when: []string{"globaltablewitness", "globaltablewitnesses"}, actions: []string{"dynamodb:CreateGlobalTableWitness", "dynamodb:DeleteGlobalTableWitness"}},
		{on: ActionDelete, when: []string{"globaltablewitness", "globaltablewitnesses"}, actions: []string{"dynamodb:DeleteGlobalTableWitness"}},
		{on: ActionUpdate, when: []string{"pointintimerecovery", "pointintimerecoveryspecification"}, actions: []string{"dynamodb:UpdateContinuousBackups"}},
		// CloudFormation's global table only: its auto scaling is part of it.
		{on: ActionCreate, when: []string{"writeprovisionedthroughputsettings", "readprovisionedthroughputsettings"}, actions: []string{"dynamodb:UpdateTableReplicaAutoScaling", "application-autoscaling:RegisterScalableTarget", "application-autoscaling:PutScalingPolicy", "application-autoscaling:DescribeScalableTargets", "application-autoscaling:DescribeScalingPolicies"}},
		{on: ActionUpdate, when: []string{"writeprovisionedthroughputsettings", "readprovisionedthroughputsettings"}, actions: []string{"dynamodb:UpdateTableReplicaAutoScaling", "application-autoscaling:RegisterScalableTarget", "application-autoscaling:PutScalingPolicy", "application-autoscaling:DeleteScalingPolicy", "application-autoscaling:DeregisterScalableTarget"}},
		{on: ActionDelete, when: []string{"writeprovisionedthroughputsettings", "readprovisionedthroughputsettings"}, actions: []string{"application-autoscaling:DeleteScalingPolicy", "application-autoscaling:DeregisterScalableTarget"}},
	},
	"aws_dynamodb_table_replica": {
		{on: ActionUpdate, when: []string{"pointintimerecovery"}, actions: []string{"dynamodb:UpdateContinuousBackups"}},
	},
	"aws_instance": {
		// Granting PassRole to every instance, on Resource "*", is the
		// privilege-escalation path privesc.go warns about.
		{on: ActionCreate, when: []string{"iaminstanceprofile", "launchtemplate"}, actions: []string{"iam:PassRole"}},
		{on: ActionCreate, when: []string{"templatetags"}, actions: []string{"ec2:CreateTags"}},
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
		// RDS Custom
		// (docs.aws.amazon.com/AmazonRDS/latest/UserGuide/custom-setup-sqlserver.html).
		{on: ActionCreate, when: []string{"customiaminstanceprofile"}, actions: []string{"iam:PassRole"}},
		// CloudFormation only.
		{on: ActionCreate, when: []string{"associatedroles"}, actions: []string{"rds:AddRoleToDBInstance", "iam:PassRole"}},
		{on: ActionUpdate, when: []string{"associatedroles"}, actions: []string{"rds:AddRoleToDBInstance", "rds:RemoveRoleFromDBInstance", "iam:PassRole"}},
		// Turns deletion protection off first.
		{on: ActionDelete, when: []string{"applyimmediately"}, exceptLiteral: "false", actions: []string{"rds:ModifyDBInstance"}},
	},
	"aws_rds_cluster_instance": {
		{on: ActionCreate, when: []string{"cacertidentifier"}, actions: []string{"rds:ModifyDBInstance", "rds:RebootDBInstance"}},
		{on: ActionCreate, when: []string{"monitoringrolearn", "customiaminstanceprofile"}, actions: []string{"iam:PassRole"}},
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
	// CloudFormation has a rule's targets inside the rule.
	"aws_cloudwatch_event_rule": {
		{on: ActionCreate, when: []string{"targets"}, actions: []string{"events:PutTargets"}},
		{on: ActionUpdate, when: []string{"targets"}, actions: []string{"events:PutTargets", "events:RemoveTargets"}},
		{on: ActionDelete, when: []string{"targets"}, actions: []string{"events:RemoveTargets", "events:ListTargetsByRule"}},
	},
	"aws_iam_role": {
		{on: ActionUpdate, when: []string{"managedpolicyarns"}, actions: []string{"iam:AttachRolePolicy", "iam:DetachRolePolicy"}},
		{on: ActionUpdate, when: []string{"inlinepolicy", "inlinepolicies", "policies"}, actions: []string{"iam:PutRolePolicy", "iam:DeleteRolePolicy"}},
		{on: ActionUpdate, when: []string{"permissionsboundary"}, actions: []string{"iam:PutRolePermissionsBoundary", "iam:DeleteRolePermissionsBoundary"}},
		{on: ActionUpdate, when: []string{"description"}, actions: []string{"iam:UpdateRoleDescription"}},
		{on: ActionDelete, when: []string{"managedpolicyarns", "forcedetachpolicies"}, exceptLiteral: "false", actions: []string{"iam:DetachRolePolicy"}},
		{on: ActionDelete, when: []string{"inlinepolicy", "inlinepolicies", "policies", "forcedetachpolicies"}, exceptLiteral: "false", actions: []string{"iam:DeleteRolePolicy"}},
	},
	// The last two of its rules, and the aliases' and the state machines',
	// are CloudFormation only: see cfnVersions and CodeDeployLambdaAliasUpdate in
	// scan_cloudformation.go.
	"aws_lambda_function": {
		{on: ActionCreate, when: []string{"s3bucket"}, actions: []string{"s3:GetObject"}},
		{on: ActionUpdate, when: lambdaCode, with: "s3bucket", actions: []string{"s3:GetObject"}},
		{on: ActionCreate, when: []string{"s3objectversion"}, actions: []string{"s3:GetObjectVersion"}},
		{on: ActionUpdate, when: lambdaCode, with: "s3objectversion", actions: []string{"s3:GetObjectVersion"}},
		{on: ActionCreate, when: []string{"imageuri"}, actions: []string{"ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"}},
		{on: ActionUpdate, when: lambdaCode, with: "imageuri", actions: []string{"ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"}},
		{on: ActionCreate, when: []string{"vpcconfig"}, actions: []string{"ec2:DescribeSecurityGroups", "ec2:DescribeSubnets", "ec2:DescribeVpcs"}},
		{on: ActionUpdate, when: []string{"vpcconfig"}, needsValue: true, actions: []string{"ec2:DescribeSecurityGroups", "ec2:DescribeSubnets", "ec2:DescribeVpcs"}},
		{on: ActionCreate, when: []string{"layers"}, actions: []string{"lambda:GetLayerVersion"}},
		{on: ActionUpdate, when: []string{"layers"}, needsValue: true, actions: []string{"lambda:GetLayerVersion"}},
		{on: ActionUpdate, when: []string{"reservedconcurrentexecutions"}, exceptLiteral: "-1", actions: []string{"lambda:PutFunctionConcurrency", "lambda:DeleteFunctionConcurrency"}},
		{on: ActionUpdate, when: []string{"codesigningconfigarn"}, actions: []string{"lambda:PutFunctionCodeSigningConfig", "lambda:DeleteFunctionCodeSigningConfig"}},
		{on: ActionUpdate, with: "publish", exceptLiteral: "false", actions: []string{"lambda:PublishVersion", "lambda:GetFunctionConfiguration"}},
		{on: ActionCreate, when: []string{"cfnversion"}, actions: []string{"lambda:PublishVersion", "lambda:GetFunctionConfiguration"}},
		{on: ActionDelete, when: []string{"cfnversion"}, actions: []string{"lambda:GetFunctionConfiguration"}},
	},
	"aws_lambda_layer_version": {
		{on: ActionCreate, when: []string{"s3bucket"}, actions: []string{"s3:GetObject"}},
		{on: ActionCreate, when: []string{"s3objectversion"}, actions: []string{"s3:GetObjectVersion"}},
	},
	"aws_lambda_alias": {
		{on: ActionCreate, when: []string{"provisionedconcurrencyconfig"}, actions: []string{"lambda:PutProvisionedConcurrencyConfig", "lambda:GetProvisionedConcurrencyConfig"}},
		{on: ActionUpdate, when: []string{"provisionedconcurrencyconfig"}, actions: []string{"lambda:PutProvisionedConcurrencyConfig", "lambda:DeleteProvisionedConcurrencyConfig", "lambda:GetProvisionedConcurrencyConfig"}},
		{on: ActionUpdate, when: []string{"cfndeploys"}, actions: []string{"codedeploy:CreateDeployment", "codedeploy:GetDeployment", "codedeploy:GetDeploymentGroup", "codedeploy:GetDeploymentConfig", "codedeploy:StopDeployment"}},
	},
	"aws_sfn_state_machine": {
		{on: ActionCreate, when: []string{"definitions3location"}, actions: []string{"s3:GetObject"}},
		{on: ActionUpdate, when: []string{"definitions3location"}, actions: []string{"s3:GetObject"}},
		{on: ActionCreate, when: []string{"cfnversion"}, actions: []string{"states:PublishStateMachineVersion", "states:ListStateMachineVersions"}},
		{on: ActionDelete, when: []string{"cfnversion"}, actions: []string{"states:DeleteStateMachineVersion", "states:ListStateMachineVersions"}},
	},
	"aws_api_gateway_rest_api": {
		{on: ActionCreate, when: []string{"bodys3location"}, actions: []string{"apigateway:PUT", "apigateway:PATCH", "s3:GetObject"}},
		{on: ActionUpdate, when: []string{"bodys3location"}, actions: []string{"s3:GetObject"}},
	},
	"aws_apigatewayv2_api": {
		{on: ActionCreate, when: []string{"bodys3location"}, actions: []string{"apigateway:PUT", "apigateway:PATCH", "apigateway:DELETE", "s3:GetObject"}},
		{on: ActionUpdate, when: []string{"bodys3location"}, actions: []string{"apigateway:PUT", "s3:GetObject"}},
	},
	"aws_redshift_cluster": {
		// Lists iam:PassRole for the roles it removes too.
		{on: ActionUpdate, when: []string{"iamroles", "defaultiamrolearn"}, actions: []string{"redshift:ModifyClusterIamRoles", "iam:PassRole"}},
	},
	"aws_s3_bucket": {
		// CloudFormation only.
		{on: ActionCreate, when: []string{"notificationconfiguration"}, actions: []string{"s3:PutBucketNotification"}},
		{on: ActionUpdate, when: []string{"notificationconfiguration"}, actions: []string{"s3:PutBucketNotification"}},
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
	if r.with != "" {
		if !inst.next()[r.with] || r.excepted(inst, r.with) {
			return false
		}
		if len(r.when) == 0 {
			return true
		}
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
