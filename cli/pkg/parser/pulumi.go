package parser

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/iam"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// pulumiStackExport is the subset of `pulumi stack export`'s output this
// tool reads: the deployment's flat resource list.
type pulumiStackExport struct {
	Deployment struct {
		Resources []pulumiResource `json:"resources"`
	} `json:"deployment"`
}

type pulumiResource struct {
	URN     string                 `json:"urn"`
	Type    string                 `json:"type"`
	Custom  bool                   `json:"custom"`
	Inputs  map[string]interface{} `json:"inputs"`
	Outputs map[string]interface{} `json:"outputs"`
	// Parent is a real field `pulumi stack export` always includes on
	// every resource: the URN of the ComponentResource/resource that
	// declared this one as a child (e.g. `new aws.ec2.Instance("web", {},
	// {parent: myComponent})`, or Pulumi's own implicit parenting for
	// resources declared inside a ComponentResource's constructor) --
	// Pulumi's equivalent of Terraform's depends_on/CloudFormation's
	// DependsOn for real, explicit resource nesting (see
	// pulumiNode/loadPulumiBytes' nesting pass).
	Parent string `json:"parent"`
}

// loadPulumiBytes converts a `pulumi stack export` deployment into
// model.Infrastructure.
func loadPulumiBytes(data []byte) (model.Infrastructure, error) {
	var export pulumiStackExport
	if err := json.Unmarshal(data, &export); err != nil {
		return model.Infrastructure{}, i18n.Errorf("parse pulumi stack export: %w", err)
	}

	crossRefs := buildPulumiCrossRefIndex(export.Deployment.Resources)
	apiGatewayLambdaProxyTargets := pulumiAPIGatewayLambdaProxyTargets(export.Deployment.Resources)

	nodes := make(map[string]*pulumiNode, len(export.Deployment.Resources))
	order := make([]string, 0, len(export.Deployment.Resources))
	for _, res := range export.Deployment.Resources {
		if !res.Custom {
			continue // component resources are logical groupings, not billable cloud resources
		}
		converted := convertPulumiResource(res, crossRefs)
		if converted == nil {
			continue
		}
		// Pulumi's classic AWS provider is generated from the Terraform
		// provider, so a token's Terraform twin has the same tag support.
		// A token with no known twin stays "unknown" (taggable).
		if tfType, ok := iam.TerraformTypeForPulumi(res.Type); ok {
			converted.Untaggable = untaggableTerraformTypes[tfType]
		}
		converted.PublicIPv4Count = pulumiPublicIPv4Count(converted.Type, res.Inputs)
		if converted.Type == "api_gateway" {
			converted.APIGatewayLambdaProxySimpleTarget = apiGatewayLambdaProxyTargets[res.URN]
		}
		// A deployed stack export's per-resource Outputs carries the
		// real AWS "id"/"arn" the same way a Terraform .tfstate's
		// "id"/"arn" attributes do (see model.Resource.ResourceID's
		// doc comment) — a resource Pulumi hasn't created yet simply
		// has no "id" in Outputs, leaving ResourceID empty exactly
		// like an unapplied Terraform plan does.
		if id, ok := res.Outputs["id"].(string); ok {
			converted.ResourceID = id
		}
		if arn, ok := res.Outputs["arn"].(string); ok {
			converted.ARN = arn
			// A `pulumi stack export` has no per-resource region signal
			// the way Terraform's provider_config_key does (see
			// parser.go's regionForProviderKey) -- every resource here
			// used to silently inherit the single top-level default
			// region regardless of which explicit aws.Provider (a real,
			// common Pulumi multi-region pattern) actually deployed it.
			// The resource's own real ARN, once it exists, carries its
			// true deployed region straight from AWS itself.
			if converted.Region == "" {
				converted.Region = regionFromARN(arn)
			}
		}
		converted.Tags = pulumiTags(res.Inputs)
		nodes[res.URN] = &pulumiNode{urn: res.URN, resource: *converted, parent: res.Parent}
		order = append(order, res.URN)
	}
	if len(nodes) == 0 {
		return model.Infrastructure{}, i18n.Errorf("pulumi stack export contains %w", ErrNoSupportedResources)
	}

	for urn, hours := range scheduledHours(pulumiAsTerraform(export.Deployment.Resources), nil) {
		if n, ok := nodes[urn]; ok {
			one := []model.Resource{n.resource}
			one[0].Address = urn
			applyScheduledHours(one, map[string]float64{urn: hours})
			one[0].Address = n.resource.Address
			n.resource = one[0]
		}
	}

	// Nest via each resource's real "parent" URN (see pulumiResource.Parent's
	// doc comment) -- only when that parent is itself a converted Custom
	// resource; a parent that's a plain ComponentResource (never converted,
	// filtered out above) has nowhere real to attach to, so the child stays
	// a top-level sibling instead, same "no resolved parent → top-level"
	// fallback Terraform's depends_on nesting already uses. Walked via
	// `order` (not by ranging nodes) so output stays deterministic.
	for _, urn := range order {
		n := nodes[urn]
		if n.parent == "" {
			continue
		}
		parent, ok := nodes[n.parent]
		if !ok {
			continue
		}
		parent.children = append(parent.children, n)
	}

	resources := make([]model.Resource, 0, len(nodes))
	for _, urn := range order {
		n := nodes[urn]
		if parent, ok := nodes[n.parent]; ok && parent != nil {
			continue // nested under its real parent above, not top-level
		}
		resources = append(resources, pulumiToModelResource(n))
	}

	infra := model.Infrastructure{
		Name:      "pulumi",
		Provider:  "aws",
		Resources: resources,
	}

	return finalizeInfrastructure(infra)
}

// pulumiNode is loadPulumiBytes' tree-building scratch structure -- mirrors
// pkg/parser/parser.go's terraformNode/cloudformation.go's cfnNode, applied
// here to Pulumi's own real "parent" URN attribute (see
// pulumiResource.Parent's doc comment).
type pulumiNode struct {
	urn      string
	resource model.Resource
	parent   string
	children []*pulumiNode
}

func pulumiToModelResource(n *pulumiNode) model.Resource {
	resource := n.resource
	if len(n.children) == 0 {
		return resource
	}
	resource.Children = make([]model.Resource, 0, len(n.children))
	for _, child := range n.children {
		resource.Children = append(resource.Children, pulumiToModelResource(child))
	}
	return resource
}

// pulumiCrossRefIndex resolves the two cross-references
// launchTemplateIndex/sagemakerEndpointConfigIndex make for Terraform (see
// their doc comments in parser.go) for Pulumi input — keyed by the
// referenced resource's real, resolved "id"/"name" (from its own Outputs),
// not by URN: a `pulumi stack export`'s Inputs on aws:autoscaling/
// group:Group.launchConfiguration or .launchTemplate.id/.name already carry
// that target's real post-deploy value once both resources exist (same as
// aws:ec2/instance:Instance's Outputs.id does, see loadPulumiBytes), so this
// is the same "join by real applied identifier" pattern as Terraform's
// .tfstate rather than the logical/URN-graph join CloudFormation's
// static-template input needs (see cfnCrossRefIndex's doc comment for that
// contrast). A resource Pulumi hasn't yet created has no such Outputs,
// leaving the cross-reference unresolved exactly like an unapplied
// Terraform plan does.
type pulumiCrossRefIndex struct {
	launchTemplateByID            map[string]string
	launchTemplateByName          map[string]string
	launchConfigByName            map[string]string
	sagemakerEndpointConfigByName map[string][]sagemakerEndpointVariant
	// blockDevicesByLaunchTemplateID/blockDevicesByLaunchTemplateName/
	// blockDevicesByLaunchConfigName mirror launchTemplateByID/
	// launchTemplateByName/launchConfigByName above, but resolve to the
	// launch template's/launch configuration's own real declared EBS
	// volumes (round 28) — the Pulumi counterpart to parser.go's
	// launchTemplateIndex.blockDevicesByID/blockDevicesByName/
	// blockDevicesByConfigName (see ebsChildrenFromBlockDevices' doc
	// comment).
	blockDevicesByLaunchTemplateID   map[string][]blockDeviceSpec
	blockDevicesByLaunchTemplateName map[string][]blockDeviceSpec
	blockDevicesByLaunchConfigName   map[string][]blockDeviceSpec
	// rdsClusterServerlessACU/neptuneClusterServerlessNCU map an
	// aws:rds/cluster:Cluster's (respectively aws:neptune/cluster:Cluster's)
	// real, resolved clusterIdentifier/id output to its declared
	// serverlessv2ScalingConfiguration.minCapacity -- the Pulumi
	// counterpart to parser.go's clusterServerlessACUIndex (see its doc
	// comment). Without this, a Serverless v2 aws:rds/clusterInstance:
	// ClusterInstance/aws:neptune/clusterInstance:ClusterInstance declared
	// via Pulumi always fell back to pkg/cost's assumed 0.5 ACU/NCU floor,
	// silently under-pricing any real min_capacity above that.
	rdsClusterServerlessACU     map[string]float64
	neptuneClusterServerlessNCU map[string]float64
	// docdbClusterStorageType/neptuneClusterStorageType map an
	// aws:docdb/cluster:Cluster's (respectively aws:neptune/cluster:Cluster's)
	// real, resolved clusterIdentifier/id output to its declared
	// storageType -- the Pulumi counterpart to parser.go's
	// buildClusterStorageTypeIndex (see its doc comment). Without this, a
	// docdb/clusterInstance:ClusterInstance or
	// neptune/clusterInstance:ClusterInstance declared via Pulumi always
	// fell back to this catalog's Standard-storage-basis rate, regardless of
	// its real cluster's declared storageType.
	docdbClusterStorageType   map[string]string
	neptuneClusterStorageType map[string]string
	// rdsClusterStorageType maps an aws:rds/cluster:Cluster's resolved
	// clusterIdentifier/id to its declared storageType ("aurora" |
	// "aurora-iopt1"). Aurora I/O-Optimized's per-instance compute rate is
	// an exact +30% over Standard, so a member
	// aws:rds/clusterInstance:ClusterInstance's rate is looked up via this.
	rdsClusterStorageType map[string]string
	// rdsClusterEngine maps an aws:rds/cluster:Cluster's resolved
	// clusterIdentifier/id to its engine, engineVersion and
	// engineLifecycleSupport, inherited by member cluster instances for the
	// Extended Support surcharge.
	rdsClusterEngine map[string]clusterEngineAttrs
	// s3BucketLifecycleConfigured maps a bucket's real resolved bucket
	// name/id (from an aws:s3/bucketLifecycleConfigurationV2:
	// BucketLifecycleConfigurationV2's own "bucket" input, once resolved)
	// to true — the Pulumi counterpart to parser.go's
	// s3LifecycleConfigIndex/buildS3LifecycleConfigIndex for the modern,
	// split lifecycle-configuration resource. Without this, a Pulumi bucket
	// using this (AWS-recommended, non-deprecated) split pattern always read
	// LifecycleConfigured as false, so ruleS3NoLifecyclePolicy (pkg/finops/
	// rules.go) false-flagged it regardless of its real declared policy —
	// the inline lifecycleRules case just above this field's use site was
	// the only form ever checked.
	s3BucketLifecycleConfigured map[string]bool
	// lambdaFunctionArchitecture maps an aws:lambda/function:Function's real
	// declared/resolved name, arn, and qualifiedArn (all real ways
	// aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig's
	// functionName input can reference it) to its real declared architecture
	// ("x86_64"/"arm64", see lambdaArchitectureFrom) — the Pulumi
	// counterpart to parser.go's lambdaFunctionArchitectureIndex.
	lambdaFunctionArchitecture map[string]string
	// kinesisStreamShardCount maps an aws:kinesis/stream:Stream's real
	// resolved arn/id/name outputs to its own declared shardCount input —
	// the Pulumi counterpart to parser.go's kinesisConsumerShardCounts
	// (round 29). Unlike Terraform's plan-time config-expression join
	// (streamArn is "known after apply" pre-apply, so parser.go must match
	// by static reference instead of value), a Pulumi stack export already
	// carries every resource's real resolved Outputs, so matching
	// aws:kinesis/streamConsumer:StreamConsumer's own streamArn input
	// directly against this index's real values works the same way
	// rdsClusterServerlessACU/docdbClusterStorageType above already do.
	kinesisStreamShardCount map[string]kinesisConsumerRef
	// taskDefinitionFargateSize maps an aws:ecs/taskDefinition:TaskDefinition's
	// own real declared "family" input and resolved "arn" output (the same
	// two join keys parser.go's taskDefinitionFargateIndex indexes by,
	// since aws:ecs/service:Service's own taskDefinition input accepts
	// either — confirmed against the published pulumi-aws SDK,
	// ecs/service.ts's taskDefinition doc comment) to its Fargate size —
	// the Pulumi counterpart to parser.go's taskDefinitionFargateIndex
	// (round 29). Reuses parser.go's own taskDefinitionFargateSize/
	// resolveTaskDefinitionFargateSize (same package) rather than
	// duplicating them.
	taskDefinitionFargateSize taskDefinitionFargateIndex
	// referencedFargateTaskDefinitions is the set of aws:ecs/taskDefinition:
	// TaskDefinition family/arn identifiers at least one aws:ecs/service:
	// Service in this same stack export successfully resolves via
	// taskDefinitionFargateSize above — the Pulumi counterpart to
	// parser.go's referencedFargateTaskDefinitions, same double-count-
	// suppression purpose (see its doc comment).
	referencedFargateTaskDefinitions map[string]bool
	// eipAssociatedInstanceIDs is the set of real resolved instance ids an
	// aws:ec2/eip:Eip (instance) or aws:ec2/eipAssociation:EipAssociation
	// (instanceId) in this stack attaches an Elastic IP to. AWS releases the
	// instance's auto-assigned public IPv4 when an Elastic IP is associated,
	// so a matching aws:ec2/instance:Instance's PublicIPv4 is forced false to
	// avoid double-billing the one address (the eip resource keeps its own
	// charge) — the Pulumi counterpart to parser.go's
	// eipAssociatedInstanceAddrs. Joined by real resolved id, same as
	// kinesisStreamShardCount above.
	eipAssociatedInstanceIDs map[string]bool
	// rdsInstanceSourceAttrs maps an aws:rds/instance:Instance's real
	// resolved identifier/id/arn to its declared storage/engine attributes,
	// so a read replica (replicateSourceDb input) can inherit the allocated
	// storage, engine, storage type and IOPS the idiomatic replica
	// declaration omits — the Pulumi counterpart to parser.go's
	// rdsReplicaSourceAttributes. Joined by real resolved identifier, same as
	// kinesisStreamShardCount above.
	rdsInstanceSourceAttrs map[string]rdsReplicaSourceAttrs
	// clientVPNAssociationCount maps an aws:ec2clientvpn/endpoint:Endpoint's
	// real resolved id to how many aws:ec2clientvpn/networkAssociation:
	// NetworkAssociation resources reference it via their clientVpnEndpointId
	// input — the Pulumi counterpart to parser.go's
	// buildClientVPNAssociationIndex/clientVPNAssociationCounts (see their
	// doc comments for why: AWS bills the endpoint-hours rate per associated
	// subnet, not per endpoint). Joined by real resolved id, same as
	// eipAssociatedInstanceIDs above.
	clientVPNAssociationCount map[string]int
	// amplifyWAFARNs holds every resolved resourceArn of an
	// aws:wafv2/webAclAssociation:WebAclAssociation that names an Amplify
	// app — the Pulumi counterpart to parser.go's buildAmplifyWAFIndex
	// (Amplify's per-app firewall fee), joined against the app's own
	// resolved arn output.
	amplifyWAFARNs map[string]bool
}

func pulumiOutputString(res pulumiResource, key string) string {
	if s, ok := res.Outputs[key].(string); ok {
		return s
	}
	return ""
}

// buildPulumiCrossRefIndex scans every stack resource once before
// conversion, indexing aws:ec2/launchTemplate:LaunchTemplate, aws:ec2/
// launchConfiguration:LaunchConfiguration, and aws:sagemaker/
// endpointConfiguration:EndpointConfiguration by their own real id/name.
func buildPulumiCrossRefIndex(all []pulumiResource) pulumiCrossRefIndex {
	idx := pulumiCrossRefIndex{
		launchTemplateByID:               map[string]string{},
		launchTemplateByName:             map[string]string{},
		launchConfigByName:               map[string]string{},
		sagemakerEndpointConfigByName:    map[string][]sagemakerEndpointVariant{},
		rdsClusterServerlessACU:          map[string]float64{},
		neptuneClusterServerlessNCU:      map[string]float64{},
		docdbClusterStorageType:          map[string]string{},
		neptuneClusterStorageType:        map[string]string{},
		rdsClusterStorageType:            map[string]string{},
		rdsClusterEngine:                 map[string]clusterEngineAttrs{},
		lambdaFunctionArchitecture:       map[string]string{},
		blockDevicesByLaunchTemplateID:   map[string][]blockDeviceSpec{},
		blockDevicesByLaunchTemplateName: map[string][]blockDeviceSpec{},
		blockDevicesByLaunchConfigName:   map[string][]blockDeviceSpec{},
		s3BucketLifecycleConfigured:      map[string]bool{},
		kinesisStreamShardCount:          map[string]kinesisConsumerRef{},
		taskDefinitionFargateSize:        taskDefinitionFargateIndex{},
		referencedFargateTaskDefinitions: map[string]bool{},
		eipAssociatedInstanceIDs:         map[string]bool{},
		rdsInstanceSourceAttrs:           map[string]rdsReplicaSourceAttrs{},
		clientVPNAssociationCount:        map[string]int{},
		amplifyWAFARNs:                   map[string]bool{},
	}
	for _, r := range all {
		if !r.Custom {
			continue
		}
		switch r.Type {
		case "aws:ec2/eip:Eip", "aws:ec2/eipAssociation:EipAssociation":
			for _, id := range []string{pulumiString(r.Inputs, "instance"), pulumiString(r.Inputs, "instanceId")} {
				if id != "" {
					idx.eipAssociatedInstanceIDs[id] = true
				}
			}
		case "aws:ec2clientvpn/networkAssociation:NetworkAssociation":
			if endpointID := pulumiString(r.Inputs, "clientVpnEndpointId"); endpointID != "" {
				idx.clientVPNAssociationCount[endpointID]++
			}
		case "aws:wafv2/webAclAssociation:WebAclAssociation":
			if arn := pulumiString(r.Inputs, "resourceArn"); isAmplifyAppARN(arn) {
				idx.amplifyWAFARNs[arn] = true
			}
		case "aws:rds/instance:Instance":
			// Every standalone RDS instance's declared storage/engine, keyed
			// by every identifier a replica's replicateSourceDb input might
			// carry, so a read replica can inherit what the idiomatic replica
			// declaration omits (see pulumiCrossRefIndex.rdsInstanceSourceAttrs).
			attrs := rdsReplicaSourceAttrs{
				engine:        pulumiString(r.Inputs, "engine"),
				licenseModel:  pulumiString(r.Inputs, "licenseModel"),
				volumeType:    pulumiString(r.Inputs, "storageType"),
				sizeGB:        pulumiInt(r.Inputs, "allocatedStorage"),
				rawIOPS:       pulumiInt(r.Inputs, "iops"),
				rawThroughput: pulumiFloat(r.Inputs, "storageThroughput"),
				engineVersion: pulumiString(r.Inputs, "engineVersion"),
				esDisabled:    extendedSupportDisabled(pulumiString(r.Inputs, "engineLifecycleSupport")),
			}
			for _, key := range []string{
				pulumiString(r.Inputs, "identifier"),
				pulumiOutputString(r, "identifier"),
				pulumiOutputString(r, "id"),
				pulumiOutputString(r, "arn"),
			} {
				if key != "" {
					idx.rdsInstanceSourceAttrs[key] = attrs
				}
			}
		case "aws:lambda/function:Function":
			arch := lambdaArchitectureFrom(pulumiStringList(r.Inputs, "architectures"))
			if arch == "" {
				continue
			}
			refs := []string{pulumiString(r.Inputs, "name"), pulumiOutputString(r, "name"), pulumiOutputString(r, "arn"), pulumiOutputString(r, "qualifiedArn")}
			for _, ref := range refs {
				if ref != "" {
					idx.lambdaFunctionArchitecture[ref] = arch
				}
			}
		case "aws:rds/cluster:Cluster", "aws:neptune/cluster:Cluster":
			// Indexed by both the declared clusterIdentifier input (known
			// even pre-apply) and the real resolved id/clusterIdentifier
			// output (what a clusterInstance's own clusterIdentifier input
			// resolves to once both resources are actually deployed) --
			// same "known after apply" gap launchTemplateByID has, covered
			// the same way by also keying on whatever's known pre-apply.
			ids := []string{pulumiString(r.Inputs, "clusterIdentifier"), pulumiOutputString(r, "clusterIdentifier"), pulumiOutputString(r, "id")}

			scaling := pulumiNestedMap(r.Inputs, "serverlessv2ScalingConfiguration")
			if minCapacity := pulumiFloat(scaling, "minCapacity"); minCapacity > 0 {
				target := idx.rdsClusterServerlessACU
				if r.Type == "aws:neptune/cluster:Cluster" {
					target = idx.neptuneClusterServerlessNCU
				}
				for _, id := range ids {
					if id != "" {
						target[id] = minCapacity
					}
				}
			}
			// storageType cross-ref: DocDB/Neptune apply the I/O-Optimized
			// rate to the cluster *instance* (their storage bills at the
			// cluster level); Aurora also needs it at the instance, for the
			// exact +30% *compute* rate (round 44) — Aurora's storage still
			// bills off the rds_cluster resource directly.
			if r.Type == "aws:rds/cluster:Cluster" {
				attrs := clusterEngineAttrs{
					engine:     pulumiString(r.Inputs, "engine"),
					version:    pulumiString(r.Inputs, "engineVersion"),
					esDisabled: extendedSupportDisabled(pulumiString(r.Inputs, "engineLifecycleSupport")),
				}
				for _, id := range ids {
					if id != "" {
						idx.rdsClusterEngine[id] = attrs
					}
				}
			}
			if storageType := pulumiString(r.Inputs, "storageType"); storageType != "" {
				dst := idx.rdsClusterStorageType
				if r.Type == "aws:neptune/cluster:Cluster" {
					dst = idx.neptuneClusterStorageType
				}
				for _, id := range ids {
					if id != "" {
						dst[id] = storageType
					}
				}
			}
		case "aws:docdb/cluster:Cluster":
			storageType := pulumiString(r.Inputs, "storageType")
			if storageType == "" {
				continue
			}
			ids := []string{pulumiString(r.Inputs, "clusterIdentifier"), pulumiOutputString(r, "clusterIdentifier"), pulumiOutputString(r, "id")}
			for _, id := range ids {
				if id != "" {
					idx.docdbClusterStorageType[id] = storageType
				}
			}
		// blockDeviceMappings (round 28) mirrors Terraform's
		// aws_launch_template.block_device_mappings read (parser.go's
		// buildLaunchTemplateIndex) -- confirmed against the real
		// pulumi-aws SDK/registry docs (LaunchTemplateBlockDeviceMapping's
		// deviceName/ebs, and the nested ebs' volumeSize/volumeType/iops/
		// throughput, the same camelCase mirror of Terraform's identical
		// field names every other Pulumi read in this file already
		// assumes). A flat list with no root-vs-additional distinction,
		// same as Terraform's own block_device_mappings -- see
		// ebsChildrenFromBlockDevices' doc comment for why every entry
		// becomes its own "ebs" Children resource rather than guessing
		// which one is root.
		case "aws:ec2/launchTemplate:LaunchTemplate":
			instanceType := pulumiString(r.Inputs, "instanceType")
			if instanceType == "" {
				continue
			}
			id := pulumiOutputString(r, "id")
			name := pulumiOutputString(r, "name")
			if id != "" {
				idx.launchTemplateByID[id] = instanceType
			}
			if name != "" {
				idx.launchTemplateByName[name] = instanceType
			}
			var ltSpecs []blockDeviceSpec
			for _, bdm := range pulumiMapList(r.Inputs, "blockDeviceMappings") {
				ebs := pulumiNestedMap(bdm, "ebs")
				if ebs == nil {
					continue
				}
				volumeType := pulumiString(ebs, "volumeType")
				ltSpecs = append(ltSpecs, blockDeviceSpec{
					deviceName: pulumiString(bdm, "deviceName"),
					sizeGB:     pulumiInt(ebs, "volumeSize"),
					volumeType: volumeType,
					iops:       pulumiInt(ebs, "iops"),
					throughput: pulumiFloat(ebs, "throughput"),
				})
			}
			if len(ltSpecs) > 0 {
				if id != "" {
					idx.blockDevicesByLaunchTemplateID[id] = ltSpecs
				}
				if name != "" {
					idx.blockDevicesByLaunchTemplateName[name] = ltSpecs
				}
			}
		// rootBlockDevice/ebsBlockDevices (round 28) mirror Terraform's
		// aws_launch_configuration read (parser.go's buildLaunchTemplateIndex)
		// -- same real field shape aws:ec2/instance:Instance's identical
		// blocks already confirmed (round 27). Folded into one flat list
		// here (root and data alike), matching this file's own launch
		// template handling just above -- see ebsChildrenFromBlockDevices'
		// doc comment for why.
		case "aws:ec2/launchConfiguration:LaunchConfiguration":
			instanceType := pulumiString(r.Inputs, "instanceType")
			if instanceType == "" {
				continue
			}
			name := pulumiOutputString(r, "name")
			if name != "" {
				idx.launchConfigByName[name] = instanceType
			}
			var lcSpecs []blockDeviceSpec
			if root := pulumiNestedMap(r.Inputs, "rootBlockDevice"); root != nil {
				volumeType := pulumiString(root, "volumeType")
				lcSpecs = append(lcSpecs, blockDeviceSpec{
					sizeGB:     pulumiInt(root, "volumeSize"),
					volumeType: volumeType,
					iops:       pulumiInt(root, "iops"),
					throughput: pulumiFloat(root, "throughput"),
				})
			}
			for _, ebd := range pulumiMapList(r.Inputs, "ebsBlockDevices") {
				volumeType := pulumiString(ebd, "volumeType")
				lcSpecs = append(lcSpecs, blockDeviceSpec{
					deviceName: pulumiString(ebd, "deviceName"),
					sizeGB:     pulumiInt(ebd, "volumeSize"),
					volumeType: volumeType,
					iops:       pulumiInt(ebd, "iops"),
					throughput: pulumiFloat(ebd, "throughput"),
				})
			}
			if len(lcSpecs) > 0 && name != "" {
				idx.blockDevicesByLaunchConfigName[name] = lcSpecs
			}
		case "aws:sagemaker/endpointConfiguration:EndpointConfiguration":
			name := pulumiOutputString(r, "name")
			if name == "" {
				continue
			}
			// Every instance-based production variant is billed — AWS
			// provisions the instances of all of them; variantWeight only
			// splits request traffic. See sagemakerEndpointResource.
			for _, pv := range pulumiMapList(r.Inputs, "productionVariants") {
				if instanceType := pulumiString(pv, "instanceType"); instanceType != "" {
					idx.sagemakerEndpointConfigByName[name] = append(idx.sagemakerEndpointConfigByName[name], sagemakerEndpointVariant{
						instanceType: instanceType,
						count:        pulumiInt(pv, "initialInstanceCount"),
						volumeGB:     pulumiInt(pv, "volumeSizeInGb"),
					})
				}
			}
		case "aws:s3/bucketLifecycleConfigurationV2:BucketLifecycleConfigurationV2":
			// bucket is a plain string reference to the source bucket's real
			// name/id — same "known after apply" gap as clusterIdentifier
			// above, covered by also keying on Outputs' resolved value.
			refs := []string{pulumiString(r.Inputs, "bucket"), pulumiOutputString(r, "bucket")}
			for _, ref := range refs {
				if ref != "" {
					idx.s3BucketLifecycleConfigured[ref] = true
				}
			}
		// shardCount indexed by every real resolved identifier a
		// aws:kinesis/streamConsumer:StreamConsumer's own streamArn input
		// could plausibly reference (arn, id, and name — confirmed real
		// Outputs on the published pulumi-aws SDK's Stream resource) — see
		// kinesisStreamShardCount's doc comment.
		case "aws:kinesis/stream:Stream":
			shardCount := pulumiInt(r.Inputs, "shardCount")
			if shardCount <= 0 {
				continue
			}
			for _, ref := range []string{pulumiOutputString(r, "arn"), pulumiOutputString(r, "id"), pulumiOutputString(r, "name")} {
				if ref != "" {
					idx.kinesisStreamShardCount[ref] = kinesisConsumerRef{stream: pulumiResourceName(r.URN), shards: shardCount}
				}
			}
		// taskDefinitionFargateSize indexed by both "family" (known
		// pre-apply) and the real resolved "arn" output — the same two
		// join keys aws:ecs/service:Service's own taskDefinition input can
		// reference (see taskDefinitionFargateSize's doc comment). Only
		// Fargate-compatible task definitions are indexed — same reasoning
		// as parser.go's buildTaskDefinitionFargateIndex doc comment.
		case "aws:ecs/taskDefinition:TaskDefinition":
			compat := pulumiStringList(r.Inputs, "requiresCompatibilities")
			if ecsCompatExcludesFargate(compat) {
				ec2Only := taskDefinitionFargateSize{ec2Only: true}
				if family := pulumiString(r.Inputs, "family"); family != "" {
					idx.taskDefinitionFargateSize[family] = ec2Only
				}
				if arn := pulumiOutputString(r, "arn"); arn != "" {
					idx.taskDefinitionFargateSize[arn] = ec2Only
				}
				continue
			}
			fargate, mixed := ecsFargateCompatibility(compat)
			if !fargate {
				continue
			}
			cpuUnits := pulumiNumericString(r.Inputs, "cpu")
			memoryMB := pulumiNumericString(r.Inputs, "memory")
			if cpuUnits <= 0 || memoryMB <= 0 {
				continue
			}
			runtimePlatform := pulumiNestedMap(r.Inputs, "runtimePlatform")
			size := taskDefinitionFargateSize{
				vcpu:               cpuUnits / 1024,
				memGB:              memoryMB / 1024,
				ephemeralStorageGB: pulumiFloat(pulumiNestedMap(r.Inputs, "ephemeralStorage"), "sizeInGib"),
				cpuArchitecture:    pulumiString(runtimePlatform, "cpuArchitecture"),
				osFamily:           pulumiString(runtimePlatform, "operatingSystemFamily"),
				mixed:              mixed,
			}
			if family := pulumiString(r.Inputs, "family"); family != "" {
				idx.taskDefinitionFargateSize[family] = size
			}
			if arn := pulumiOutputString(r, "arn"); arn != "" {
				idx.taskDefinitionFargateSize[arn] = size
			}
		}
	}
	// Second pass: which taskDefinitionFargateSize family/arn identifiers
	// at least one aws:ecs/service:Service in this same stack export
	// successfully resolves -- must run after every
	// aws:ecs/taskDefinition:TaskDefinition above is indexed, same
	// launchType/EXTERNAL exclusion as parser.go's "aws_ecs_service" case
	// (see referencedFargateTaskDefinitions' doc comment for why).
	for _, r := range all {
		if !r.Custom || r.Type != "aws:ecs/service:Service" {
			continue
		}
		launchType := strings.ToLower(strings.TrimSpace(pulumiString(r.Inputs, "launchType")))
		if launchType == "ec2" || launchType == "external" {
			continue
		}
		taskDefinition := pulumiString(r.Inputs, "taskDefinition")
		if _, ok := resolveTaskDefinitionFargateSize(idx.taskDefinitionFargateSize, taskDefinition); !ok {
			continue
		}
		idx.referencedFargateTaskDefinitions[taskDefinition] = true
		if family, _, found := strings.Cut(taskDefinition, ":"); found {
			idx.referencedFargateTaskDefinitions[family] = true
		}
	}
	return idx
}

// pulumiAPIGatewayLambdaProxyTargets is Pulumi's counterpart to parser.go's
// apiGatewayLambdaProxyTargets (Terraform) and cloudformation.go's
// cfnAPIGatewayLambdaProxyTargets — same positively-confirmed-only contract
// (see model.Resource.APIGatewayLambdaProxySimpleTarget's doc comment), but
// simpler than either: a `pulumi stack export` reflects already-deployed
// state, so every cross-resource reference (apiId, integrationUri,
// functionName, sourceArn) is a real, already-resolved value in Inputs —
// not a symbolic Terraform reference or an unresolved CloudFormation
// intrinsic. Matching is by real resolved id/ARN equality (or, for
// integrationUri, ARN-substring containment — API Gateway's real invoke URI
// embeds the target Lambda's full ARN inside a larger path string), never
// by name alone. Returns a map keyed by the API resource's own URN.
func pulumiAPIGatewayLambdaProxyTargets(all []pulumiResource) map[string]string {
	for _, r := range all {
		switch r.Type {
		case "aws:apigateway/usagePlan:UsagePlan", "aws:apigateway/domainName:DomainName",
			"aws:apigatewayv2/domainName:DomainName", "aws:wafv2/webAclAssociation:WebAclAssociation":
			// Infrastructure-wide coarse disqualifier — same reasoning as
			// Terraform's apiGatewayInfraWideAdvancedFeatureTypes.
			return nil
		}
	}

	// lambdaIdentity indexes every Lambda's real resolved id (== its
	// function name, confirmed the same way model.Resource.ResourceID's
	// doc comment establishes for Terraform state) and ARN back to its URN.
	lambdaIdentity := map[string]string{}
	apiIdentity := map[string]string{} // real resolved API id -> API URN
	for _, r := range all {
		if !r.Custom {
			continue
		}
		switch r.Type {
		case "aws:lambda/function:Function":
			if id := pulumiOutputString(r, "id"); id != "" {
				lambdaIdentity[id] = r.URN
			}
			if arn := pulumiOutputString(r, "arn"); arn != "" {
				lambdaIdentity[arn] = r.URN
			}
		case "aws:apigateway/restApi:RestApi", "aws:apigatewayv2/api:Api":
			if id := pulumiOutputString(r, "id"); id != "" {
				apiIdentity[id] = r.URN
			}
		}
	}

	disqualified := map[string]bool{}
	lambdaTarget := map[string]string{} // API URN -> Lambda URN

	recordLambda := func(apiURN, lambdaURN string) {
		if disqualified[apiURN] {
			return
		}
		if existing, ok := lambdaTarget[apiURN]; ok && existing != lambdaURN {
			disqualified[apiURN] = true
			delete(lambdaTarget, apiURN)
			return
		}
		lambdaTarget[apiURN] = lambdaURN
	}

	lambdaURNForARNSubstring := func(uri string) (string, bool) {
		for arn, urn := range lambdaIdentity {
			if strings.Contains(arn, "arn:") && strings.Contains(uri, arn) {
				return urn, true
			}
		}
		return "", false
	}

	for _, r := range all {
		if !r.Custom {
			continue
		}
		switch r.Type {
		case "aws:apigatewayv2/authorizer:Authorizer":
			if apiURN, ok := apiIdentity[pulumiString(r.Inputs, "apiId")]; ok {
				disqualified[apiURN] = true
			}
		case "aws:apigateway/authorizer:Authorizer":
			if apiURN, ok := apiIdentity[pulumiString(r.Inputs, "restApi")]; ok {
				disqualified[apiURN] = true
			}
		// A declared request limit: a Function URL has none.
		case "aws:apigatewayv2/stage:Stage":
			limited := pulumiThrottles(pulumiNestedMap(r.Inputs, "defaultRouteSettings"))
			for _, route := range pulumiMapList(r.Inputs, "routeSettings") {
				limited = limited || pulumiThrottles(route)
			}
			if apiURN, ok := apiIdentity[pulumiString(r.Inputs, "apiId")]; ok && limited {
				disqualified[apiURN] = true
			}
		case "aws:apigateway/methodSettings:MethodSettings":
			if apiURN, ok := apiIdentity[pulumiString(r.Inputs, "restApi")]; ok && pulumiThrottles(pulumiNestedMap(r.Inputs, "settings")) {
				disqualified[apiURN] = true
			}
		case "aws:apigatewayv2/route:Route":
			apiURN, ok := apiIdentity[pulumiString(r.Inputs, "apiId")]
			if !ok {
				continue
			}
			auth := pulumiString(r.Inputs, "authorizationType")
			if !strings.EqualFold(strings.TrimSpace(auth), "NONE") && strings.TrimSpace(auth) != "" {
				disqualified[apiURN] = true
			}
		case "aws:apigateway/method:Method":
			apiURN, ok := apiIdentity[pulumiString(r.Inputs, "restApi")]
			if !ok {
				continue
			}
			auth := pulumiString(r.Inputs, "authorization")
			if !strings.EqualFold(strings.TrimSpace(auth), "NONE") && strings.TrimSpace(auth) != "" {
				disqualified[apiURN] = true
			}
		case "aws:apigatewayv2/integration:Integration":
			apiURN, ok := apiIdentity[pulumiString(r.Inputs, "apiId")]
			if !ok {
				continue
			}
			integrationType := pulumiString(r.Inputs, "integrationType")
			if !strings.EqualFold(integrationType, "AWS_PROXY") {
				disqualified[apiURN] = true
				continue
			}
			lambdaURN, ok := lambdaURNForARNSubstring(pulumiString(r.Inputs, "integrationUri"))
			if !ok {
				disqualified[apiURN] = true
				continue
			}
			recordLambda(apiURN, lambdaURN)
		case "aws:apigateway/integration:Integration":
			apiURN, ok := apiIdentity[pulumiString(r.Inputs, "restApi")]
			if !ok {
				continue
			}
			integrationType := pulumiString(r.Inputs, "type")
			if !strings.EqualFold(integrationType, "AWS_PROXY") {
				disqualified[apiURN] = true
				continue
			}
			lambdaURN, ok := lambdaURNForARNSubstring(pulumiString(r.Inputs, "uri"))
			if !ok {
				disqualified[apiURN] = true
				continue
			}
			recordLambda(apiURN, lambdaURN)
		}
	}

	permittedForLambda := map[string]bool{} // "apiURN|lambdaURN" pairs granted a real permission
	for _, r := range all {
		if !r.Custom || r.Type != "aws:lambda/permission:Permission" {
			continue
		}
		if principal := pulumiString(r.Inputs, "principal"); principal != "apigateway.amazonaws.com" {
			continue
		}
		// aws.lambda.Permission's real Pulumi SDK input is named "function"
		// (not "functionName" like Terraform's function_name) — the Pulumi
		// AWS provider's own established renaming for this one resource,
		// per the provider's public API reference; not verified against a
		// live `pulumi stack export` in this session the way every
		// Terraform/CloudFormation attribute name above was against a real
		// plan/template, so double-check this specific name if this rule
		// stays silent on real Pulumi input that looks like it should match.
		functionRef := pulumiString(r.Inputs, "function")
		lambdaURN, ok := lambdaIdentity[functionRef]
		if !ok {
			continue
		}
		sourceArn := pulumiString(r.Inputs, "sourceArn")
		for id, apiURN := range apiIdentity {
			if strings.Contains(sourceArn, id) {
				permittedForLambda[apiURN+"|"+lambdaURN] = true
			}
		}
	}

	out := map[string]string{}
	for apiURN, lambdaURN := range lambdaTarget {
		if disqualified[apiURN] || !permittedForLambda[apiURN+"|"+lambdaURN] {
			continue
		}
		for _, r := range all {
			if r.URN == lambdaURN {
				if name := pulumiOutputString(r, "id"); name != "" {
					out[apiURN] = name
				}
				break
			}
		}
	}
	return out
}

// convertPulumiResource maps one Pulumi resource (identified by its AWS
// classic provider type token, e.g. "aws:ec2/instance:Instance") to
// model.Resource, covering the same resource families the other converters
// do. Unrecognized types return nil and are skipped.
func convertPulumiResource(res pulumiResource, crossRefs pulumiCrossRefIndex) *model.Resource {
	name := pulumiResourceName(res.URN)
	inputs := res.Inputs

	switch res.Type {
	// rootBlockDevice/ebsBlockDevices mirror Terraform's root_block_device/
	// ebs_block_device read (parser.go's "aws_instance" case) -- confirmed
	// against the real pulumi-aws schema (aws:ec2/InstanceRootBlockDevice
	// and aws:ec2/InstanceEbsBlockDevice both carry volumeSize/volumeType/
	// iops/throughput, the same fields Terraform's identical blocks
	// expose). rootBlockDevice's real values go directly on this
	// resource's own SizeGB/VolumeType/IOPS/Throughput (AWS bills exactly
	// one root volume per instance); each ebsBlockDevices entry becomes
	// its own "ebs" Children resource, same "implicit AWS-billed
	// sub-resource" pattern this file's own vpnConnection transit_gateway
	// attachment child already uses. Previously left entirely unread, so
	// any real Pulumi-declared instance with an explicit root or extra
	// data volume had that whole real storage cost silently dropped to
	// $0.
	// aws:ec2/spotInstanceRequest:SpotInstanceRequest is aws:ec2/instance's
	// always-Spot sibling (same instance schema) — see parser.go's
	// aws_spot_instance_request case.
	case "aws:ec2/instance:Instance", "aws:ec2/spotInstanceRequest:SpotInstanceRequest":
		publicIPv4 := pulumiBool(inputs, "associatePublicIpAddress")
		// An associated Elastic IP releases the auto-assigned public IPv4
		// (see pulumiCrossRefIndex.eipAssociatedInstanceIDs) — one address,
		// one charge, kept on the eip resource.
		if crossRefs.eipAssociatedInstanceIDs[pulumiOutputString(res, "id")] {
			publicIPv4 = false
		}
		r := &model.Resource{
			Type:         "ec2",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceType"),
			Tenancy:      pulumiString(inputs, "tenancy"),
			PublicIPv4:   publicIPv4,
			// instanceState is a computed output ("running"/"stopped"/...),
			// never an input -- a stopped instance bills $0 for compute, see
			// model.Resource.EC2Stopped and parser.go's ec2StateStopped.
			EC2Stopped: ec2StateStopped(pulumiOutputString(res, "instanceState")),
			// instanceMarketOptions { marketType = "spot" } makes a plain
			// instance Spot-market; spotInstanceRequest is always Spot. See
			// model.Resource.SpotMarket.
			SpotMarket: res.Type == "aws:ec2/spotInstanceRequest:SpotInstanceRequest" ||
				strings.EqualFold(pulumiString(pulumiNestedMap(inputs, "instanceMarketOptions"), "marketType"), "spot"),
		}
		// A stack's state keeps no aws.ec2.getAmi result, so only a public
		// SSM parameter ("resolve:ssm:...") says which OS the AMI is (see
		// ami_platform.go); anything else is assumed Linux, disclosed.
		r.ImageID = pulumiString(inputs, "ami")
		r.OSAssumed = r.ImageID == ""
		if root := pulumiNestedMap(inputs, "rootBlockDevice"); root != nil {
			volumeType := pulumiString(root, "volumeType")
			r.SizeGB = pulumiInt(root, "volumeSize")
			r.VolumeType = volumeType
			r.IOPS = pulumiInt(root, "iops")
			r.Throughput = pulumiFloat(root, "throughput")
		}
		for i, ebd := range pulumiMapList(inputs, "ebsBlockDevices") {
			volumeType := pulumiString(ebd, "volumeType")
			childName := name + "-ebs-" + strconv.Itoa(i)
			if deviceName := pulumiString(ebd, "deviceName"); deviceName != "" {
				childName = name + " (" + deviceName + ")"
			}
			r.Children = append(r.Children, model.Resource{
				Type:       "ebs",
				Name:       childName,
				SizeGB:     pulumiInt(ebd, "volumeSize"),
				VolumeType: volumeType,
				IOPS:       pulumiInt(ebd, "iops"),
				Throughput: pulumiFloat(ebd, "throughput"),
			})
		}
		return r
	// aws:ec2/spotFleetRequest:SpotFleetRequest / aws:ec2/fleet:Fleet — the
	// Pulumi equivalents of Terraform's aws_spot_fleet_request / aws_ec2_fleet
	// (see that case in parser.go): one "ec2" node when every launch spec
	// resolves to a single instance type, else "ec2_fleet_unresolved" →
	// [Not available] instead of a silent $0.
	case "aws:ec2/spotFleetRequest:SpotFleetRequest", "aws:ec2/fleet:Fleet":
		spot := true
		capacity := pulumiInt(inputs, "targetCapacity")
		if res.Type == "aws:ec2/fleet:Fleet" {
			if tcs := pulumiNestedMap(inputs, "targetCapacitySpecification"); tcs != nil {
				capacity = pulumiInt(tcs, "totalTargetCapacity")
				spot = !strings.EqualFold(pulumiString(tcs, "defaultTargetCapacityType"), "on-demand")
			}
		}
		fleetTypes := map[string]bool{}
		for _, ls := range pulumiMapList(inputs, "launchSpecifications") {
			if it := pulumiString(ls, "instanceType"); it != "" {
				fleetTypes[strings.ToLower(it)] = true
			}
		}
		for _, ltc := range pulumiMapList(inputs, "launchTemplateConfigs") {
			overrides := pulumiMapList(ltc, "overrides")
			for _, ov := range overrides {
				if it := pulumiString(ov, "instanceType"); it != "" {
					fleetTypes[strings.ToLower(it)] = true
				}
			}
			if len(overrides) == 0 {
				if lts := pulumiNestedMap(ltc, "launchTemplateSpecification"); lts != nil {
					if it := crossRefs.launchTemplateByID[pulumiString(lts, "id")]; it != "" {
						fleetTypes[strings.ToLower(it)] = true
					} else if it := crossRefs.launchTemplateByName[pulumiString(lts, "name")]; it != "" {
						fleetTypes[strings.ToLower(it)] = true
					}
				}
			}
		}
		fleetType := ""
		if len(fleetTypes) == 1 {
			for t := range fleetTypes {
				fleetType = t
			}
		}
		fleetResourceType := "ec2"
		if fleetType == "" {
			fleetResourceType = "ec2_fleet_unresolved"
		}
		r := &model.Resource{Type: fleetResourceType, Name: name, InstanceType: fleetType, SpotMarket: spot}
		if capacity > 0 {
			r.Count = capacity
		}
		return r
	case "aws:ebs/volume:Volume":
		volumeType := pulumiString(inputs, "type")
		return &model.Resource{
			Type:       "ebs",
			Name:       name,
			SizeGB:     pulumiInt(inputs, "size"),
			VolumeType: volumeType,
			IOPS:       pulumiInt(inputs, "iops"),
			Throughput: pulumiFloat(inputs, "throughput"),
		}
	// aws:s3/bucketReplicationConfig:BucketReplicationConfig mirrors
	// aws_s3_bucket_replication_configuration (pkg/parser/parser.go) — had
	// no case at all before this fix, so a real Pulumi-declared bucket
	// replication config was invisible to this tool entirely, not just
	// unpriced. See model.Resource.S3ReplicationEnabled's doc comment for
	// the real RTC surcharge this enables.
	case "aws:s3/bucketReplicationConfig:BucketReplicationConfig":
		replicationEnabled := false
		rtcEnabled := false
		for _, rule := range pulumiMapList(inputs, "rules") {
			if strings.EqualFold(pulumiString(rule, "status"), "Enabled") {
				replicationEnabled = true
			}
			destination := pulumiNestedMap(rule, "destination")
			replicationTime := pulumiNestedMap(destination, "replicationTime")
			if strings.EqualFold(pulumiString(replicationTime, "status"), "Enabled") {
				rtcEnabled = true
			}
		}
		return &model.Resource{
			Type:                            "s3_bucket_replication",
			Name:                            name,
			S3ReplicationEnabled:            replicationEnabled,
			S3ReplicationTimeControlEnabled: rtcEnabled,
		}
	case "aws:s3/bucket:Bucket", "aws:s3/bucketV2:BucketV2":
		// lifecycleRules is the classic aws:s3/bucket:Bucket resource's
		// inline way of declaring a lifecycle policy (mirrors Terraform's
		// deprecated inline lifecycle_rule block on aws_s3_bucket -- see
		// parser.go's aws_s3_bucket case). The newer split form (a BucketV2
		// paired with a separate aws:s3/bucketLifecycleConfigurationV2:
		// BucketLifecycleConfigurationV2 resource, mirroring Terraform's
		// aws_s3_bucket_lifecycle_configuration) is resolved via
		// crossRefs.s3BucketLifecycleConfigured, keyed by this bucket's own
		// candidate identifiers -- see that field's doc comment.
		hasLifecycle := len(pulumiMapList(inputs, "lifecycleRules")) > 0
		if !hasLifecycle {
			selfRefs := []string{pulumiString(inputs, "bucket"), pulumiOutputString(res, "bucket"), pulumiOutputString(res, "id")}
			for _, ref := range selfRefs {
				if ref != "" && crossRefs.s3BucketLifecycleConfigured[ref] {
					hasLifecycle = true
					break
				}
			}
		}
		return &model.Resource{Type: "s3_bucket", Name: name, LifecycleConfigured: hasLifecycle}
	case "aws:efs/fileSystem:FileSystem":
		return &model.Resource{
			Type:                          "efs_file_system",
			Name:                          name,
			EFSOneZone:                    pulumiString(inputs, "availabilityZoneName") != "",
			EFSThroughputMode:             pulumiString(inputs, "throughputMode"),
			EFSProvisionedThroughputMibps: pulumiFloat(inputs, "provisionedThroughputInMibps"),
		}
	case "aws:rds/instance:Instance":
		engine := pulumiString(inputs, "engine")
		volumeType := pulumiString(inputs, "storageType")
		allocatedStorage := pulumiInt(inputs, "allocatedStorage")
		licenseModel := pulumiString(inputs, "licenseModel")
		engineVersion := pulumiString(inputs, "engineVersion")
		esDisabled := extendedSupportDisabled(pulumiString(inputs, "engineLifecycleSupport"))
		iops := pulumiInt(inputs, "iops")
		throughput := pulumiFloat(inputs, "storageThroughput")
		// A read replica (replicateSourceDb input) provisions its own full
		// copy of the source's storage and is billed the source's real
		// per-engine rate, but the idiomatic replica declaration omits
		// allocatedStorage/engine/storageType/iops — inherit them from the
		// source (see pulumiCrossRefIndex.rdsInstanceSourceAttrs).
		if source := pulumiString(inputs, "replicateSourceDb"); source != "" {
			if a, ok := crossRefs.rdsInstanceSourceAttrs[source]; ok {
				if engine == "" {
					engine = a.engine
				}
				if licenseModel == "" {
					licenseModel = a.licenseModel
				}
				if engineVersion == "" {
					engineVersion = a.engineVersion
					esDisabled = esDisabled || a.esDisabled
				}
				if volumeType == "" {
					volumeType = a.volumeType
				}
				if allocatedStorage == 0 {
					allocatedStorage = a.sizeGB
					if iops == 0 {
						iops = a.rawIOPS
					}
					if throughput == 0 {
						throughput = a.rawThroughput
					}
				}
			}
		}
		return &model.Resource{
			Type:         "rds",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceClass"),
			SizeGB:       allocatedStorage,
			VolumeType:   volumeType,
			IOPS:         iops,
			Throughput:   throughput,
			MultiAZ:      pulumiBool(inputs, "multiAz"),
			BackupDays:   pulumiBackupRetentionDays(inputs),
			// Engine/LicenseModel: see parser.go's "aws_db_instance" case --
			// same real per-engine/edition Multi-AZ premium lookup.
			Engine:                    engine,
			LicenseModel:              licenseModel,
			DBEngineVersion:           engineVersion,
			DBExtendedSupportDisabled: esDisabled,
			// A cross-region replica's replicateSourceDb is a full ARN, so
			// rdsInstanceSourceAttrs never resolved above -- see parser.go's
			// "aws_db_instance" case.
			RDSCrossRegionReplicaUnpriced: allocatedStorage == 0 &&
				strings.HasPrefix(pulumiString(inputs, "replicateSourceDb"), "arn:"),
		}
	case "aws:rds/cluster:Cluster":
		// engineMode/scalingConfiguration.minCapacity: Aurora Serverless v1's
		// declared capacity — see pkg/parser/parser.go's aws_rds_cluster case
		// for the equivalent Terraform read. backupRetentionPeriod mirrors
		// that same Terraform case's backup_retention_period read.
		// engine/storageType mirror that same Terraform case too — storageType
		// is a real aws:rds/cluster:Cluster input ("aurora" | "aurora-iopt1"
		// for Aurora), read only by the Aurora cluster-storage surcharge in
		// prices.go's "rds_cluster" case for the I/O-Optimized premium.
		cluster := &model.Resource{
			Type:                      "rds_cluster",
			Name:                      name,
			EngineMode:                pulumiString(inputs, "engineMode"),
			MinCapacity:               pulumiFloat(pulumiNestedMap(inputs, "scalingConfiguration"), "minCapacity"),
			BackupDays:                pulumiBackupRetentionDays(inputs),
			Engine:                    pulumiString(inputs, "engine"),
			VolumeType:                pulumiString(inputs, "storageType"),
			DBEngineVersion:           pulumiString(inputs, "engineVersion"),
			DBExtendedSupportDisabled: extendedSupportDisabled(pulumiString(inputs, "engineLifecycleSupport")),
		}
		// dbClusterInstanceClass present => non-Aurora "Multi-AZ DB cluster"
		// (see parser.go's aws_rds_cluster case + prices.go's multiAZDBCluster).
		if instanceClass := pulumiString(inputs, "dbClusterInstanceClass"); instanceClass != "" {
			allocated := pulumiInt(inputs, "allocatedStorage")
			cluster.InstanceType = instanceClass
			cluster.SizeGB = allocated
			cluster.IOPS = pulumiInt(inputs, "iops")
			cluster.Throughput = pulumiFloat(inputs, "storageThroughput")
			cluster.MultiAZ = true
		}
		return cluster
	// aws:rds/clusterInstance:ClusterInstance is Aurora's actual per-node
	// compute resource — aws:rds/cluster:Cluster above is just the cluster's
	// storage/backup metadata — same gap as the Terraform/CloudFormation
	// converters had for the equivalent resource (see parser.go's
	// aws_rds_cluster_instance case).
	case "aws:rds/clusterInstance:ClusterInstance":
		r := &model.Resource{
			Type:            "rds_cluster_instance",
			Name:            name,
			InstanceType:    pulumiString(inputs, "instanceClass"),
			Engine:          pulumiString(inputs, "engine"),
			DBEngineVersion: pulumiString(inputs, "engineVersion"),
		}
		// Aurora Serverless v2's real min ACU floor lives on the separate
		// aws:rds/cluster:Cluster resource this instance belongs to (see
		// pulumiCrossRefIndex.rdsClusterServerlessACU's doc comment) --
		// resolved here when possible; pkg/cost falls back to its assumed
		// 0.5 ACU floor when MinCapacity is left at 0.
		if clusterID := pulumiString(inputs, "clusterIdentifier"); clusterID != "" {
			if strings.EqualFold(r.InstanceType, "db.serverless") {
				if acu, ok := crossRefs.rdsClusterServerlessACU[clusterID]; ok {
					r.MinCapacity = acu
				}
			}
			// Aurora I/O-Optimized (owning cluster's storageType
			// "aurora-iopt1") — a +30% per-instance compute rate.
			if storageType, ok := crossRefs.rdsClusterStorageType[clusterID]; ok {
				r.ClusterStorageType = storageType
			}
			if a, ok := crossRefs.rdsClusterEngine[clusterID]; ok {
				if r.Engine == "" {
					r.Engine = a.engine
				}
				if r.DBEngineVersion == "" {
					r.DBEngineVersion = a.version
				}
				r.DBExtendedSupportDisabled = a.esDisabled
			}
		}
		return r
	// aws:dynamodb/table:Table mirrors the Terraform aws_dynamodb_table read
	// (pkg/parser/parser.go) field-for-field — Pulumi's aws provider is
	// generated from the Terraform one, just camelCased, including
	// replicas' "no independent capacity of its own" shape.
	case "aws:dynamodb/table:Table":
		gsiRCU, gsiWCU := pulumiDynamoGSICapacity(inputs)
		return &model.Resource{
			Type:                   "dynamodb_table",
			Name:                   name,
			DynamoMode:             terraformDynamoMode(pulumiString(inputs, "billingMode")),
			DynamoRCU:              pulumiInt(inputs, "readCapacity"),
			DynamoWCU:              pulumiInt(inputs, "writeCapacity"),
			DynamoGSIRCU:           gsiRCU,
			DynamoGSIWCU:           gsiWCU,
			TableClass:             pulumiString(inputs, "tableClass"),
			DynamoReplicaCount:     len(pulumiMapList(inputs, "replicas")),
			DynamoDBStreamEnabled:  pulumiBool(inputs, "streamEnabled"),
			DynamoDBStreamViewType: pulumiString(inputs, "streamViewType"),
		}
	// aws:verifiedaccess/endpoint:Endpoint mirrors the Terraform
	// aws_verifiedaccess_endpoint read (pkg/parser/parser.go) — see its
	// comment for the real AWS rate split. The token is in the
	// "verifiedaccess" module, not "ec2" — the earlier
	// "aws:ec2/verifiedAccessEndpoint:VerifiedAccessEndpoint" spelling
	// never matched a real pulumi-aws resource, so a Pulumi-declared
	// Verified Access endpoint was silently priced at $0.
	case "aws:verifiedaccess/endpoint:Endpoint":
		resourceType := "verifiedaccess_endpoint"
		if strings.EqualFold(pulumiString(inputs, "endpointType"), "cidr") {
			resourceType = "verifiedaccess_endpoint_non_http"
		}
		return &model.Resource{Type: resourceType, Name: name}
	// aws:vpclattice/service:Service mirrors the Terraform
	// aws_vpclattice_service read (pkg/parser/parser.go) — flat per-hour,
	// no priced attribute.
	case "aws:vpclattice/service:Service":
		return &model.Resource{Type: "vpclattice_service", Name: name}
	// aws:amp/scraper:Scraper mirrors the Terraform aws_prometheus_scraper
	// read (pkg/parser/parser.go) — flat per-hour, no priced attribute.
	case "aws:amp/scraper:Scraper":
		return &model.Resource{Type: "prometheus_scraper", Name: name}
	// aws:datasync/task:Task mirrors the Terraform aws_datasync_task read
	// (pkg/parser/parser.go), including taskMode.
	case "aws:datasync/task:Task":
		return &model.Resource{
			Type:             "datasync_task",
			Name:             name,
			DataSyncTaskMode: pulumiString(inputs, "taskMode"),
		}
	// aws:kinesis/videoStream:VideoStream mirrors the Terraform
	// aws_kinesis_video_stream read (pkg/parser/parser.go). The token is in
	// the "kinesis" module as "videoStream" — the earlier
	// "aws:kinesisvideo/stream:Stream" spelling never matched a real
	// pulumi-aws resource.
	case "aws:kinesis/videoStream:VideoStream":
		return &model.Resource{
			Type:                       "kinesis_video_stream",
			Name:                       name,
			KinesisVideoStreamName:     pulumiString(inputs, "name"),
			KinesisVideoRetentionHours: pulumiInt(inputs, "dataRetentionInHours"),
		}
	// aws:dsql/cluster:Cluster mirrors the Terraform aws_dsql_cluster read
	// (pkg/parser/parser.go) — no capacity attribute to read.
	case "aws:dsql/cluster:Cluster":
		return &model.Resource{Type: "aurora_dsql_cluster", Name: name}
	// aws:sfn/stateMachine:StateMachine mirrors the Terraform
	// aws_sfn_state_machine read (pkg/parser/parser.go) — Pulumi's aws
	// provider is generated from the Terraform one, so "type" is the same
	// input name.
	case "aws:sfn/stateMachine:StateMachine":
		return &model.Resource{
			Type:              "step_functions",
			Name:              name,
			StepFunctionsType: pulumiString(inputs, "type"),
		}
	// aws:cloudwatch/logGroup:LogGroup mirrors the Terraform
	// aws_cloudwatch_log_group read (pkg/parser/parser.go) —
	// "logGroupClass" is the same Terraform-generated input name as
	// "log_group_class".
	case "aws:cloudwatch/logGroup:LogGroup":
		return &model.Resource{
			Type:                            "cloudwatch_log_group",
			Name:                            name,
			CloudWatchLogGroupClass:         pulumiString(inputs, "logGroupClass"),
			CloudWatchLogGroupRetentionDays: pulumiInt(inputs, "retentionInDays"),
		}
	// aws:cloudwatch/metricAlarm:MetricAlarm mirrors the Terraform
	// aws_cloudwatch_metric_alarm read (pkg/parser/parser.go) — Pulumi's
	// aws provider is generated from the Terraform one, so "period" is
	// the same input name.
	case "aws:cloudwatch/metricAlarm:MetricAlarm":
		period := pulumiInt(inputs, "period")
		return &model.Resource{
			Type:                          "cloudwatch_alarm",
			Name:                          name,
			CloudWatchAlarmHighResolution: period > 0 && period < 60,
		}
	// aws:cloudwatch/compositeAlarm:CompositeAlarm mirrors the Terraform
	// aws_cloudwatch_composite_alarm read (pkg/parser/parser.go) — no
	// period/resolution input exists in either real schema.
	case "aws:cloudwatch/compositeAlarm:CompositeAlarm":
		return &model.Resource{Type: "cloudwatch_composite_alarm", Name: name}
	// nodeType/engine mirror Terraform's node_type/engine naming (Pulumi's
	// aws provider is generated from the Terraform one, not CloudFormation)
	// — the node-COUNT input differs (numCacheNodes vs numCacheClusters),
	// res.Type disambiguates which. Mirrors the Terraform
	// aws_elasticache_cluster/aws_elasticache_replication_group read
	// (pkg/parser/parser.go), including engine defaulting to "redis".
	case "aws:elasticache/cluster:Cluster", "aws:elasticache/replicationGroup:ReplicationGroup":
		engine := strings.ToLower(pulumiString(inputs, "engine"))
		if engine == "" {
			engine = "redis"
		}
		count := pulumiInt(inputs, "numCacheNodes")
		if res.Type == "aws:elasticache/replicationGroup:ReplicationGroup" {
			count = pulumiInt(inputs, "numCacheClusters")
			// numNodeGroups/replicasPerNodeGroup/nodeGroupConfigurations
			// mirror aws_elasticache_replication_group's num_node_groups/
			// replicas_per_node_group/node_group_configuration
			// (pkg/parser/parser.go — see its doc comment for the real
			// per-shard formula). Without this, a cluster-mode-enabled
			// (sharded) replication group declared via Pulumi always fell
			// back to the unset numCacheClusters (0, defaulting to 1 via the
			// generic count fallback), silently under-pricing a multi-shard
			// cluster as a single node.
			if nodeGroups := pulumiInt(inputs, "numNodeGroups"); nodeGroups > 0 {
				count = nodeGroups * (1 + pulumiInt(inputs, "replicasPerNodeGroup"))
				if configs := pulumiMapList(inputs, "nodeGroupConfigurations"); len(configs) > 0 {
					count = 0
					for _, cfg := range configs {
						count += 1 + pulumiInt(cfg, "replicaCount")
					}
				}
			}
		}
		return &model.Resource{
			Type:            "elasticache_cluster",
			Name:            name,
			InstanceType:    strings.ToLower(pulumiString(inputs, "nodeType")) + "_" + engine,
			Count:           count,
			Engine:          engine,
			DBEngineVersion: pulumiString(inputs, "engineVersion"),
		}
	// aws:autoscaling/group:Group: same cross-reference launchTemplateIndex
	// resolves for Terraform (see its doc comment in parser.go) — this
	// resource's own Inputs never carry an instanceType, only a reference
	// (launchTemplate.id/.name, or the older launchConfiguration name) to a
	// separate resource that does, joined here via pulumiCrossRefIndex (see
	// its doc comment for why this is a real-id/name join, not a URN one).
	// mixed_instances_policy's launch template override isn't resolved,
	// same documented gap as Terraform's equivalent case.
	case "aws:autoscaling/group:Group":
		instanceType := ""
		var blockDevices []blockDeviceSpec
		if lt := pulumiNestedMap(inputs, "launchTemplate"); lt != nil {
			if id := pulumiString(lt, "id"); id != "" {
				instanceType = crossRefs.launchTemplateByID[id]
				blockDevices = crossRefs.blockDevicesByLaunchTemplateID[id]
			}
			if instanceType == "" {
				if ltName := pulumiString(lt, "name"); ltName != "" {
					instanceType = crossRefs.launchTemplateByName[ltName]
					blockDevices = crossRefs.blockDevicesByLaunchTemplateName[ltName]
				}
			}
		}
		if instanceType == "" {
			if configName := pulumiString(inputs, "launchConfiguration"); configName != "" {
				instanceType = crossRefs.launchConfigByName[configName]
				blockDevices = crossRefs.blockDevicesByLaunchConfigName[configName]
			}
		}
		// Same "stay visible, unresolved, priced $0" behavior as
		// Terraform's equivalent case — see its doc comment for why this
		// is a distinct type rather than "ec2" with an empty
		// InstanceType.
		resourceType := "ec2"
		if instanceType == "" {
			resourceType = "autoscaling_group_unresolved"
		}
		r := &model.Resource{
			Type:         resourceType,
			Name:         name,
			InstanceType: instanceType,
		}
		// The launch template's AMI isn't followed here: with no getAmi
		// result in the state it couldn't say the OS anyway. Linux rate,
		// disclosed.
		r.OSAssumed = resourceType == "ec2"
		r.AutoScaled = true
		if desired := pulumiInt(inputs, "desiredCapacity"); desired > 0 {
			r.Count = desired
		} else if pulumiIsExplicitZeroInt(inputs, "desiredCapacity") {
			// desiredCapacity was explicitly declared as 0 (a deliberate
			// scale-to-zero) -- see the identical Terraform
			// aws_autoscaling_group case for why this must not fall back
			// to maxSize/minSize below.
			r.DesiredZero = true
		} else {
			r.AutoScalingMax = pulumiInt(inputs, "maxSize")
			r.AutoScalingMin = pulumiInt(inputs, "minSize")
		}
		// Round 28: same per-instance EBS volume children as the identical
		// Terraform aws_autoscaling_group fix in parser.go -- see
		// ebsChildrenFromBlockDevices' doc comment. No Region threaded
		// through, matching every other Pulumi resource in this file.
		if resourceType == "ec2" {
			r.Children = append(r.Children, ebsChildrenFromBlockDevices(blockDevices, name, "", r.Count, r.DesiredZero, r.AutoScalingMax, r.AutoScalingMin)...)
		}
		return r
	case "aws:ec2/natGateway:NatGateway":
		return &model.Resource{Type: "nat_gateway", Name: name}
	case "aws:ec2/eip:Eip":
		return &model.Resource{Type: "eip", Name: name}
	case "aws:ec2/vpc:Vpc":
		return &model.Resource{Type: "vpc", Name: name}
	// aws.lb.LoadBalancer and its long-lived alias aws.alb.LoadBalancer ship
	// with distinct __pulumiType tokens ("aws:lb/loadBalancer:LoadBalancer"
	// and "aws:alb/loadBalancer:LoadBalancer" respectively — verified in the
	// published @pulumi/aws SDK), so a stack export records whichever the
	// program used. aws.alb.* was the canonical spelling for years before
	// aws.lb.* replaced it, so many existing stacks still emit it; without
	// this label such a load balancer fell through to a $0
	// "alb_loadbalancer". pkg/iam/translate.go already maps both tokens.
	case "aws:lb/loadBalancer:LoadBalancer", "aws:alb/loadBalancer:LoadBalancer":
		typeName := "alb"
		switch strings.ToLower(pulumiString(inputs, "loadBalancerType")) {
		case "network":
			typeName = "nlb"
		case "gateway":
			typeName = "gwlb"
		}
		return &model.Resource{Type: typeName, Name: name}
	// The classic ELB's real runtime token is "aws:elb/loadBalancer:LoadBalancer"
	// (verified against the published @pulumi/aws SDK's static __pulumiType) —
	// the older "aws:elasticloadbalancing/loadBalancer:LoadBalancer" label was
	// a docs-page synonym that a stack export never actually emits, so classic
	// ELB was silently priced $0 in Pulumi. Both kept for safety.
	case "aws:elb/loadBalancer:LoadBalancer", "aws:elasticloadbalancing/loadBalancer:LoadBalancer":
		return &model.Resource{Type: "elb", Name: name}
	// origins[].originShield.enabled mirrors the Terraform
	// origin[].origin_shield.enabled read (pkg/parser/parser.go) —
	// confirmed present in the published @pulumi/aws SDK
	// (unpkg.com/@pulumi/aws@7.43.0/types/input.d.ts's
	// DistributionOriginOriginShield.enabled, no wrapper unlike CFN's
	// DistributionConfig). Previously left unread entirely here, so a real
	// Pulumi-declared distribution with Origin Shield enabled silently
	// missed that real per-request surcharge outright.
	case "aws:cloudfront/distribution:Distribution":
		originShieldEnabled := false
		for _, origin := range pulumiMapList(inputs, "origins") {
			if pulumiBool(pulumiNestedMap(origin, "originShield"), "enabled") {
				originShieldEnabled = true
				break
			}
		}
		return &model.Resource{
			Type:                          "cloudfront_distribution",
			Name:                          name,
			CloudFrontOriginShieldEnabled: originShieldEnabled,
		}
	// snapStart.applyOn mirrors the Terraform snap_start.apply_on read
	// (pkg/parser/parser.go) — confirmed present in the published
	// @pulumi/aws SDK (unpkg.com/@pulumi/aws@7.43.0/lambda/function.d.ts).
	// Previously left unread entirely here, so a real Pulumi-declared
	// function with SnapStart's Cached tier enabled silently missed that
	// real GB-second surcharge outright.
	case "aws:lambda/function:Function":
		return &model.Resource{
			Type:                     "lambda_function",
			Name:                     name,
			LambdaMemoryMB:           pulumiInt(inputs, "memorySize"),
			LambdaArchitecture:       lambdaArchitectureFrom(pulumiStringList(inputs, "architectures")),
			LambdaEphemeralStorageMB: pulumiInt(pulumiNestedMap(inputs, "ephemeralStorage"), "size"),
			LambdaSnapStartApplyOn:   pulumiString(pulumiNestedMap(inputs, "snapStart"), "applyOn"),
		}
	// aws:batch/computeEnvironment:ComputeEnvironment mirrors
	// aws_batch_compute_environment (pkg/parser/parser.go) — had no case at
	// all before this fix, so a real Pulumi-declared EC2 Batch compute
	// environment was invisible to this tool entirely. Confirmed via the
	// published @pulumi/aws SDK: computeResources.{type,instanceTypes,
	// desiredVcpus,minVcpus} are the real input names (instanceTypes
	// plural, camelCased straight off Terraform's own list-typed
	// instance_type).
	case "aws:batch/computeEnvironment:ComputeEnvironment":
		computeResources := pulumiNestedMap(inputs, "computeResources")
		envType := pulumiString(computeResources, "type")
		r := &model.Resource{
			Type:                        "batch_compute_environment",
			Name:                        name,
			BatchComputeEnvironmentType: envType,
		}
		if strings.EqualFold(envType, "EC2") {
			if it := pulumiStringListFirst(computeResources, "instanceTypes"); it != "optimal" {
				r.InstanceType = it
			}
			// min_vcpus is the billed floor, not desired_vcpus — see
			// parser.go's aws_batch_compute_environment case.
			r.MinCapacity = float64(pulumiInt(computeResources, "minVcpus"))
			if desired := pulumiInt(computeResources, "desiredVcpus"); desired > 0 {
				r.BatchDesiredVCPU = float64(desired)
			}
		}
		return r
	// aws:ecs/service:Service's real declared desiredCount and, when its
	// taskDefinition can be resolved against a Fargate-compatible
	// aws:ecs/taskDefinition:TaskDefinition (round 29 — see
	// pulumiCrossRefIndex.taskDefinitionFargateSize's doc comment), that
	// task's real cpu/memory -- mirrors parser.go's "aws_ecs_service" case,
	// including the same launchType "EC2"/"EXTERNAL" exclusion (an explicit
	// real signal the service does NOT run on Fargate even if its task
	// definition happens to be Fargate-compatible).
	case "aws:ecs/service:Service":
		r := &model.Resource{Type: "ecs_service", Name: name}
		if desired := pulumiInt(inputs, "desiredCount"); desired > 0 {
			r.Count = desired
		} else if pulumiIsExplicitZeroInt(inputs, "desiredCount") {
			r.DesiredZero = true
		}
		launchType := strings.ToLower(strings.TrimSpace(pulumiString(inputs, "launchType")))
		if launchType == "ec2" || launchType == "external" {
			r.ECSEC2LaunchType = true
		} else {
			providers := ecsCapacityProviders(getBlockList(inputs, "capacityProviderStrategies"), "capacityProvider")
			r.ECSFargateSpot = ecsUsesFargateSpot(providers)
			if size, ok := resolveTaskDefinitionFargateSize(crossRefs.taskDefinitionFargateSize, pulumiString(inputs, "taskDefinition")); ok {
				applyServiceTaskDefinitionSize(r, size, ecsServiceRunsOnFargate(launchType, providers))
			}
		}
		return r
	// aws:ecs/taskDefinition:TaskDefinition's real cpu/memory only mean
	// Fargate pricing when requiresCompatibilities is unambiguously
	// exactly ["FARGATE"] -- same reasoning as parser.go's
	// buildTaskDefinitionFargateIndex doc comment. Already resolved by (and
	// priced through) some aws:ecs/service:Service in this same stack
	// export -- see pulumiCrossRefIndex.referencedFargateTaskDefinitions'
	// doc comment for why pricing this standalone resource too would
	// double-count the same running Fargate compute (same "_referenced"
	// sentinel-type mechanism as parser.go's "aws_ecs_task_definition"
	// case).
	case "aws:ecs/taskDefinition:TaskDefinition":
		r := &model.Resource{Type: "ecs_task_definition", Name: name}
		compat := pulumiStringList(inputs, "requiresCompatibilities")
		if len(compat) == 1 && strings.EqualFold(compat[0], "FARGATE") {
			if cpuUnits := pulumiNumericString(inputs, "cpu"); cpuUnits > 0 {
				r.PodVCPU = cpuUnits / 1024
			}
			if memoryMB := pulumiNumericString(inputs, "memory"); memoryMB > 0 {
				r.PodMemoryGB = memoryMB / 1024
			}
			r.SizeGB = int(pulumiFloat(pulumiNestedMap(inputs, "ephemeralStorage"), "sizeInGib"))
			runtimePlatform := pulumiNestedMap(inputs, "runtimePlatform")
			r.ECSCPUArchitecture = pulumiString(runtimePlatform, "cpuArchitecture")
			r.ECSOperatingSystemFamily = pulumiString(runtimePlatform, "operatingSystemFamily")
		} else if ecsCompatExcludesFargate(compat) {
			r.ECSEC2LaunchType = true
		}
		family := pulumiString(inputs, "family")
		arn := pulumiOutputString(res, "arn")
		if crossRefs.referencedFargateTaskDefinitions[family] || crossRefs.referencedFargateTaskDefinitions[arn] {
			r.Type = "ecs_task_definition_referenced"
		}
		return r
	// upgradePolicy.supportType/computeConfig.enabled mirror
	// aws_eks_cluster's upgrade_policy.support_type/compute_config.enabled
	// (pkg/parser/parser.go) — confirmed present in the published
	// @pulumi/aws SDK (unpkg.com/@pulumi/aws@7.43.0/types/{input,output}.d.ts,
	// ClusterUpgradePolicy.supportType/ClusterComputeConfig.enabled).
	// Previously left unread entirely here, so a real Pulumi-declared EKS
	// cluster with Extended Support enabled silently missed that surcharge
	// outright — see model.Resource.EKSUpgradePolicySupportType's doc
	// comment for why support_type is read literally, not inferred from
	// version.
	case "aws:eks/cluster:Cluster":
		return &model.Resource{
			Type:                        "eks_cluster",
			Name:                        name,
			EKSUpgradePolicySupportType: pulumiString(pulumiNestedMap(inputs, "upgradePolicy"), "supportType"),
			EKSAutoModeEnabled:          pulumiBool(pulumiNestedMap(inputs, "computeConfig"), "enabled"),
		}
	// aws:eks/capability:Capability mirrors aws_eks_capability
	// (pkg/parser/parser.go) — confirmed real via the published @pulumi/aws
	// SDK (unpkg.com/@pulumi/aws@7.43.0/eks/capability.d.ts, __pulumiType
	// "aws:eks/capability:Capability"), same "type" (ACK/KRO/ARGOCD) input
	// Terraform's case already reads. Had no case at all before this fix —
	// a real Pulumi-declared EKS Capability was invisible to this tool
	// entirely. No cross-reference to the owning cluster needed.
	case "aws:eks/capability:Capability":
		return &model.Resource{
			Type:           "eks_capability",
			Name:           name,
			CapabilityType: pulumiString(inputs, "type"),
		}
	// aws:eks/fargateProfile:FargateProfile: same "no per-pod cpu/memory to
	// read, priced via the assumed Fargate baseline" reasoning as
	// aws_eks_fargate_profile in parser.go (see its doc comment).
	case "aws:eks/fargateProfile:FargateProfile":
		return &model.Resource{Type: "eks_fargate_profile", Name: name}
	// aws:eks/nodeGroup:NodeGroup: round 25 -- mirrors aws_eks_node_group's
	// launchTemplate cross-reference in parser.go (see its doc comment for
	// why this is a real, needed cross-reference despite this case's former
	// assumption otherwise); launchTemplate.id/.name confirmed against the
	// real @pulumi/aws SDK source (nodeGroup.ts's NodeGroupLaunchTemplate
	// type), same shape as aws:autoscaling/group:Group's above.
	case "aws:eks/nodeGroup:NodeGroup":
		scalingConfig := pulumiNestedMap(inputs, "scalingConfig")
		instanceType := pulumiStringListFirst(inputs, "instanceTypes")
		// blockDevices is looked up independent of whether instanceType
		// above already resolved from instanceTypes -- see the identical
		// Terraform aws_eks_node_group case's doc comment for why a real
		// node group can declare instanceTypes directly AND still reference
		// a launchTemplate purely for its blockDeviceMappings/other config.
		var blockDevices []blockDeviceSpec
		if lt := pulumiNestedMap(inputs, "launchTemplate"); lt != nil {
			if id := pulumiString(lt, "id"); id != "" {
				blockDevices = crossRefs.blockDevicesByLaunchTemplateID[id]
				if instanceType == "" {
					instanceType = crossRefs.launchTemplateByID[id]
				}
			}
			if len(blockDevices) == 0 {
				if ltName := pulumiString(lt, "name"); ltName != "" {
					blockDevices = crossRefs.blockDevicesByLaunchTemplateName[ltName]
					if instanceType == "" {
						instanceType = crossRefs.launchTemplateByName[ltName]
					}
				}
			}
		}
		r := &model.Resource{
			Type:         "ec2",
			Name:         name,
			InstanceType: instanceType,
			// capacityType "SPOT" (vs "ON_DEMAND"/"CAPACITY_BLOCK") — see
			// model.Resource.SpotMarket.
			SpotMarket: strings.EqualFold(pulumiString(inputs, "capacityType"), "SPOT"),
		}
		setEKSNodeGroupOS(r, pulumiString(inputs, "amiType"), "")
		r.AutoScaled = true
		if desired := pulumiInt(scalingConfig, "desiredSize"); desired > 0 {
			r.Count = desired
		} else if pulumiIsExplicitZeroInt(scalingConfig, "desiredSize") {
			// desiredSize was explicitly declared as 0 (a deliberate
			// scale-to-zero node group) -- see the Terraform
			// aws_autoscaling_group case for why this must not fall back
			// to maxSize/minSize below.
			r.DesiredZero = true
		} else {
			r.AutoScalingMax = pulumiInt(scalingConfig, "maxSize")
			r.AutoScalingMin = pulumiInt(scalingConfig, "minSize")
		}
		// Round 28: same per-instance EBS volume children as the identical
		// Terraform aws_eks_node_group fix in parser.go -- see
		// ebsChildrenFromBlockDevices' doc comment.
		r.Children = append(r.Children, ebsChildrenFromBlockDevices(blockDevices, name, "", r.Count, r.DesiredZero, r.AutoScalingMax, r.AutoScalingMin)...)
		return r
	// Same gap the Terraform/CloudFormation parsers had (see parser.go and
	// cloudformation.go's equivalent blocks) — these were documented as
	// supported (README's "Supported AWS resources") but missing here, so
	// "default: return nil" dropped them from the model entirely. Type
	// tokens below follow the Pulumi AWS provider's standard
	// "aws:<module>/<resource>:<ResourceName>" convention but, unlike the
	// Terraform/CloudFormation additions, weren't checked against a real
	// `pulumi stack export` in this pass — verify against one before
	// relying on this list being complete or exact.
	// name mirrors the Terraform aws_sqs_queue read (pkg/parser/parser.go)
	// — see model.Resource.SQSQueueName's doc comment. fifoQueue mirrors
	// that same case's fifo_queue read.
	case "aws:sqs/queue:Queue":
		queueType := "sqs"
		if pulumiBool(inputs, "fifoQueue") {
			queueType = "sqs_fifo"
		}
		return &model.Resource{Type: queueType, Name: name, SQSQueueName: pulumiString(inputs, "name")}
	// name mirrors the Terraform aws_sns_topic read (pkg/parser/parser.go)
	// — see model.Resource.SNSTopicName's doc comment. fifoTopic (confirmed
	// against the real @pulumi/aws SDK source, topic.ts) mirrors that same
	// case's fifo_topic read — round 24's real, separate, cheaper FIFO SNS
	// rate.
	case "aws:sns/topic:Topic":
		topicType := "sns"
		if pulumiBool(inputs, "fifoTopic") {
			topicType = "sns_fifo"
		}
		return &model.Resource{Type: topicType, Name: name, SNSTopicName: pulumiString(inputs, "name")}
	// aws:apigateway/restApi:RestApi (REST) and aws:apigatewayv2/api:Api
	// (HTTP) mirror the Terraform read (pkg/parser/parser.go) — see
	// model.Resource.APIGatewayType/APIGatewayName's doc comment for why
	// they need to be told apart despite pricing identically.
	case "aws:apigateway/restApi:RestApi":
		return &model.Resource{
			Type: "api_gateway", Name: name,
			APIGatewayType: "REST", APIGatewayName: pulumiString(inputs, "name"),
		}
	case "aws:apigatewayv2/api:Api":
		return &model.Resource{Type: "api_gateway", Name: name, APIGatewayType: "HTTP"}
	// accountId is a real, computed Output on aws.guardduty.Detector (only
	// present post-deploy, same as Outputs.id/arn elsewhere) — see
	// model.Resource.GuardDutyAccountID's doc comment for why GuardDuty's
	// CloudWatch metrics need it instead of a per-detector dimension.
	case "aws:guardduty/detector:Detector":
		return &model.Resource{Type: "guardduty", Name: name, GuardDutyAccountID: pulumiOutputString(res, "accountId")}
	case "aws:securityhub/account:Account":
		return &model.Resource{Type: "securityhub", Name: name}
	case "aws:cfg/recorder:Recorder":
		return &model.Resource{Type: "config", Name: name}
	// kinesisSourceConfiguration/mskSourceConfiguration mirror the
	// Terraform kinesis_source_configuration/msk_source_configuration read
	// (pkg/parser/parser.go) — see
	// model.Resource.KinesisFirehoseSourceType's doc comment.
	case "aws:kinesis/firehoseDeliveryStream:FirehoseDeliveryStream":
		sourceType := ""
		if pulumiNestedMap(inputs, "kinesisSourceConfiguration") != nil {
			sourceType = "KDS"
		} else if pulumiNestedMap(inputs, "mskSourceConfiguration") != nil {
			sourceType = "MSK"
		}
		return &model.Resource{
			Type:                      "kinesis_firehose",
			Name:                      name,
			KinesisFirehoseSourceType: sourceType,
			KinesisFirehoseStreamName: pulumiString(inputs, "name"),
		}
	// retentionPeriod mirrors the Terraform retention_period read
	// (pkg/parser/parser.go) — confirmed present in the published
	// @pulumi/aws SDK (unpkg.com/@pulumi/aws@7.43.0/kinesis/stream.d.ts,
	// default 24) — previously left unread here, so a real Pulumi-declared
	// stream with extended retention (>24h) silently missed that real
	// per-shard-hour surcharge outright. See
	// model.Resource.KinesisRetentionHours' doc comment.
	case "aws:kinesis/stream:Stream":
		return &model.Resource{
			Type:                    "kinesis_stream",
			Name:                    name,
			KinesisStreamShardCount: pulumiInt(inputs, "shardCount"),
			KinesisStreamMode:       pulumiString(pulumiNestedMap(inputs, "streamModeDetails"), "streamMode"),
			KinesisRetentionHours:   pulumiInt(inputs, "retentionPeriod"),
		}
	// aws:kinesis/streamConsumer:StreamConsumer (Enhanced Fan-Out) carries
	// no shard count of its own — KinesisConsumerShardCount is resolved by
	// cross-referencing its real declared streamArn input against
	// crossRefs.kinesisStreamShardCount (see that field's doc comment and
	// parser.go's kinesisConsumerShardCounts for the Terraform equivalent).
	// Confirmed against the published pulumi-aws SDK
	// (unpkg.com/@pulumi/aws@7.43.0/kinesis/streamConsumer.d.ts): streamArn
	// is the resource's one required input.
	case "aws:kinesis/streamConsumer:StreamConsumer":
		ref := crossRefs.kinesisStreamShardCount[pulumiString(inputs, "streamArn")]
		return &model.Resource{
			Type:                      "kinesis_stream_consumer",
			Name:                      name,
			KinesisConsumerStream:     ref.stream,
			KinesisConsumerShardCount: ref.shards,
		}
	// scalingParameters.desiredInstanceType mirrors the Terraform
	// scaling_parameters.desired_instance_type read (pkg/parser/parser.go).
	case "aws:cloudsearch/domain:Domain":
		return &model.Resource{
			Type:         "cloudsearch_domain",
			Name:         name,
			InstanceType: pulumiString(pulumiNestedMap(inputs, "scalingParameters"), "desiredInstanceType"),
		}
	case "aws:athena/capacityReservation:CapacityReservation":
		return &model.Resource{
			Type:  "athena_capacity_reservation",
			Name:  name,
			Count: pulumiInt(inputs, "targetDpus"),
		}
	// FinSpace Kx cluster has no CloudFormation equivalent (confirmed: only
	// AWS::FinSpace::Environment exists in AWS's own CFN resource
	// specification), so Terraform/Pulumi only.
	case "aws:finspace/kxCluster:KxCluster":
		capacity := pulumiNestedMap(inputs, "capacityConfiguration")
		return &model.Resource{
			Type:         "finspace_kx_cluster",
			Name:         name,
			InstanceType: pulumiString(capacity, "nodeType"),
			Count:        pulumiInt(capacity, "nodeCount"),
		}
	case "aws:lightsail/containerService:ContainerService":
		return &model.Resource{
			Type:         "lightsail_container_service",
			Name:         name,
			InstanceType: pulumiString(inputs, "power"),
			Count:        pulumiInt(inputs, "scale"),
		}
	case "aws:appstream/imageBuilder:ImageBuilder":
		return &model.Resource{
			Type:         "appstream_image_builder",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceType"),
		}
	// aws:apigateway/stage:Stage mirrors the Terraform aws_api_gateway_stage
	// read — see pkg/cost.PriceCatalog.HourlyRate's "api_gateway_stage_cache"
	// case for why an empty InstanceType (no cache) prices at $0.
	case "aws:apigateway/stage:Stage":
		cacheSize := ""
		if pulumiBool(inputs, "cacheClusterEnabled") {
			cacheSize = pulumiString(inputs, "cacheClusterSize")
		}
		return &model.Resource{
			Type:         "api_gateway_stage_cache",
			Name:         name,
			InstanceType: cacheSize,
		}
	case "aws:workmail/user:User":
		return &model.Resource{Type: "workmail_user", Name: name}
	case "aws:shield/subscription:Subscription":
		return &model.Resource{Type: "shield_subscription", Name: name}
	case "aws:secretsmanager/secret:Secret":
		return &model.Resource{Type: "secretsmanager", Name: name}
	case "aws:rds/proxy:Proxy":
		return &model.Resource{Type: "rds_proxy", Name: name}
	// nodeType/numberOfNodes mirror the Terraform aws_redshift_cluster read
	// (pkg/parser/parser.go) — see pkg/cost/prices.go's "redshift" case.
	case "aws:redshift/cluster:Cluster":
		return &model.Resource{
			Type:         "redshift",
			Name:         name,
			InstanceType: pulumiString(inputs, "nodeType"),
			Count:        pulumiInt(inputs, "numberOfNodes"),
		}
	case "aws:ec2transitgateway/vpcAttachment:VpcAttachment":
		return &model.Resource{Type: "transit_gateway", Name: name}
	// aws:ec2transitgateway/connect:Connect and .../peeringAttachment:
	// PeeringAttachment mirror the Terraform aws_ec2_transit_gateway_connect/
	// aws_ec2_transit_gateway_peering_attachment read (pkg/parser/parser.go)
	// — see that case's doc comment. Tokens confirmed against the real
	// @pulumi/aws provider schema, not guessed from naming convention.
	// Previously undispatched entirely, so a real Pulumi-declared TGW
	// Connect/Peering attachment fell through to the generic type
	// normalizer and was silently priced $0.
	case "aws:ec2transitgateway/connect:Connect":
		return &model.Resource{Type: "transit_gateway_connect", Name: name}
	case "aws:ec2transitgateway/peeringAttachment:PeeringAttachment":
		return &model.Resource{Type: "transit_gateway_peering", Name: name}
	// AWS Cloud WAN attachments — mirror the Terraform aws_networkmanager_*
	// read above. Tokens confirmed against the real @pulumi/aws SDK source
	// (each resource's own __pulumiType/super() literal), not guessed from
	// naming convention.
	case "aws:networkmanager/vpcAttachment:VpcAttachment":
		return &model.Resource{Type: "cloudwan_vpc_attachment", Name: name}
	case "aws:networkmanager/connectAttachment:ConnectAttachment":
		return &model.Resource{Type: "cloudwan_connect_attachment", Name: name}
	case "aws:networkmanager/siteToSiteVpnAttachment:SiteToSiteVpnAttachment":
		return &model.Resource{Type: "cloudwan_s2s_vpn_attachment", Name: name}
	case "aws:networkmanager/transitGatewayPeering:TransitGatewayPeering":
		return &model.Resource{Type: "cloudwan_tgw_peering", Name: name}
	// aws:networkmanager/coreNetwork:CoreNetwork — mirrors parser.go's
	// aws_networkmanager_core_network read (see
	// model.Resource.CloudWANCoreNetworkEdges' doc comment); token, "edges"
	// output, and "basePolicyRegions" input all confirmed against the real
	// @pulumi/aws SDK source (coreNetwork.ts's __pulumiType literal and its
	// typed Output/Input declarations), not guessed from the Terraform
	// provider it's generated from.
	case "aws:networkmanager/coreNetwork:CoreNetwork":
		edges := len(pulumiMapList(res.Outputs, "edges"))
		if edges == 0 {
			edges = pulumiStringListLen(inputs, "basePolicyRegions")
		}
		return &model.Resource{Type: "cloudwan_core_network", Name: name, CloudWANCoreNetworkEdges: edges}
	// vpcEndpointType/subnetIds mirror the Terraform aws_vpc_endpoint read
	// (pkg/parser/parser.go) — see pkg/cost/prices.go's "vpc_endpoint"
	// remap for how these price (Gateway endpoints are genuinely free; the
	// other types each have their own real per-hour rate).
	case "aws:ec2/vpcEndpoint:VpcEndpoint":
		return &model.Resource{
			Type:            "vpc_endpoint",
			Name:            name,
			VpcEndpointType: pulumiString(inputs, "vpcEndpointType"),
			Count:           pulumiStringListLen(inputs, "subnetIds"),
		}
	// tunnelBandwidth mirrors aws_vpn_connection's tunnel_bandwidth
	// (pkg/parser/parser.go — see model.Resource.VPNTunnelBandwidth's doc
	// comment).
	case "aws:ec2/vpnConnection:VpnConnection":
		r := &model.Resource{
			Type:               "vpn_connection",
			Name:               name,
			VPNTunnelBandwidth: pulumiString(inputs, "tunnelBandwidth"),
		}
		// transitGatewayId mirrors the Terraform aws_vpn_connection
		// transit_gateway_id read (pkg/parser/parser.go) — see that case's
		// doc comment.
		if pulumiString(inputs, "transitGatewayId") != "" {
			r.Children = append(r.Children, model.Resource{
				Type: "transit_gateway",
				Name: name + "-tgw-attachment",
			})
		}
		return r
	case "aws:ec2/vpnGateway:VpnGateway":
		return &model.Resource{Type: "vpn_gateway", Name: name}
	case "aws:cloudtrail/trail:Trail":
		return &model.Resource{Type: "cloudtrail", Name: name}
	case "aws:route53/zone:Zone":
		return &model.Resource{Type: "route53_zone", Name: name}
	// type/measureLatency/requestInterval feed
	// route53HealthCheckOptionalFeatureCount's real per-feature surcharge
	// (Round 7 sweep) — see pkg/cost/prices.go's "route53_health_check"
	// case.
	case "aws:route53/healthCheck:HealthCheck":
		return &model.Resource{
			Type:                               "route53_health_check",
			Name:                               name,
			Route53HealthCheckOptionalFeatures: route53HealthCheckOptionalFeatureCount(pulumiString(inputs, "type"), pulumiBool(inputs, "measureLatency"), pulumiInt(inputs, "requestInterval")),
			Route53HealthCheckEndpoint:         route53HealthCheckEndpoint(pulumiString(inputs, "type"), pulumiString(inputs, "fqdn"), pulumiString(inputs, "ipAddress")),
		}
	// options.export/certificateAuthorityArn/domainName/
	// subjectAlternativeNames feed acmCertificateExportDomainCounts' real
	// per-domain export surcharge — see that function's and
	// pkg/cost.HourlyRate's "acm_certificate" case's doc comments.
	case "aws:acm/certificate:Certificate":
		exportEnabled := strings.EqualFold(pulumiString(pulumiNestedMap(inputs, "options"), "export"), "ENABLED")
		wildcard, standard := acmCertificateExportDomainCounts(exportEnabled, pulumiString(inputs, "certificateAuthorityArn"), pulumiString(inputs, "domainName"), pulumiStringList(inputs, "subjectAlternativeNames"))
		return &model.Resource{
			Type:                          "acm_certificate",
			Name:                          name,
			ACMCertificateWildcardDomains: wildcard,
			ACMCertificateStandardDomains: standard,
		}
	case "aws:kms/key:Key":
		return &model.Resource{Type: "kms_key", Name: name}
	// fms_policy is a flat, real, confirmed-identical rate across every
	// protection type (Round 7 sweep) — see fmsPolicyMonthly's doc
	// comment.
	case "aws:fms/policy:Policy":
		return &model.Resource{Type: "fms_policy", Name: name}
	// Note: Pulumi's real module name drops Terraform's "Config" suffix
	// too (route53recoverycontrol, not route53recoverycontrolconfig —
	// confirmed live against pulumi-aws's own schema, not assumed from
	// the Terraform resource name). No capacity attribute — a flat, real,
	// confirmed per-cluster rate.
	case "aws:route53recoverycontrol/cluster:Cluster":
		return &model.Resource{Type: "route53recoverycontrolconfig_cluster", Name: name}
	// MSK, OpenSearch/Elasticsearch, DocumentDB, Neptune, and Global
	// Accelerator — same gap as the sqs/sns/etc. block above, unverified
	// against a real `pulumi stack export` same as the rest of that block.
	// instanceType/numberOfBrokerNodes/storageInfo.ebsStorageInfo.volumeSize
	// mirror the Terraform aws_msk_cluster read (pkg/parser/parser.go) —
	// see pkg/cost/prices.go's "msk_cluster" case for how these price.
	case "aws:msk/cluster:Cluster":
		ebsStorage := pulumiNestedMap(pulumiNestedMap(pulumiNestedMap(inputs, "brokerNodeGroupInfo"), "storageInfo"), "ebsStorageInfo")
		provThroughput := 0
		if pt := pulumiNestedMap(ebsStorage, "provisionedThroughput"); pulumiBool(pt, "enabled") {
			provThroughput = pulumiInt(pt, "volumeThroughput")
		}
		return &model.Resource{
			Type:                          "msk_cluster",
			Name:                          name,
			InstanceType:                  pulumiString(pulumiNestedMap(inputs, "brokerNodeGroupInfo"), "instanceType"),
			Count:                         pulumiInt(inputs, "numberOfBrokerNodes"),
			SizeGB:                        pulumiInt(ebsStorage, "volumeSize"),
			MSKProvisionedThroughputMibps: provThroughput,
			MSKStorageMode:                strings.ToUpper(pulumiString(inputs, "storageMode")),
		}
	case "aws:msk/serverlessCluster:ServerlessCluster":
		return &model.Resource{Type: "msk_serverless_cluster", Name: name}
	// instanceType/engineType/highAvailabilityConfig.desiredCapacity mirror
	// the Terraform aws_m2_environment read (pkg/parser/parser.go) — see
	// pkg/cost/prices.go's "m2_environment" case for how these price.
	case "aws:m2/environment:Environment":
		return &model.Resource{
			Type:         "m2_environment",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceType") + "_" + pulumiString(inputs, "engineType"),
			Count:        pulumiInt(pulumiNestedMap(inputs, "highAvailabilityConfig"), "desiredCapacity"),
		}
	// clusterConfig.instanceType/instanceCount mirrors the Terraform
	// aws_opensearch_domain/aws_elasticsearch_domain read
	// (pkg/parser/parser.go) — Pulumi uses the same "clusterConfig" block
	// name for both the current and legacy resource types.
	case "aws:opensearch/domain:Domain", "aws:elasticsearch/domain:Domain":
		clusterConfig := pulumiNestedMap(inputs, "clusterConfig")
		version := pulumiString(inputs, "engineVersion")
		if res.Type == "aws:elasticsearch/domain:Domain" {
			_, present := inputs["elasticsearchVersion"]
			version = legacyElasticsearchVersion(pulumiString(inputs, "elasticsearchVersion"), present)
		}
		domain := &model.Resource{
			Type:                    "opensearch_domain",
			Name:                    name,
			InstanceType:            pulumiString(clusterConfig, "instanceType"),
			Count:                   pulumiInt(clusterConfig, "instanceCount"),
			OpenSearchEngineVersion: version,
		}
		// ebsOptions/dedicated master/warm mirror
		// aws_opensearch_domain/aws_elasticsearch_domain's
		// ebs_options/cluster_config.{dedicated_master_*,warm_*}
		// (pkg/parser/parser.go — see its doc comment). Previously left
		// unread entirely here, so a real Pulumi-declared domain with
		// EBS-backed storage or dedicated master/UltraWarm nodes silently
		// dropped that entire cost.
		ebsOptions := pulumiNestedMap(inputs, "ebsOptions")
		if pulumiBool(ebsOptions, "ebsEnabled") {
			domain.VolumeType = pulumiString(ebsOptions, "volumeType")
			domain.SizeGB = pulumiInt(ebsOptions, "volumeSize")
			domain.OpenSearchIOPS = pulumiInt(ebsOptions, "iops")
			domain.OpenSearchThroughput = pulumiInt(ebsOptions, "throughput")
		}
		if pulumiBool(clusterConfig, "dedicatedMasterEnabled") {
			domain.Children = append(domain.Children, model.Resource{
				Type:                    "opensearch_domain_master",
				Name:                    name + "-master",
				InstanceType:            pulumiString(clusterConfig, "dedicatedMasterType"),
				Count:                   pulumiInt(clusterConfig, "dedicatedMasterCount"),
				OpenSearchEngineVersion: version,
			})
		}
		if pulumiBool(clusterConfig, "warmEnabled") {
			domain.Children = append(domain.Children, model.Resource{
				Type:                    "opensearch_domain_warm",
				Name:                    name + "-warm",
				InstanceType:            pulumiString(clusterConfig, "warmType"),
				Count:                   pulumiInt(clusterConfig, "warmCount"),
				OpenSearchEngineVersion: version,
			})
		}
		return domain
	case "aws:docdb/cluster:Cluster":
		return &model.Resource{
			Type:       "docdb_cluster",
			Name:       name,
			BackupDays: pulumiBackupRetentionDays(inputs),
		}
	case "aws:docdb/clusterInstance:ClusterInstance":
		r := &model.Resource{
			Type:         "docdb_cluster_instance",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceClass"),
		}
		// DocumentDB's real storage_type lives on the separate
		// aws:docdb/cluster:Cluster resource this instance belongs to --
		// same cross-reference as Neptune's clusterInstance case below.
		if clusterID := pulumiString(inputs, "clusterIdentifier"); clusterID != "" {
			if storageType, ok := crossRefs.docdbClusterStorageType[clusterID]; ok {
				r.ClusterStorageType = storageType
			}
		}
		return r
	case "aws:neptune/cluster:Cluster":
		return &model.Resource{Type: "neptune_cluster", Name: name}
	case "aws:neptune/clusterInstance:ClusterInstance":
		r := &model.Resource{
			Type:         "neptune_cluster_instance",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceClass"),
		}
		// Neptune Serverless's real min NCU floor lives on the separate
		// aws:neptune/cluster:Cluster resource this instance belongs to --
		// same cross-reference as the Aurora rds/clusterInstance case above.
		if strings.EqualFold(r.InstanceType, "db.serverless") {
			if clusterID := pulumiString(inputs, "clusterIdentifier"); clusterID != "" {
				if ncu, ok := crossRefs.neptuneClusterServerlessNCU[clusterID]; ok {
					r.MinCapacity = ncu
				}
			}
		}
		// Neptune's real storage_type lives on the same owning
		// aws:neptune/cluster:Cluster resource -- same cross-reference as
		// the MinCapacity lookup just above.
		if clusterID := pulumiString(inputs, "clusterIdentifier"); clusterID != "" {
			if storageType, ok := crossRefs.neptuneClusterStorageType[clusterID]; ok {
				r.ClusterStorageType = storageType
			}
		}
		return r
	case "aws:globalaccelerator/accelerator:Accelerator":
		return &model.Resource{Type: "global_accelerator", Name: name}
	case "aws:networkfirewall/firewall:Firewall":
		return &model.Resource{Type: "network_firewall", Name: name}
	case "aws:wafv2/webAcl:WebAcl":
		return &model.Resource{
			Type:         "waf_web_acl",
			Name:         name,
			WAFRuleCount: len(pulumiMapList(inputs, "rules")),
		}
	// aws:elasticbeanstalk/environment:Environment's "settings" input
	// (confirmed against the real pulumi-aws schema's
	// EnvironmentSetting type: namespace/name/value, generated straight
	// from terraform-provider-aws so the field names match Terraform's
	// setting block exactly) carries the same real fields as Terraform's
	// aws_elastic_beanstalk_environment.setting block — see
	// elasticBeanstalkEnvironmentResource's doc comment
	// (pkg/parser/parser.go) for the real, cited AWS-documented dimensions
	// this reads.
	case "aws:elasticbeanstalk/environment:Environment":
		var settings []beanstalkSetting
		for _, s := range pulumiMapList(inputs, "settings") {
			settings = append(settings, beanstalkSetting{
				namespace: pulumiString(s, "namespace"),
				name:      pulumiString(s, "name"),
				value:     pulumiString(s, "value"),
			})
		}
		return elasticBeanstalkEnvironmentResource(settings, name, "")
	// storageCapacity mirrors the Terraform aws_fsx_*_file_system
	// storage_capacity read (pkg/parser/parser.go) — see that case's doc
	// comment for why SizeGB (not a flat fallback) is what pkg/cost prices
	// when it's known. deploymentType (flat here, unlike CFN's nested
	// per-type config block) mirrors Terraform's deployment_type read into
	// MultiAZ — see fsxDeploymentTypeIsMultiAZ's doc comment; Lustre has no
	// Multi-AZ deployment type.
	case "aws:fsx/windowsFileSystem:WindowsFileSystem":
		dt, tp, iops := fsxExtrasPulumi(inputs)
		return &model.Resource{Type: "fsx_windows_file_system", Name: name, SizeGB: pulumiInt(inputs, "storageCapacity"), MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops}
	case "aws:fsx/lustreFileSystem:LustreFileSystem":
		storageType, throughput := fsxLustreExtrasPulumi(inputs)
		dt := strings.ToUpper(strings.TrimSpace(pulumiString(inputs, "deploymentType")))
		return &model.Resource{Type: "fsx_lustre_file_system", Name: name, SizeGB: pulumiInt(inputs, "storageCapacity"), VolumeType: storageType, FSxThroughputCapacity: throughput, FSxDeploymentType: dt}
	case "aws:fsx/openZfsFileSystem:OpenZfsFileSystem":
		dt, tp, iops := fsxExtrasPulumi(inputs)
		return &model.Resource{Type: "fsx_openzfs_file_system", Name: name, SizeGB: pulumiInt(inputs, "storageCapacity"), MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops}
	case "aws:fsx/ontapFileSystem:OntapFileSystem":
		dt, tp, iops := fsxExtrasPulumi(inputs)
		return &model.Resource{Type: "fsx_ontap_file_system", Name: name, SizeGB: pulumiInt(inputs, "storageCapacity"), MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops}
	case "aws:lightsail/instance:Instance":
		return &model.Resource{
			Type:         "lightsail_instance",
			Name:         name,
			InstanceType: pulumiString(inputs, "bundleId"),
			OS:           lightsailBlueprintOS(pulumiString(inputs, "blueprintId")),
		}
	case "aws:lightsail/database:Database":
		return &model.Resource{
			Type:         "lightsail_database",
			Name:         name,
			InstanceType: pulumiString(inputs, "bundleId"),
		}
	// aws:workspaces/workspace:Workspace mirrors the Terraform/
	// CloudFormation equivalent (pkg/parser/parser.go /
	// pkg/parser/cloudformation.go).
	case "aws:workspaces/workspace:Workspace":
		wsProps := pulumiNestedMap(inputs, "workspaceProperties")
		return &model.Resource{
			Type:                  "workspaces_workspace",
			Name:                  name,
			InstanceType:          pulumiString(wsProps, "computeTypeName"),
			WorkspacesRunningMode: pulumiString(wsProps, "runningMode"),
		}
	// aws:codebuild/fleet:Fleet mirrors the Terraform/CloudFormation
	// equivalent (pkg/parser/parser.go / pkg/parser/cloudformation.go).
	case "aws:codebuild/fleet:Fleet":
		computeConfig := pulumiNestedMap(inputs, "computeConfiguration")
		return &model.Resource{
			Type:                          "codebuild_fleet",
			Name:                          name,
			InstanceType:                  pulumiString(inputs, "computeType"),
			CodeBuildFleetEnvironmentType: pulumiString(inputs, "environmentType"),
			CodeBuildFleetInstanceType:    pulumiString(computeConfig, "instanceType"),
			CodeBuildFleetVCPU:            pulumiInt(computeConfig, "vcpu"),
			CodeBuildFleetMemoryGiB:       pulumiInt(computeConfig, "memory"),
			CodeBuildFleetMachineType:     pulumiString(computeConfig, "machineType"),
			Count:                         pulumiInt(inputs, "baseCapacity"),
		}
	// aws:sagemaker/app:App mirrors the Terraform/CloudFormation
	// equivalent (pkg/parser/parser.go / pkg/parser/cloudformation.go).
	case "aws:sagemaker/app:App":
		resourceSpec := pulumiNestedMap(inputs, "resourceSpec")
		return &model.Resource{
			Type:                     "sagemaker_app",
			Name:                     name,
			InstanceType:             pulumiString(inputs, "appType"),
			SageMakerAppInstanceType: pulumiString(resourceSpec, "instanceType"),
		}
	// aws:mediaconvert/queue:Queue mirrors the Terraform/CloudFormation
	// equivalent (pkg/parser/parser.go / pkg/parser/cloudformation.go).
	case "aws:mediaconvert/queue:Queue":
		reservationPlan := pulumiNestedMap(inputs, "reservationPlanSettings")
		return &model.Resource{
			Type:                    "media_convert_queue",
			Name:                    name,
			MediaConvertPricingPlan: pulumiString(inputs, "pricingPlan"),
			Count:                   pulumiInt(reservationPlan, "reservedSlots"),
		}
	// aws:medialive/channel:Channel mirrors the Terraform/CloudFormation
	// equivalent (pkg/parser/parser.go / pkg/parser/cloudformation.go).
	case "aws:medialive/channel:Channel":
		inputSpec := pulumiNestedMap(inputs, "inputSpecification")
		channelClass := pulumiString(inputs, "channelClass")
		channel := &model.Resource{
			Type:                     "medialive_channel",
			Name:                     name,
			MediaLiveChannelClass:    channelClass,
			MediaLiveInputCodec:      pulumiString(inputSpec, "codec"),
			MediaLiveInputResolution: pulumiString(inputSpec, "inputResolution"),
			MediaLiveInputMaxBitrate: pulumiString(inputSpec, "maximumBitrate"),
		}

		encoderSettings := pulumiNestedMap(inputs, "encoderSettings")
		videoDescByName := map[string]map[string]interface{}{}
		for _, vd := range pulumiMapList(encoderSettings, "videoDescriptions") {
			if vdName := pulumiString(vd, "name"); vdName != "" {
				videoDescByName[vdName] = vd
			}
		}
		for _, og := range pulumiMapList(encoderSettings, "outputGroups") {
			for _, out := range pulumiMapList(og, "outputs") {
				vd, ok := videoDescByName[pulumiString(out, "videoDescriptionName")]
				if !ok {
					continue
				}
				if child := medialiveOutputChildFromPulumiVideoDescription(vd, channelClass); child != nil {
					channel.Children = append(channel.Children, *child)
				}
			}
		}
		return channel
	case "aws:directoryservice/directory:Directory":
		return &model.Resource{
			Type:                    "directory_service",
			Name:                    name,
			DirectoryServiceType:    pulumiString(inputs, "type"),
			DirectoryServiceSize:    pulumiString(inputs, "size"),
			DirectoryServiceEdition: pulumiString(inputs, "edition"),
		}
	// aws:quicksight/user:User — round 25's new resource type, mirrors
	// parser.go's aws_quicksight_user (see model.Resource.QuickSightUserRole's
	// doc comment); userRole confirmed against the real @pulumi/aws SDK
	// source (user.ts), Required with no default.
	case "aws:quicksight/user:User":
		return &model.Resource{
			Type:               "quicksight_user",
			Name:               name,
			QuickSightUserRole: pulumiString(inputs, "userRole"),
		}
	case "aws:dax/cluster:Cluster":
		// replicationFactor is DAX's real total node count (a required
		// input) -- see parser.go's aws_dax_cluster case. Scaled by the
		// generic resourceCount multiplier, not the per-node "dax_cluster"
		// pricing case.
		return &model.Resource{
			Type:         "dax_cluster",
			Name:         name,
			InstanceType: pulumiString(inputs, "nodeType"),
			Count:        pulumiInt(inputs, "replicationFactor"),
		}
	case "aws:mq/broker:Broker":
		deploymentMode := pulumiString(inputs, "deploymentMode")
		return &model.Resource{
			Type:         "mq_broker",
			Name:         name,
			InstanceType: pulumiString(inputs, "hostInstanceType"),
			MQEngineType: pulumiString(inputs, "engineType"),
			MultiAZ:      deploymentMode == "ACTIVE_STANDBY_MULTI_AZ" || deploymentMode == "CLUSTER_MULTI_AZ",
		}
	case "aws:backup/vault:Vault":
		return &model.Resource{Type: "backup_vault", Name: name}
	case "aws:cloudhsmv2/hsm:Hsm":
		return &model.Resource{Type: "cloudhsm", Name: name}
	// ipAddresses mirrors the Terraform aws_route53_resolver_endpoint
	// ip_address read (pkg/parser/parser.go) — AWS bills one real ENI/IP per
	// declared entry, not one flat unit per endpoint.
	case "aws:route53/resolverEndpoint:ResolverEndpoint":
		return &model.Resource{
			Type:  "route53_resolver_endpoint",
			Name:  name,
			Count: len(pulumiMapList(inputs, "ipAddresses")),
		}
	case "aws:sagemaker/notebookInstance:NotebookInstance":
		return &model.Resource{
			Type:         "sagemaker_notebook",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceType"),
			// volumeSize — the ML storage volume, priced per GB-month (see
			// parser.go's aws_sagemaker_notebook_instance case).
			SizeGB: pulumiInt(inputs, "volumeSize"),
		}
	// aws:sagemaker/endpoint:Endpoint: same cross-reference
	// sagemakerEndpointConfigIndex resolves for Terraform (see its doc
	// comment in parser.go), joined here via pulumiCrossRefIndex by the
	// referenced config's real name. Every production variant is priced —
	// see sagemakerEndpointResource in parser.go.
	case "aws:sagemaker/endpoint:Endpoint":
		var variants []sagemakerEndpointVariant
		if configName := pulumiString(inputs, "endpointConfigName"); configName != "" {
			variants = crossRefs.sagemakerEndpointConfigByName[configName]
		}
		return sagemakerEndpointResource(name, "", variants)
	// protocols mirrors aws_transfer_server's protocols (pkg/parser/parser.go
	// — see its doc comment). AWS's own real default when unset is a single
	// SFTP protocol, same as Terraform's.
	case "aws:transfer/server:Server":
		return &model.Resource{
			Type:  "transfer_server",
			Name:  name,
			Count: len(pulumiStringList(inputs, "protocols")),
		}
	case "aws:directconnect/connection:Connection":
		return &model.Resource{
			Type:                  "direct_connect_connection",
			Name:                  name,
			InstanceType:          pulumiString(inputs, "bandwidth"),
			DirectConnectLocation: pulumiString(inputs, "location"),
		}
	case "aws:ecr/repository:Repository":
		return &model.Resource{Type: "ecr_repository", Name: name}
	case "aws:mwaa/environment:Environment":
		return &model.Resource{
			Type:              "mwaa_environment",
			Name:              name,
			InstanceType:      pulumiString(inputs, "environmentClass"),
			MWAAMinWorkers:    pulumiInt(inputs, "minWorkers"),
			MWAASchedulers:    pulumiInt(inputs, "schedulers"),
			MWAAMinWebservers: pulumiInt(inputs, "minWebservers"),
		}
	// usageMode mirrors the Terraform aws_acmpca_certificate_authority
	// usage_mode read (pkg/parser/parser.go) — see that case's doc comment.
	case "aws:acmpca/certificateAuthority:CertificateAuthority":
		if strings.EqualFold(pulumiString(inputs, "usageMode"), "SHORT_LIVED_CERTIFICATE") {
			return &model.Resource{Type: "acm_pca_short_lived_certificate", Name: name}
		}
		return &model.Resource{Type: "acm_pca_general_purpose", Name: name}
	// aws:kinesisanalyticsv2/application:Application: Count carries the real
	// billed KPU count (processing KPUs + the mandatory orchestration KPU),
	// same read as the Terraform aws_kinesisanalyticsv2_application case in
	// parser.go. See kdaFlinkKPUCount's doc comment.
	case "aws:kinesisanalyticsv2/application:Application":
		var kdaConfigType string
		var kdaParallelism, kdaParallelismPerKPU int
		if pc := pulumiNestedMap(pulumiNestedMap(pulumiNestedMap(inputs, "applicationConfiguration"), "flinkApplicationConfiguration"), "parallelismConfiguration"); pc != nil {
			kdaConfigType = pulumiString(pc, "configurationType")
			kdaParallelism = pulumiInt(pc, "parallelism")
			kdaParallelismPerKPU = pulumiInt(pc, "parallelismPerKpu")
		}
		return &model.Resource{
			Type:  "kinesis_analytics_application",
			Name:  name,
			Count: kdaFlinkKPUCount(pulumiString(inputs, "runtimeEnvironment"), kdaConfigType, kdaParallelism, kdaParallelismPerKPU),
		}
	case "aws:apprunner/service:Service":
		return &model.Resource{Type: "apprunner_service", Name: name}
	case "aws:ecr/publicRepository:PublicRepository":
		return &model.Resource{Type: "ecr_public_repository", Name: name}
	// aws:ssm/parameter:Parameter: same Advanced-only dispatch as
	// aws_ssm_parameter in parser.go (see its doc comment).
	case "aws:ssm/parameter:Parameter":
		if strings.ToLower(pulumiString(inputs, "tier")) != "advanced" {
			return nil
		}
		return &model.Resource{Type: "ssm_parameter_advanced", Name: name}
	// deploymentType mirrors the Terraform aws_timestreaminfluxdb_db_instance
	// deployment_type read (pkg/parser/parser.go) — see that case's doc
	// comment. The token is "dbInstance:DbInstance" — the earlier
	// "aws:timestreaminfluxdb/instance:Instance" spelling never matched a
	// real pulumi-aws resource, so a Pulumi Timestream for InfluxDB
	// instance was silently priced at $0.
	case "aws:timestreaminfluxdb/dbInstance:DbInstance":
		return &model.Resource{
			Type:         "timestream_influxdb_instance",
			Name:         name,
			InstanceType: pulumiString(inputs, "dbInstanceType"),
			MultiAZ:      strings.EqualFold(pulumiString(inputs, "deploymentType"), "WITH_MULTIAZ_STANDBY"),
			// allocatedStorage / dbStorageType — priced per GB-month (see
			// parser.go's aws_timestreaminfluxdb_db_instance case).
			SizeGB:     pulumiInt(inputs, "allocatedStorage"),
			VolumeType: pulumiString(inputs, "dbStorageType"),
		}
	// aws:emr/cluster:Cluster: same master/core instance group extraction as
	// aws_emr_cluster in parser.go (see its doc comment and model.Resource.
	// EMRCoreInstanceType's doc comment).
	case "aws:emr/cluster:Cluster":
		master := pulumiNestedMap(inputs, "masterInstanceGroup")
		core := pulumiNestedMap(inputs, "coreInstanceGroup")
		r := &model.Resource{
			Type:                   "emr_cluster",
			Name:                   name,
			InstanceType:           pulumiString(master, "instanceType"),
			EMRMasterInstanceCount: pulumiInt(master, "instanceCount"),
		}
		if core != nil {
			r.EMRCoreInstanceType = pulumiString(core, "instanceType")
			count := pulumiInt(core, "instanceCount")
			if count <= 0 {
				count = 1
			}
			r.EMRCoreInstanceCount = count
		}
		return r
	// aws:emr/instanceGroup:InstanceGroup is EMR's standalone CORE/TASK
	// instance-group resource attached to an existing cluster (clusterId) —
	// the equivalent of Terraform's aws_emr_instance_group (parser.go) and
	// CloudFormation's AWS::EMR::InstanceGroupConfig. Falls through to a $0
	// "emr_instancegroup" otherwise. The master group is always declared
	// inline on aws:emr/cluster:Cluster, so this never double-counts it.
	case "aws:emr/instanceGroup:InstanceGroup":
		count := pulumiInt(inputs, "instanceCount")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:         "emr_task_instance_group",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceType"),
			Count:        count,
		}
	// aws:elasticache/serverlessCache:ServerlessCache mirrors the Terraform
	// aws_elasticache_serverless_cache read (pkg/parser/parser.go) — engine
	// plus the declared cacheUsageLimits.{ecpuPerSeconds,dataStorage}.minimum.
	// Note the Pulumi bridge renames ecpu_per_second to the plural
	// "ecpuPerSeconds" (verified against the pulumi-aws schema). No invented
	// floor here — AWS's real metering floors are applied in
	// pkg/cost/prices.go's "elasticache_serverless" case.
	case "aws:elasticache/serverlessCache:ServerlessCache":
		limits := pulumiNestedMap(inputs, "cacheUsageLimits")
		return &model.Resource{
			Type:         "elasticache_serverless",
			Name:         name,
			InstanceType: pulumiString(inputs, "engine"),
			MinCapacity:  pulumiFloat(pulumiNestedMap(limits, "ecpuPerSeconds"), "minimum"),
			SizeGB:       pulumiInt(pulumiNestedMap(limits, "dataStorage"), "minimum"),
		}
	// aws:kendra/index:Index: same developer/enterprise edition dispatch as
	// aws_kendra_index in parser.go (see its doc comment).
	case "aws:kendra/index:Index":
		edition := "enterprise"
		if strings.ToLower(pulumiString(inputs, "edition")) == "developer_edition" {
			edition = "developer"
		}
		capacityUnits := pulumiNestedMap(inputs, "capacityUnits")
		return &model.Resource{
			Type:                       "kendra_index",
			Name:                       name,
			InstanceType:               edition,
			KendraQueryCapacityUnits:   pulumiInt(capacityUnits, "queryCapacityUnits"),
			KendraStorageCapacityUnits: pulumiInt(capacityUnits, "storageCapacityUnits"),
		}
	// aws:memorydb/cluster:Cluster: same node_type/engine composite key as
	// aws_memorydb_cluster in parser.go (see its doc comment).
	case "aws:memorydb/cluster:Cluster":
		engine := strings.ToLower(pulumiString(inputs, "engine"))
		if engine == "" {
			engine = "redis"
		}
		return &model.Resource{
			Type:         "memorydb_cluster",
			Name:         name,
			InstanceType: strings.ToLower(pulumiString(inputs, "nodeType")) + "_" + engine,
			Count:        memoryDBNodeCount(pulumiInt(inputs, "numShards"), hasKey(inputs, "numReplicasPerShard"), pulumiInt(inputs, "numReplicasPerShard")),
		}
	// aws:managedblockchain/node:Node's instance_type lives inside a nested
	// nodeConfiguration input, same nested extraction aws_emr_cluster needed
	// (see pulumiNestedMap's doc comment).
	case "aws:managedblockchain/node:Node":
		nodeConfig := pulumiNestedMap(inputs, "nodeConfiguration")
		return &model.Resource{
			Type:         "managedblockchain_node",
			Name:         name,
			InstanceType: pulumiString(nodeConfig, "instanceType"),
		}
	case "aws:gamelift/fleet:Fleet":
		return &model.Resource{
			Type:         "gamelift_fleet",
			Name:         name,
			InstanceType: pulumiString(inputs, "ec2InstanceType"),
		}
	// aws:mskconnect/connector:Connector: same provisioned-capacity-only
	// dispatch as aws_mskconnect_connector in parser.go (see its doc
	// comment).
	case "aws:mskconnect/connector:Connector":
		capacity := pulumiNestedMap(inputs, "capacity")
		provisioned := pulumiNestedMap(capacity, "provisionedCapacity")
		if provisioned == nil {
			return nil
		}
		mcuCount := pulumiInt(provisioned, "mcuCount")
		workerCount := pulumiInt(provisioned, "workerCount")
		if mcuCount <= 0 {
			mcuCount = 1
		}
		if workerCount <= 0 {
			workerCount = 1
		}
		return &model.Resource{Type: "mskconnect_connector", Name: name, Count: mcuCount * workerCount}
	// aws:docdb/elasticCluster:ElasticCluster — the token is in the "docdb"
	// module as "elasticCluster" (the earlier "aws:docdbelastic/cluster:
	// Cluster" spelling never matched a real pulumi-aws resource, so a
	// Pulumi DocumentDB Elastic cluster was silently priced at $0).
	case "aws:docdb/elasticCluster:ElasticCluster":
		shardCapacity := pulumiInt(inputs, "shardCapacity")
		shardCount := pulumiInt(inputs, "shardCount")
		if shardCapacity <= 0 {
			shardCapacity = 1
		}
		if shardCount <= 0 {
			shardCount = 1
		}
		return &model.Resource{Type: "docdb_elastic_cluster", Name: name, Count: shardCapacity * shardCount}
	// aws:opensearch/serverlessCollection:ServerlessCollection is the
	// current pulumi-aws token; aws:opensearchserverless/collection:Collection
	// is the pre-rename spelling an older stack export still carries (see
	// pkg/iam/translate.go, which keeps both) — match both so a collection
	// isn't silently priced at $0.
	case "aws:opensearch/serverlessCollection:ServerlessCollection",
		"aws:opensearchserverless/collection:Collection":
		return &model.Resource{Type: "opensearchserverless_collection", Name: name}
	// aws:appstream/fleet:Fleet: same instance_type/desired_instances
	// extraction as aws_appstream_fleet in parser.go (see its doc comment).
	case "aws:appstream/fleet:Fleet":
		computeCapacity := pulumiNestedMap(inputs, "computeCapacity")
		desired := pulumiInt(computeCapacity, "desiredInstances")
		if desired <= 0 {
			desired = 1
		}
		return &model.Resource{
			Type:         "appstream_fleet",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceType"),
			Count:        desired,
		}
	// aws:storagegateway/gateway:Gateway: same FILE_FSX_SMB-only dispatch as
	// aws_storagegateway_gateway in parser.go (see its doc comment).
	case "aws:storagegateway/gateway:Gateway":
		if strings.ToUpper(pulumiString(inputs, "gatewayType")) != "FILE_FSX_SMB" {
			return nil
		}
		return &model.Resource{Type: "storagegateway_fsx_smb", Name: name}
	// aws:ec2/dedicatedHost:DedicatedHost: same instance_family/instance_type
	// dispatch as aws_ec2_host in parser.go (see its doc comment) —
	// instanceType (e.g. "m5.2xlarge") derives the family prefix when
	// instanceFamily isn't set.
	case "aws:ec2/dedicatedHost:DedicatedHost":
		family := pulumiString(inputs, "instanceFamily")
		if family == "" {
			if instanceType := pulumiString(inputs, "instanceType"); instanceType != "" {
				if dot := strings.Index(instanceType, "."); dot > 0 {
					family = instanceType[:dot]
				}
			}
		}
		if family == "" {
			return nil
		}
		return &model.Resource{Type: "ec2_dedicated_host", Name: name, InstanceType: family}
	// aws:neptunegraph/graph:Graph: same provisioned_memory dispatch as
	// aws_neptunegraph_graph in parser.go (see its doc comment).
	case "aws:neptunegraph/graph:Graph":
		provisionedMemory := pulumiInt(inputs, "provisionedMemory")
		if provisionedMemory <= 0 {
			provisionedMemory = 16
		}
		r := &model.Resource{Type: "neptune_analytics_graph", Name: name, Count: provisionedMemory}
		if _, ok := inputs["replicaCount"]; ok {
			n := pulumiInt(inputs, "replicaCount")
			r.NeptuneGraphReplicas = &n
		}
		return r
	// aws:qbusiness/index:Index: same edition/units dispatch as
	// aws_qbusiness_index in parser.go (see its doc comment).
	case "aws:qbusiness/index:Index":
		edition := strings.ToLower(pulumiString(inputs, "type"))
		if edition == "" {
			edition = "starter"
		}
		capacityConfig := pulumiNestedMap(inputs, "capacityConfiguration")
		units := pulumiInt(capacityConfig, "units")
		if units <= 0 {
			units = 1
		}
		return &model.Resource{
			Type:         "qbusiness_index",
			Name:         name,
			InstanceType: edition,
			Count:        units,
		}
	// aws:ebs/snapshot:Snapshot: same volume_size reuse as aws_ebs_snapshot
	// in parser.go (see its doc comment).
	// aws:amplify/app:App: same as aws_amplify_app in parser.go —
	// jobConfig.buildComputeType picks the build-minute rate, a WAFv2
	// association on the app's resolved arn adds the firewall fee.
	case "aws:amplify/app:App":
		r := &model.Resource{Type: "amplify_app", Name: name}
		if arn := pulumiOutputString(res, "arn"); arn != "" && crossRefs.amplifyWAFARNs[arn] {
			r.AmplifyWAF = true
		}
		// jobConfig, or just its buildComputeType, can be a Pulumi secret:
		// read from its plaintext when the export carries it
		// (--show-secrets), otherwise the size is unknown (unpriced), never
		// the STANDARD_8GB default.
		jobConfig, jcSecret, jcReadable := pulumiUnwrapSecret(inputs["jobConfig"])
		if jcSecret && !jcReadable {
			r.AmplifyBuildComputeType = model.AmplifyBuildComputeTypeUnresolved
		} else if jc, ok := jobConfig.(map[string]interface{}); ok {
			size, sizeSecret, sizeReadable := pulumiUnwrapSecret(jc["buildComputeType"])
			if s, isStr := size.(string); isStr && (!sizeSecret || sizeReadable) {
				r.AmplifyBuildComputeType = s
			}
			if raw, declared := jc["buildComputeType"]; declared && raw != nil && r.AmplifyBuildComputeType == "" {
				r.AmplifyBuildComputeType = model.AmplifyBuildComputeTypeUnresolved
			}
		}
		return r
	case "aws:ec2clientvpn/endpoint:Endpoint":
		// AWS bills the endpoint-hour rate per associated subnet, not per
		// endpoint (see pulumiCrossRefIndex.clientVPNAssociationCount). 0 (no
		// resolvable associations) falls back to one endpoint-hour via
		// resourceCount.
		return &model.Resource{
			Type:  "ec2_client_vpn_endpoint",
			Name:  name,
			Count: crossRefs.clientVPNAssociationCount[pulumiOutputString(res, "id")],
		}
	// aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig:
	// same Count reuse as aws_lambda_provisioned_concurrency_config in
	// parser.go (see its doc comment). LambdaArchitecture is cross-
	// referenced via crossRefs.lambdaFunctionArchitecture (see
	// buildPulumiCrossRefIndex).
	case "aws:lambda/provisionedConcurrencyConfig:ProvisionedConcurrencyConfig":
		count := pulumiInt(inputs, "provisionedConcurrentExecutions")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:               "lambda_provisioned_concurrency_config",
			Name:               name,
			Count:              count,
			LambdaArchitecture: crossRefs.lambdaFunctionArchitecture[pulumiString(inputs, "functionName")],
		}
	case "aws:ebs/snapshot:Snapshot":
		return &model.Resource{
			Type:         "ebs_snapshot",
			Name:         name,
			SnapshotSize: pulumiInt(inputs, "volumeSize"),
		}
	// aws:opensearchingest/pipeline:Pipeline — the token is in the
	// "opensearchingest" module (the earlier "aws:osis/pipeline:Pipeline"
	// spelling never matched a real pulumi-aws resource, so a Pulumi
	// OpenSearch Ingestion pipeline was silently priced at $0).
	case "aws:opensearchingest/pipeline:Pipeline":
		minUnits := pulumiInt(inputs, "minUnits")
		if minUnits <= 0 {
			minUnits = 1
		}
		return &model.Resource{Type: "osis_pipeline", Name: name, Count: minUnits}
	// workerType/numberOfWorkers mirror aws_glue_job's worker_type/
	// number_of_workers (pkg/parser/parser.go — see its doc comment). Had no
	// case at all before this fix — same "always unpriced regardless of
	// what's declared" gap as CFN's AWS::Glue::Job (see that case's doc
	// comment).
	case "aws:glue/job:Job":
		return &model.Resource{
			Type:         "glue_job",
			Name:         name,
			InstanceType: pulumiString(inputs, "workerType"),
			Count:        pulumiInt(inputs, "numberOfWorkers"),
		}
	case "aws:dms/replicationInstance:ReplicationInstance":
		return &model.Resource{
			Type:         "dms_replication_instance",
			Name:         name,
			InstanceType: pulumiString(inputs, "replicationInstanceClass"),
			MultiAZ:      pulumiBool(inputs, "multiAz"),
		}
	// aws:dms/replicationConfig:ReplicationConfig is DMS's newer serverless
	// replication mode — see parser.go's "aws_dms_replication_config" case
	// for the real per-DCU-hour pricing model this feeds.
	// computeConfig.minCapacityUnits/multiAz mirror Terraform's
	// compute_config.min_capacity_units/multi_az exactly (confirmed against
	// the real pulumi-aws schema's
	// aws:dms/ReplicationConfigComputeConfig:ReplicationConfigComputeConfig
	// type).
	case "aws:dms/replicationConfig:ReplicationConfig":
		computeConfig := pulumiNestedMap(inputs, "computeConfig")
		return &model.Resource{
			Type:        "dms_replication_config",
			Name:        name,
			MinCapacity: pulumiFloat(computeConfig, "minCapacityUnits"),
			MultiAZ:     pulumiBool(computeConfig, "multiAz"),
		}
	// aws:synthetics/canary:Canary is priced by CloudWatch Synthetics' real
	// flat per-run rate combined with a real runs/month figure derived from
	// its own declared schedule.expression -- see parser.go's
	// "aws_synthetics_canary" case for the shared pricing model this feeds.
	// schedule.expression mirrors Terraform's schedule.expression exactly
	// (confirmed against the real pulumi-aws schema's
	// aws:synthetics/CanarySchedule:CanarySchedule type, "expression" a
	// required property).
	case "aws:synthetics/canary:Canary":
		schedule := pulumiNestedMap(inputs, "schedule")
		return &model.Resource{
			Type:                               "synthetics_canary",
			Name:                               name,
			SyntheticsCanaryScheduleExpression: pulumiString(schedule, "expression"),
		}
	// aws:emrserverless/application:Application mirrors Terraform's
	// aws_emrserverless_application -- see parser.go's case for the shared
	// pricing model this feeds. initialCapacities is a real list
	// (confirmed against the real pulumi-aws schema's
	// aws:emrserverless/ApplicationInitialCapacity:ApplicationInitialCapacity
	// type), each initialCapacityConfig.workerCount/workerConfiguration.
	// {cpu,memory,disk} mirroring Terraform's
	// initial_capacity_config.worker_count/worker_configuration.
	// {cpu,memory,disk} exactly.
	case "aws:emrserverless/application:Application":
		architecture := pulumiString(inputs, "architecture")
		app := &model.Resource{
			Type:                      "emrserverless_application",
			Name:                      name,
			EMRServerlessArchitecture: architecture,
		}
		for _, ic := range pulumiMapList(inputs, "initialCapacities") {
			icConfig := pulumiNestedMap(ic, "initialCapacityConfig")
			if icConfig == nil {
				continue
			}
			workerConfig := pulumiNestedMap(icConfig, "workerConfiguration")
			app.Children = append(app.Children, model.Resource{
				Type:                        "emrserverless_application_worker_group",
				Name:                        pulumiString(ic, "initialCapacityType"),
				Count:                       pulumiInt(icConfig, "workerCount"),
				EMRServerlessArchitecture:   architecture,
				EMRServerlessWorkerVCPU:     emrServerlessParseWorkerResourceString(pulumiString(workerConfig, "cpu")),
				EMRServerlessWorkerMemoryGB: emrServerlessParseWorkerResourceString(pulumiString(workerConfig, "memory")),
				EMRServerlessWorkerDiskGB:   emrServerlessParseWorkerResourceString(pulumiString(workerConfig, "disk")),
			})
		}
		return app
	// instancePlatform/tenancy mirror aws_ec2_capacity_reservation's
	// instance_platform/tenancy (pkg/parser/parser.go — see its doc
	// comment). Both use the same underlying EC2 API enum values Terraform's
	// instance_platform passes through unmodified, so capacityReservationOS's
	// mapping applies unchanged. Previously left unread entirely here, so a
	// real Pulumi-declared Windows/RHEL/SUSE or dedicated-tenancy
	// reservation silently priced as a cheaper Linux/shared-tenancy one.
	case "aws:ec2/capacityReservation:CapacityReservation":
		count := pulumiInt(inputs, "instanceCount")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:         "ec2_capacity_reservation",
			Name:         name,
			InstanceType: pulumiString(inputs, "instanceType"),
			OS:           capacityReservationOS(pulumiString(inputs, "instancePlatform")),
			Tenancy:      pulumiString(inputs, "tenancy"),
			Count:        count,
		}
	case "aws:codepipeline/pipeline:Pipeline":
		return &model.Resource{Type: "codepipeline", Name: name}
	// aws:redshiftserverless/workgroup:Workgroup: same real base_capacity
	// dispatch as aws_redshiftserverless_workgroup in parser.go (see its
	// doc comment).
	case "aws:redshiftserverless/workgroup:Workgroup":
		baseCapacity := pulumiInt(inputs, "baseCapacity")
		if baseCapacity <= 0 {
			baseCapacity = 128
		}
		return &model.Resource{Type: "redshiftserverless_workgroup", Name: name, Count: baseCapacity}
	// aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput: same
	// dispatch as aws_bedrock_provisioned_model_throughput in parser.go (see
	// bedrockModelCatalogKey's doc comment) — modelArn/commitmentDuration are
	// Pulumi's camelCase names for Terraform's model_arn/commitment_duration.
	case "aws:bedrock/provisionedModelThroughput:ProvisionedModelThroughput":
		modelUnits := pulumiInt(inputs, "modelUnits")
		if modelUnits <= 0 {
			modelUnits = 1
		}
		resourceType := "bedrock_provisioned_throughput"
		key, ok := bedrockModelCatalogKey(
			pulumiString(inputs, "modelArn"),
			pulumiString(inputs, "commitmentDuration"),
		)
		if !ok {
			resourceType = "bedrock_provisioned_throughput_unresolved"
		}
		return &model.Resource{
			Type:         resourceType,
			Name:         name,
			InstanceType: key,
			Count:        modelUnits,
		}
	default:
		// Same generic fallback the Terraform/CloudFormation converters
		// already have — see normalizeCFNResourceType's doc comment in
		// cloudformation.go for why this exists (a resource type with no
		// explicit mapping stays visible/counted, priced $0, instead of
		// vanishing via a bare "return nil"). Non-"aws:" tokens (a different
		// provider) are still dropped.
		generic := normalizePulumiResourceType(res.Type)
		if generic == "" {
			return nil
		}
		return &model.Resource{Type: generic, Name: name}
	}
}

// normalizePulumiResourceType turns a Pulumi AWS provider type token
// ("aws:<module>/<resource>:<ClassName>", e.g.
// "aws:batch/computeEnvironment:ComputeEnvironment") into a lowercase,
// underscore-joined generic type string ("batch_computeenvironment") — the
// Pulumi equivalent of normalizeCFNResourceType. Same "deliberately simple,
// never expected to match a real catalog key" scope.
func normalizePulumiResourceType(token string) string {
	provider, rest, ok := strings.Cut(token, ":")
	if !ok || provider != "aws" {
		return ""
	}
	moduleAndResource, _, ok := strings.Cut(rest, ":")
	if !ok || moduleAndResource == "" {
		return ""
	}
	return strings.ToLower(strings.ReplaceAll(moduleAndResource, "/", "_"))
}

// pulumiResourceName extracts the resource's own logical name from its URN
// ("urn:pulumi:stack::project::type::name"), the last "::"-separated segment.
func pulumiResourceName(urn string) string {
	idx := strings.LastIndex(urn, "::")
	if idx == -1 || idx+2 >= len(urn) {
		return urn
	}
	return urn[idx+2:]
}

// pulumiTags extracts a resource's "tags" input into the same
// map[string]string shape getTags produces for Terraform input, so the
// policy engine's tag-based rules (see pkg/policy) work identically
// regardless of input format. Pulumi's AWS provider represents tags as a
// plain string-keyed object (like Terraform's, unlike CloudFormation's
// "[{Key,Value}]" list), so this is a straight type assertion rather than
// cfnTags' list-walk.
func pulumiTags(inputs map[string]interface{}) map[string]string {
	raw, ok := inputs["tags"]
	if !ok {
		return nil
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		return nil
	}
	tags := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			tags[k] = s
		}
	}
	if len(tags) == 0 {
		return nil
	}
	return tags
}

// pulumiSecretSig is the marker key/value of a secret in a Pulumi stack
// export: {"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
// "ciphertext": "..."}, or "plaintext" (the value, JSON-encoded) with
// `pulumi stack export --show-secrets`.
const (
	pulumiSecretSigKey   = "4dabf18193072939515e22adb298388d"
	pulumiSecretSigValue = "1b47061264138c4ac30d75fd1eb44270"
)

// pulumiUnwrapSecret returns v itself when it isn't a secret; for a secret,
// secret is true and value is the decoded plaintext when readable.
func pulumiUnwrapSecret(v interface{}) (value interface{}, secret, readable bool) {
	m, ok := v.(map[string]interface{})
	if !ok || m[pulumiSecretSigKey] != pulumiSecretSigValue {
		return v, false, true
	}
	plain, ok := m["plaintext"].(string)
	if !ok {
		return nil, true, false
	}
	var decoded interface{}
	if err := json.Unmarshal([]byte(plain), &decoded); err != nil {
		return nil, true, false
	}
	return decoded, true, true
}

func pulumiString(inputs map[string]interface{}, key string) string {
	if raw, ok := inputs[key]; ok {
		if s, ok := raw.(string); ok {
			return s
		}
	}
	return ""
}

// medialiveOutputChildFromPulumiVideoDescription is the Pulumi equivalent
// of pkg/parser/parser.go's medialiveOutputChildFromVideoDescription — see
// that function's doc comment for why only h264Settings/h265Settings are
// handled.
func medialiveOutputChildFromPulumiVideoDescription(vd map[string]interface{}, channelClass string) *model.Resource {
	codecSettings := pulumiNestedMap(vd, "codecSettings")
	name := pulumiString(vd, "name")
	width := pulumiInt(vd, "width")
	height := pulumiInt(vd, "height")

	if h264 := pulumiNestedMap(codecSettings, "h264Settings"); h264 != nil {
		return &model.Resource{
			Type:                        "medialive_channel_output",
			Name:                        name,
			InstanceType:                "avc",
			MediaLiveChannelClass:       channelClass,
			MediaLiveOutputWidth:        width,
			MediaLiveOutputHeight:       height,
			MediaLiveOutputBitrateBps:   pulumiInt(h264, "bitrate"),
			MediaLiveOutputFramerate:    medialiveFramerateFromFraction(pulumiFloat(h264, "framerateNumerator"), pulumiFloat(h264, "framerateDenominator")),
			MediaLiveOutputQualityLevel: pulumiString(h264, "qualityLevel"),
		}
	}
	if h265 := pulumiNestedMap(codecSettings, "h265Settings"); h265 != nil {
		return &model.Resource{
			Type:                      "medialive_channel_output",
			Name:                      name,
			InstanceType:              "hevc",
			MediaLiveChannelClass:     channelClass,
			MediaLiveOutputWidth:      width,
			MediaLiveOutputHeight:     height,
			MediaLiveOutputBitrateBps: pulumiInt(h265, "bitrate"),
			MediaLiveOutputFramerate:  medialiveFramerateFromFraction(pulumiFloat(h265, "framerateNumerator"), pulumiFloat(h265, "framerateDenominator")),
		}
	}
	return nil
}

// fsxExtrasPulumi is fsxExtrasTF's Pulumi counterpart — pulls
// deploymentType / total throughput / user-provisioned SSD IOPS from an
// aws.fsx.*FileSystem's inputs. See fsxExtrasTF's doc comment.
func fsxExtrasPulumi(inputs map[string]interface{}) (deploymentType string, totalThroughput, provisionedIOPS int) {
	deploymentType = strings.ToUpper(strings.TrimSpace(pulumiString(inputs, "deploymentType")))
	totalThroughput = fsxTotalThroughput(
		pulumiInt(inputs, "throughputCapacity"),
		pulumiInt(inputs, "throughputCapacityPerHaPair"),
		pulumiInt(inputs, "haPairs"),
	)
	if blk := pulumiNestedMap(inputs, "diskIopsConfiguration"); blk != nil &&
		strings.EqualFold(pulumiString(blk, "mode"), "USER_PROVISIONED") {
		provisionedIOPS = pulumiInt(blk, "iops")
	}
	return
}

// fsxLustreExtrasPulumi is fsxLustreExtrasTF's Pulumi counterpart (see its
// doc comment) — pulumi-aws's aws.fsx.LustreFileSystem inputs mirror
// Terraform's schema field-for-field (storageType, perUnitStorageThroughput,
// driveCacheType), just camelCased.
func fsxLustreExtrasPulumi(inputs map[string]interface{}) (storageType string, throughput int) {
	storageType = strings.ToLower(strings.TrimSpace(pulumiString(inputs, "storageType")))
	if storageType == "" {
		storageType = "ssd"
	}
	if storageType == "hdd" && strings.EqualFold(pulumiString(inputs, "driveCacheType"), "READ") {
		storageType = "hdd_read"
	}
	throughput = pulumiInt(inputs, "perUnitStorageThroughput")
	return
}

// pulumiNestedMap reads a nested object input (e.g. aws.emr.Cluster's
// masterInstanceGroup) — Pulumi's state JSON represents these as a plain
// object, unlike Terraform's list-wrapped blocks (see getNestedBlock in
// parser.go). Returns nil if the key is absent or isn't an object.
func pulumiNestedMap(inputs map[string]interface{}, key string) map[string]interface{} {
	if raw, ok := inputs[key]; ok {
		if m, ok := raw.(map[string]interface{}); ok {
			return m
		}
	}
	return nil
}

// pulumiMapList reads a repeated object-list input (e.g.
// aws:dynamodb/table:Table's globalSecondaryIndexes/replicas) — mirrors
// pkg/parser/parser.go's getBlockList for Terraform's equivalent repeated
// blocks.
func pulumiMapList(inputs map[string]interface{}, key string) []map[string]interface{} {
	raw, ok := inputs[key]
	if !ok {
		return nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	blocks := make([]map[string]interface{}, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]interface{}); ok {
			blocks = append(blocks, m)
		}
	}
	return blocks
}

// pulumiDynamoGSICapacity sums a provisioned-mode aws:dynamodb/table:Table's
// globalSecondaryIndexes' own readCapacity/writeCapacity — the Pulumi
// equivalent of Terraform's dynamoGSICapacity (pkg/parser/parser.go), same
// reasoning documented on model.Resource.DynamoGSIRCU/DynamoGSIWCU.
func pulumiDynamoGSICapacity(inputs map[string]interface{}) (rcu, wcu int) {
	for _, gsi := range pulumiMapList(inputs, "globalSecondaryIndexes") {
		rcu += pulumiInt(gsi, "readCapacity")
		wcu += pulumiInt(gsi, "writeCapacity")
	}
	return rcu, wcu
}

// pulumiStringListFirst reads the first element of a list-shaped input
// (e.g. aws.eks.NodeGroup's instanceTypes) — same "take the first element"
// behavior getString already has for Terraform's list attributes.
func pulumiStringListFirst(inputs map[string]interface{}, key string) string {
	raw, ok := inputs[key]
	if !ok {
		return ""
	}
	list, ok := raw.([]interface{})
	if !ok || len(list) == 0 {
		return ""
	}
	s, _ := list[0].(string)
	return s
}

// pulumiStringListLen returns a string-list input's real element count
// (e.g. subnetIds) — unlike pulumiStringListFirst, this doesn't discard the
// rest of the list.
func pulumiStringListLen(inputs map[string]interface{}, key string) int {
	raw, ok := inputs[key]
	if !ok {
		return 0
	}
	list, ok := raw.([]interface{})
	if !ok {
		return 0
	}
	return len(list)
}

// pulumiStringList returns every element of a string-list input (e.g.
// subjectAlternativeNames) — unlike pulumiStringListLen, keeps the actual
// values, not just the count.
func pulumiStringList(inputs map[string]interface{}, key string) []string {
	raw, ok := inputs[key]
	if !ok {
		return nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// pulumiBackupRetentionDays is backupRetentionPeriod, or AWS's default
// when it isn't declared (see awsDefaultBackupRetentionDays).
func pulumiBackupRetentionDays(inputs map[string]interface{}) int {
	if v, ok := inputs["backupRetentionPeriod"]; !ok || v == nil {
		return awsDefaultBackupRetentionDays
	}
	return pulumiInt(inputs, "backupRetentionPeriod")
}

func pulumiInt(inputs map[string]interface{}, key string) int {
	if raw, ok := inputs[key]; ok {
		if f, ok := raw.(float64); ok {
			return int(f)
		}
	}
	return 0
}

// pulumiIsExplicitZeroInt reports whether key is present AND holds a numeric
// JSON value equal to 0 -- the Pulumi counterpart to parser.go's
// isExplicitZeroInt. Used at the desiredCapacity/desiredCount/desiredSize/
// desiredVcpus scale-to-zero checks so a null (which decodes to nil, not
// float64(0)) isn't misread as an intentional zero and priced at $0.
func pulumiIsExplicitZeroInt(inputs map[string]interface{}, key string) bool {
	raw, ok := inputs[key]
	if !ok {
		return false
	}
	f, ok := raw.(float64)
	return ok && f == 0
}

// pulumiFloat mirrors pulumiInt but preserves a fractional value — needed
// for scalingConfiguration.minCapacity (Aurora Serverless v1's ACU floor),
// the same reason pkg/parser/parser.go's getFloat exists alongside getInt.
func pulumiFloat(inputs map[string]interface{}, key string) float64 {
	if raw, ok := inputs[key]; ok {
		if f, ok := raw.(float64); ok {
			return f
		}
	}
	return 0
}

// pulumiNumericString mirrors parser.go's getNumericString for a Pulumi
// input Terraform's own real provider schema types as a string but that
// always holds a plain number (e.g. aws.ecs.TaskDefinition's cpu/memory,
// same TypeString-in-the-schema reasoning as getNumericString's doc
// comment).
func pulumiNumericString(inputs map[string]interface{}, key string) float64 {
	raw, ok := inputs[key]
	if !ok {
		return 0
	}
	s, ok := raw.(string)
	if !ok {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return f
}

func pulumiBool(inputs map[string]interface{}, key string) bool {
	if raw, ok := inputs[key]; ok {
		if b, ok := raw.(bool); ok {
			return b
		}
	}
	return false
}

func pulumiThrottles(settings map[string]interface{}) bool {
	return pulumiFloat(settings, "throttlingRateLimit") > 0 || pulumiFloat(settings, "throttlingBurstLimit") > 0
}
