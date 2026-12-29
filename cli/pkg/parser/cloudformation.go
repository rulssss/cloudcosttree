package parser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// cfnTemplate is the subset of a CloudFormation template this tool reads:
// Parameters (so a "Ref" to a parameter with a Default can be resolved) and
// Resources.
type cfnTemplate struct {
	Parameters map[string]cfnParameter `json:"Parameters"`
	Resources  map[string]cfnResource  `json:"Resources"`
}

type cfnParameter struct {
	Type    string      `json:"Type"`
	Default interface{} `json:"Default"`
}

type cfnResource struct {
	Type       string                 `json:"Type"`
	Properties map[string]interface{} `json:"Properties"`
	// DependsOn is CloudFormation's own explicit resource-dependency
	// attribute (real, always-available on every resource type — same
	// role Terraform's depends_on plays) -- the real CFN spec accepts
	// either a single logical ID string or a list of them, so this is
	// left as interface{} and normalized by cfnDependsOnList.
	DependsOn interface{} `json:"DependsOn"`
}

// cfnDependsOnList normalizes cfnResource.DependsOn's two real accepted
// shapes (a bare string, or a list of strings) into a slice.
func cfnDependsOnList(raw interface{}) []string {
	switch v := raw.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// cfnNode is loadCloudFormationBytes' tree-building scratch structure --
// mirrors pkg/parser/parser.go's terraformNode for Terraform's own
// depends_on-based nesting, applied here to CloudFormation's equivalent
// explicit DependsOn attribute (see cfnResource.DependsOn's doc comment).
// CloudFormation has no module concept, so there's no equivalent of
// Terraform's module-folding pass -- a resource with no DependsOn-resolved
// parent simply stays a top-level sibling.
type cfnNode struct {
	id       string
	resource model.Resource
	children []*cfnNode
}

func cfnToModelResource(n *cfnNode) model.Resource {
	resource := n.resource
	if len(n.children) == 0 {
		return resource
	}
	resource.Children = make([]model.Resource, 0, len(n.children))
	for _, child := range n.children {
		resource.Children = append(resource.Children, cfnToModelResource(child))
	}
	return resource
}

// loadCloudFormationBytes converts a CloudFormation template's Resources
// section into model.Infrastructure. Property values set via "Ref" to a
// template Parameter are resolved against that parameter's Default (or an
// entry in paramOverrides, which — for parameters with no Default, i.e. ones
// that must be supplied at deploy time — take precedence over it, the same
// role a tfvars file plays for Terraform). Any other intrinsic function
// (Fn::GetAtt/Fn::Sub/Fn::FindInMap/Fn::If/...) is left unresolved, which,
// same as the YAML/JSON/Terraform paths, surfaces as a normal validation
// error (e.g. "ec2 resource requires instance_type") when the field was
// actually required, rather than silently mispricing the resource.
func loadCloudFormationBytes(data []byte, paramOverrides map[string]interface{}) (model.Infrastructure, error) {
	var tmpl cfnTemplate
	if err := json.Unmarshal(data, &tmpl); err != nil {
		return model.Infrastructure{}, i18n.Errorf("parse cloudformation template: %w", err)
	}

	setSAMNotice(tmpl.Resources)
	params := resolveCFNParams(tmpl.Parameters, paramOverrides)
	crossRefs := buildCFNCrossRefIndex(tmpl.Resources, params)

	// Sorted, not map-iteration order -- tmpl.Resources is a Go map, whose
	// iteration order is randomized; walking it directly (as this used to)
	// made both the flat resource list AND (once DependsOn nesting was
	// added) which of several DependsOn candidates wins non-deterministic
	// across runs of the exact same template.
	logicalIDs := make([]string, 0, len(tmpl.Resources))
	for logicalID := range tmpl.Resources {
		logicalIDs = append(logicalIDs, logicalID)
	}
	sort.Strings(logicalIDs)

	nodes := make(map[string]*cfnNode, len(logicalIDs))
	flat := make([]model.Resource, 0, len(logicalIDs))
	for _, logicalID := range logicalIDs {
		if isSAM(tmpl.Resources[logicalID]) {
			continue // in the notice instead: as a resource it would show "(free)"
		}
		converted := convertCFNResource(logicalID, tmpl.Resources[logicalID], params, crossRefs)
		if converted == nil {
			continue
		}
		nodes[logicalID] = &cfnNode{id: logicalID, resource: *converted}
		flat = append(flat, *converted)
	}
	if len(flat) == 0 {
		if samNotice != "" {
			return model.Infrastructure{}, i18n.Errorf("cloudformation template contains %w: %s", ErrNoSupportedResources, samNotice)
		}
		return model.Infrastructure{}, i18n.Errorf("cloudformation template contains %w", ErrNoSupportedResources)
	}
	applyAPIGatewayLambdaProxyTargetsCFN(flat, cfnAPIGatewayLambdaProxyTargets(tmpl.Resources, params))

	// Re-attach applyAPIGatewayLambdaProxyTargetsCFN's mutations (it only
	// ever sets APIGatewayLambdaProxySimpleTarget on "api_gateway" nodes,
	// matched by Name) back onto the node graph before nesting -- flat and
	// nodes were built from the same sorted logicalIDs walk, in the same
	// relative order, so a second pass by Name is enough.
	targetByName := map[string]string{}
	for _, r := range flat {
		if r.Type == "api_gateway" && r.APIGatewayLambdaProxySimpleTarget != "" {
			targetByName[r.Name] = r.APIGatewayLambdaProxySimpleTarget
		}
	}
	for _, n := range nodes {
		if n.resource.Type == "api_gateway" {
			if target, ok := targetByName[n.resource.Name]; ok {
				n.resource.APIGatewayLambdaProxySimpleTarget = target
			}
		}
	}

	markCFNDeployTimeHandlers(tmpl.Resources, nodes)
	markCFNCloudMapInstances(tmpl.Resources, nodes)
	for id, res := range tmpl.Resources {
		if n := nodes[id]; n != nil && res.Type == "AWS::Cognito::UserPool" {
			n.resource.CognitoUserPoolTier = cfnString(res.Properties, params, "UserPoolTier")
		}
	}

	parented := map[string]bool{}
	for _, logicalID := range logicalIDs {
		n := nodes[logicalID]
		if n == nil {
			continue
		}
		for _, dep := range cfnDependsOnList(tmpl.Resources[logicalID].DependsOn) {
			parent := nodes[dep]
			if parent == nil {
				continue
			}
			// A DependsOn on an IAM role/policy only orders the deploy
			// (CDK adds one from every Lambda and ECS task to its role's
			// policy): it is not a containment relationship, and nesting
			// under it made the policy show the child's cost.
			if strings.HasPrefix(parent.resource.Type, "iam_") {
				continue
			}
			parent.children = append(parent.children, n)
			parented[logicalID] = true
			break
		}
	}

	resources := make([]model.Resource, 0, len(nodes))
	for _, logicalID := range logicalIDs {
		if parented[logicalID] {
			continue
		}
		if n := nodes[logicalID]; n != nil {
			resources = append(resources, cfnToModelResource(n))
		}
	}

	infra := model.Infrastructure{
		Name:      "cloudformation",
		Provider:  "aws",
		Resources: resources,
	}

	return finalizeInfrastructure(infra)
}

// loadCFNParamsFile reads an optional --params JSON file, supplying values
// for template Parameters that have no Default (and can't be resolved any
// other way, since this tool doesn't evaluate a live stack). It is either an
// object ({"ParamName": value, ...}) or the list the AWS CLI takes in
// --parameters ([{"ParameterKey": ..., "ParameterValue": ...}, ...]).
// Returns nil, nil when path is empty, so callers don't need to special-case
// "no --params given".
func loadCFNParamsFile(path string) (map[string]interface{}, error) {
	values, _, err := readCFNParamsFile(path)
	return values, err
}

// PreviousValueParams names, sorted, the parameters the --params file at
// path sets to UsePreviousValue: the value the stack already has, which the
// file doesn't say. loadCFNParamsFile leaves them out.
func PreviousValueParams(path string) ([]string, error) {
	_, previous, err := readCFNParamsFile(path)
	return previous, err
}

func readCFNParamsFile(path string) (values map[string]interface{}, previous []string, err error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, i18n.Errorf("could not read parameters file %s: %w", path, err)
	}

	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		if err := json.Unmarshal(data, &values); err != nil {
			return nil, nil, i18n.Errorf("could not parse parameters file %s: %w", path, err)
		}
		return values, nil, nil
	}

	var list []struct {
		ParameterKey     string
		ParameterValue   interface{}
		UsePreviousValue bool
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, nil, i18n.Errorf("could not parse parameters file %s: %w", path, err)
	}
	values = make(map[string]interface{}, len(list))
	for i, p := range list {
		switch {
		case p.ParameterKey == "":
			return nil, nil, i18n.Errorf("parameters file %s: entry %d has no ParameterKey", path, i+1)
		case p.UsePreviousValue:
			previous = append(previous, p.ParameterKey)
		case p.ParameterValue == nil:
			return nil, nil, i18n.Errorf("parameters file %s: %s has no ParameterValue", path, p.ParameterKey)
		default:
			values[p.ParameterKey] = p.ParameterValue
		}
	}
	sort.Strings(previous)
	return values, previous, nil
}

// resolveCFNParams merges each template Parameter's Default with an
// explicit override of the same name, override winning — this is what lets
// --params supply values for parameters that have no Default at all.
func resolveCFNParams(templateParams map[string]cfnParameter, overrides map[string]interface{}) map[string]interface{} {
	values := make(map[string]interface{}, len(templateParams)+len(overrides))
	for name, p := range templateParams {
		if p.Default != nil {
			values[name] = p.Default
		}
	}
	for name, v := range overrides {
		values[name] = v
	}
	return values
}

// resolveCFNValue resolves a property's raw JSON value against params when
// it's a `{"Ref": "ParamName"}` intrinsic, returning it unchanged otherwise
// (a literal value, or an unsupported intrinsic left as-is — cfnString/
// cfnInt/cfnBool's type assertions then simply fail to match it, same as an
// absent property).
func resolveCFNValue(raw interface{}, params map[string]interface{}) interface{} {
	m, ok := raw.(map[string]interface{})
	if !ok || len(m) != 1 {
		return raw
	}
	refName, ok := m["Ref"].(string)
	if !ok {
		return raw
	}
	if value, ok := params[refName]; ok {
		return value
	}
	return raw
}

// cfnCrossRefIndex resolves the two cross-references this parser's
// Terraform equivalent makes (see launchTemplateIndex and
// sagemakerEndpointConfigIndex in parser.go) for CloudFormation input, keyed
// by logical ID rather than by real, post-apply "id"/"name" — a
// CloudFormation template is parsed statically (no live stack, see
// loadCloudFormationBytes's doc comment), so a LaunchTemplateId/
// EndpointConfigName property is only ever resolvable when it's a `{"Ref":
// "..."}"` intrinsic pointing at another resource declared in the same
// template; anything else (a literal name, an unsupported intrinsic like
// Fn::ImportValue) leaves the cross-reference unresolved, same as an
// unapplied Terraform plan leaves launchTemplateIndex's real "id" unknown.
type cfnCrossRefIndex struct {
	launchTemplateInstanceType map[string]string
	launchConfigInstanceType   map[string]string
	sagemakerEndpointConfig    map[string][]sagemakerEndpointVariant
	// launchTemplateBlockDevices/launchConfigBlockDevices map an
	// AWS::EC2::LaunchTemplate's/AWS::AutoScaling::LaunchConfiguration's own
	// logical ID (round 28) to its real declared EBS volumes -- the CFN
	// counterpart to parser.go's launchTemplateIndex.blockDevicesByID/
	// blockDevicesByConfigName (see ebsChildrenFromBlockDevices' doc
	// comment), joined the same logical-ID-Ref way as
	// launchTemplateInstanceType/launchConfigInstanceType above.
	launchTemplateBlockDevices map[string][]blockDeviceSpec
	launchConfigBlockDevices   map[string][]blockDeviceSpec
	// launchTemplateImage/launchConfigImage map the same logical IDs to
	// their ImageId (model.Resource.ImageID; see ami_platform.go).
	launchTemplateImage map[string]string
	launchConfigImage   map[string]string
	// docdbClusterStorageType/neptuneClusterStorageType map an
	// AWS::DocDB::DBCluster's (respectively AWS::Neptune::DBCluster's) own
	// logical ID to its declared StorageType property — the CFN counterpart
	// to parser.go's buildClusterStorageTypeIndex (see its doc comment). The
	// join key here is the logical ID itself (a DBInstance's
	// DBClusterIdentifier is typically a {"Ref": "..."} to the cluster's
	// logical ID, resolved via cfnRefLogicalID), unlike Terraform/Pulumi's
	// real applied cluster_identifier string join.
	docdbClusterStorageType   map[string]string
	neptuneClusterStorageType map[string]string
	// rdsClusterServerlessACU/neptuneClusterServerlessNCU map an
	// AWS::RDS::DBCluster's (respectively AWS::Neptune::DBCluster's) own
	// logical ID to its declared Serverless v2/Serverless MinCapacity — the
	// CFN counterpart to parser.go's buildClusterServerlessACUIndex (see its
	// doc comment), joined the same logical-ID-Ref way as
	// docdbClusterStorageType above. RDS's property is
	// "ServerlessV2ScalingConfiguration.MinCapacity"; Neptune's is the
	// differently-named "ServerlessScalingConfiguration.MinCapacity" (no
	// "V2" — confirmed against the live CloudFormation registry resource
	// schemas for both types, they genuinely don't share a property name
	// here despite Terraform's identical serverlessv2_scaling_configuration
	// block for both).
	rdsClusterServerlessACU     map[string]float64
	neptuneClusterServerlessNCU map[string]float64
	// rdsClusterStorageType maps an AWS::RDS::DBCluster's logical ID to its
	// declared StorageType ("aurora" | "aurora-iopt1"). Aurora
	// I/O-Optimized's per-instance compute rate is an exact +30% over
	// Standard; the property is cluster-level, so a member DBInstance's
	// rate is looked up via this — joined the same DBClusterIdentifier-Ref
	// way as rdsClusterServerlessACU above.
	rdsClusterStorageType map[string]string
	// rdsClusterEngine maps an AWS::RDS::DBCluster's logical ID to its
	// Engine/EngineVersion/EngineLifecycleSupport, inherited by member
	// DBInstances for the Extended Support surcharge.
	rdsClusterEngine map[string]clusterEngineAttrs
	// lambdaFunctionArchitecture maps an AWS::Lambda::Function's own logical
	// ID to its real declared Architectures (see lambdaArchitectureFrom) —
	// the CFN counterpart to parser.go's lambdaFunctionArchitectureIndex/
	// pulumiCrossRefIndex.lambdaFunctionArchitecture (round 29). Joined the
	// same logical-ID-Ref way as docdbClusterStorageType above: an
	// AWS::Lambda::Alias's FunctionName is typically a {"Ref": "..."} to
	// the function's logical ID (confirmed real CloudFormation behavior —
	// AWS::Lambda::Function's own Ref intrinsic resolves to its
	// FunctionName, see cfnAPIGatewayLambdaProxyTargets' doc comment), not
	// its real resolved FunctionName string.
	lambdaFunctionArchitecture map[string]string
	// taskDefinitionFargateSize maps an AWS::ECS::TaskDefinition's own
	// logical ID to its Fargate size — the CFN counterpart to parser.go's
	// taskDefinitionFargateIndex (round 29). AWS::ECS::Service's own
	// TaskDefinition property is confirmed (schema.cloudformation.
	// us-east-1.amazonaws.com/aws-ecs-service.json) to accept a name or
	// ARN, and Ref on AWS::ECS::TaskDefinition is CloudFormation's own
	// documented, recommended way to supply it (Ref resolves to the real
	// task definition ARN) — so, same logical-ID-Ref join as
	// docdbClusterStorageType above, this is keyed by logical ID rather
	// than by resolved family/ARN string the way Terraform's plan-time and
	// state-file matching both need to be.
	taskDefinitionFargateSize map[string]taskDefinitionFargateSize
	// referencedFargateTaskDefinitions is the set of AWS::ECS::TaskDefinition
	// logical IDs at least one AWS::ECS::Service in this same template
	// successfully resolves via taskDefinitionFargateSize above — the CFN
	// counterpart to parser.go's referencedFargateTaskDefinitions, same
	// double-count-suppression purpose (see its doc comment).
	referencedFargateTaskDefinitions map[string]bool
	// eipAssociatedInstances is the set of AWS::EC2::Instance logical IDs an
	// AWS::EC2::EIP (InstanceId) or AWS::EC2::EIPAssociation (InstanceId) in
	// this template attaches an Elastic IP to. AWS releases the instance's
	// auto-assigned public IPv4 when an Elastic IP is associated, so such an
	// instance's PublicIPv4 is forced false to avoid double-billing the one
	// address (the EIP resource keeps its own charge) — the CFN counterpart
	// to parser.go's eipAssociatedInstanceAddrs. Ref-only, like every other
	// cross-reference in this index: InstanceId is near-universally
	// {"Ref": "<instance logical id>"} (Ref on AWS::EC2::Instance resolves to
	// its instance id).
	eipAssociatedInstances map[string]bool
	// clientVPNAssociationCount maps an AWS::EC2::ClientVpnEndpoint's own
	// logical ID to how many AWS::EC2::ClientVpnTargetNetworkAssociation
	// resources reference it via ClientVpnEndpointId (Ref) — the CFN
	// counterpart to parser.go's buildClientVPNAssociationIndex/
	// clientVPNAssociationCounts (see their doc comments for why: AWS bills
	// the endpoint-hours rate per associated subnet, not per endpoint).
	clientVPNAssociationCount map[string]int
	// amplifyWAFApps holds the logical ID of every AWS::Amplify::App an
	// AWS::WAFv2::WebACLAssociation's ResourceArn points at ({"Ref": app},
	// whose value is the app ARN per the registry schema's primaryIdentifier,
	// or Fn::GetAtt [app, Arn]) — the CFN counterpart to parser.go's
	// buildAmplifyWAFIndex/amplifyWAFApps (Amplify's per-app firewall fee).
	amplifyWAFApps map[string]bool
	// rdsInstanceSourceAttrs maps an AWS::RDS::DBInstance's own logical ID to
	// its declared storage/engine attributes, so a read replica
	// (SourceDBInstanceIdentifier = {"Ref": "<source logical id>"}) can
	// inherit the allocated storage, engine, storage type and IOPS the
	// idiomatic replica declaration omits — the CFN counterpart to
	// parser.go's rdsReplicaSourceAttributes. Ref-only, like every other
	// cross-reference in this index.
	rdsInstanceSourceAttrs map[string]rdsReplicaSourceAttrs
}

// buildCFNCrossRefIndex scans every template resource once before
// conversion, indexing AWS::EC2::LaunchTemplate/AWS::AutoScaling::
// LaunchConfiguration and AWS::SageMaker::EndpointConfig by their own
// logical ID — the join key an AWS::AutoScaling::AutoScalingGroup or
// AWS::SageMaker::Endpoint references them by by via Ref.
func buildCFNCrossRefIndex(all map[string]cfnResource, params map[string]interface{}) cfnCrossRefIndex {
	idx := cfnCrossRefIndex{
		launchTemplateInstanceType:       map[string]string{},
		launchConfigInstanceType:         map[string]string{},
		sagemakerEndpointConfig:          map[string][]sagemakerEndpointVariant{},
		docdbClusterStorageType:          map[string]string{},
		neptuneClusterStorageType:        map[string]string{},
		rdsClusterStorageType:            map[string]string{},
		rdsClusterEngine:                 map[string]clusterEngineAttrs{},
		rdsClusterServerlessACU:          map[string]float64{},
		neptuneClusterServerlessNCU:      map[string]float64{},
		launchTemplateBlockDevices:       map[string][]blockDeviceSpec{},
		launchTemplateImage:              map[string]string{},
		launchConfigImage:                map[string]string{},
		launchConfigBlockDevices:         map[string][]blockDeviceSpec{},
		lambdaFunctionArchitecture:       map[string]string{},
		taskDefinitionFargateSize:        map[string]taskDefinitionFargateSize{},
		referencedFargateTaskDefinitions: map[string]bool{},
		eipAssociatedInstances:           map[string]bool{},
		rdsInstanceSourceAttrs:           map[string]rdsReplicaSourceAttrs{},
		clientVPNAssociationCount:        map[string]int{},
		amplifyWAFApps:                   map[string]bool{},
	}
	for logicalID, r := range all {
		switch r.Type {
		case "AWS::EC2::EIP", "AWS::EC2::EIPAssociation":
			if instanceID, ok := cfnRefLogicalID(r.Properties["InstanceId"]); ok {
				idx.eipAssociatedInstances[instanceID] = true
			}
		case "AWS::EC2::ClientVpnTargetNetworkAssociation":
			if endpointID, ok := cfnRefLogicalID(r.Properties["ClientVpnEndpointId"]); ok {
				idx.clientVPNAssociationCount[endpointID]++
			}
		case "AWS::WAFv2::WebACLAssociation":
			// Only kept when the target is an AWS::Amplify::App (checked in
			// the app's own case), so a Ref to a load balancer or API stage
			// never adds the Amplify fee.
			target, ok := cfnRefLogicalID(r.Properties["ResourceArn"])
			if !ok {
				target = cfnGetAttTarget(r.Properties["ResourceArn"])
			}
			if target != "" {
				idx.amplifyWAFApps[target] = true
			}
		// Every standalone AWS::RDS::DBInstance's declared storage/engine, so
		// a read replica pointing at it via SourceDBInstanceIdentifier can
		// inherit what the idiomatic replica declaration omits (see
		// cfnCrossRefIndex.rdsInstanceSourceAttrs). Cluster members
		// (DBClusterIdentifier set) never carry these — skipped.
		case "AWS::RDS::DBInstance":
			if _, isClusterMember := r.Properties["DBClusterIdentifier"]; isClusterMember {
				continue
			}
			idx.rdsInstanceSourceAttrs[logicalID] = rdsReplicaSourceAttrs{
				engine:        cfnString(r.Properties, params, "Engine"),
				licenseModel:  cfnString(r.Properties, params, "LicenseModel"),
				volumeType:    cfnString(r.Properties, params, "StorageType"),
				sizeGB:        cfnInt(r.Properties, params, "AllocatedStorage"),
				rawIOPS:       cfnInt(r.Properties, params, "Iops"),
				rawThroughput: cfnFloat(r.Properties, params, "StorageThroughput"),
				engineVersion: cfnString(r.Properties, params, "EngineVersion"),
				esDisabled:    extendedSupportDisabled(cfnString(r.Properties, params, "EngineLifecycleSupport")),
			}
		case "AWS::Lambda::Function":
			if arch := lambdaArchitectureFrom(cfnStringList(r.Properties, params, "Architectures")); arch != "" {
				idx.lambdaFunctionArchitecture[logicalID] = arch
			}
		// AWS::ECS::TaskDefinition's real Cpu/Memory mean Fargate pricing
		// when RequiresCompatibilities allows FARGATE; with EC2 too it is
		// marked mixed and only a service declaring Fargate takes it — same
		// reasoning as parser.go's buildTaskDefinitionFargateIndex doc comment.
		case "AWS::ECS::TaskDefinition":
			compat := cfnStringList(r.Properties, params, "RequiresCompatibilities")
			if ecsCompatExcludesFargate(compat) {
				idx.taskDefinitionFargateSize[logicalID] = taskDefinitionFargateSize{ec2Only: true}
				continue
			}
			fargate, mixed := ecsFargateCompatibility(compat)
			if !fargate {
				continue
			}
			cpuUnits := cfnFloat(r.Properties, params, "Cpu")
			memoryMB := cfnFloat(r.Properties, params, "Memory")
			if cpuUnits <= 0 || memoryMB <= 0 {
				continue
			}
			runtimePlatform := cfnNestedMap(r.Properties, "RuntimePlatform")
			idx.taskDefinitionFargateSize[logicalID] = taskDefinitionFargateSize{
				vcpu:               cpuUnits / 1024,
				memGB:              memoryMB / 1024,
				ephemeralStorageGB: cfnFloat(cfnNestedMap(r.Properties, "EphemeralStorage"), params, "SizeInGiB"),
				cpuArchitecture:    cfnString(runtimePlatform, params, "CpuArchitecture"),
				osFamily:           cfnString(runtimePlatform, params, "OperatingSystemFamily"),
				mixed:              mixed,
			}
		case "AWS::EC2::LaunchTemplate":
			data := cfnNestedMap(r.Properties, "LaunchTemplateData")
			if instanceType := cfnString(data, params, "InstanceType"); instanceType != "" {
				idx.launchTemplateInstanceType[logicalID] = instanceType
			}
			if specs := cfnBlockDeviceSpecs(data, params); len(specs) > 0 {
				idx.launchTemplateBlockDevices[logicalID] = specs
			}
			if image := cfnString(data, params, "ImageId"); image != "" {
				idx.launchTemplateImage[logicalID] = image
			}
		case "AWS::AutoScaling::LaunchConfiguration":
			if instanceType := cfnString(r.Properties, params, "InstanceType"); instanceType != "" {
				idx.launchConfigInstanceType[logicalID] = instanceType
			}
			if specs := cfnBlockDeviceSpecs(r.Properties, params); len(specs) > 0 {
				idx.launchConfigBlockDevices[logicalID] = specs
			}
			if image := cfnString(r.Properties, params, "ImageId"); image != "" {
				idx.launchConfigImage[logicalID] = image
			}
		case "AWS::SageMaker::EndpointConfig":
			// Every instance-based production variant is billed — AWS
			// provisions the instances of all of them; VariantWeight only
			// splits request traffic. See sagemakerEndpointResource.
			for _, pv := range cfnMapList(r.Properties, params, "ProductionVariants") {
				if instanceType := cfnString(pv, params, "InstanceType"); instanceType != "" {
					idx.sagemakerEndpointConfig[logicalID] = append(idx.sagemakerEndpointConfig[logicalID], sagemakerEndpointVariant{
						instanceType: instanceType,
						count:        cfnInt(pv, params, "InitialInstanceCount"),
						volumeGB:     cfnInt(pv, params, "VolumeSizeInGB"),
					})
				}
			}
		case "AWS::DocDB::DBCluster":
			if storageType := cfnString(r.Properties, params, "StorageType"); storageType != "" {
				idx.docdbClusterStorageType[logicalID] = storageType
			}
			// AWS::Neptune::DBCluster has no StorageType property at all
			// (confirmed against the live CloudFormation registry resource
			// schema, unlike AWS::DocDB::DBCluster just above) -- CFN
			// genuinely cannot declare Neptune I/O-Optimized storage today,
			// so neptuneClusterStorageType stays intentionally unpopulated
			// for CFN input (Terraform/Pulumi both support it).
		case "AWS::RDS::DBCluster":
			if minCapacity := cfnFloat(cfnNestedMap(r.Properties, "ServerlessV2ScalingConfiguration"), params, "MinCapacity"); minCapacity > 0 {
				idx.rdsClusterServerlessACU[logicalID] = minCapacity
			}
			if storageType := cfnString(r.Properties, params, "StorageType"); storageType != "" {
				idx.rdsClusterStorageType[logicalID] = storageType
			}
			idx.rdsClusterEngine[logicalID] = clusterEngineAttrs{
				engine:     cfnString(r.Properties, params, "Engine"),
				version:    cfnString(r.Properties, params, "EngineVersion"),
				esDisabled: extendedSupportDisabled(cfnString(r.Properties, params, "EngineLifecycleSupport")),
			}
		case "AWS::Neptune::DBCluster":
			if minCapacity := cfnFloat(cfnNestedMap(r.Properties, "ServerlessScalingConfiguration"), params, "MinCapacity"); minCapacity > 0 {
				idx.neptuneClusterServerlessNCU[logicalID] = minCapacity
			}
		}
	}
	// Second pass: which taskDefinitionFargateSize logical IDs at least one
	// AWS::ECS::Service in this same template successfully resolves -- must
	// run after every AWS::ECS::TaskDefinition above is indexed, same
	// LaunchType/EXTERNAL exclusion as parser.go's "aws_ecs_service" case
	// (see referencedFargateTaskDefinitions' doc comment for why).
	for _, r := range all {
		if r.Type != "AWS::ECS::Service" {
			continue
		}
		launchType := strings.ToLower(strings.TrimSpace(cfnString(r.Properties, params, "LaunchType")))
		if launchType == "ec2" || launchType == "external" {
			continue
		}
		taskDefID, ok := cfnRefLogicalID(r.Properties["TaskDefinition"])
		if !ok {
			continue
		}
		if _, ok := idx.taskDefinitionFargateSize[taskDefID]; ok {
			idx.referencedFargateTaskDefinitions[taskDefID] = true
		}
	}
	return idx
}

// cfnBlockDeviceSpecs reads a real BlockDeviceMappings property (present,
// identically shaped, on both AWS::EC2::LaunchTemplate's LaunchTemplateData
// and AWS::AutoScaling::LaunchConfiguration's own top-level Properties) into
// this package's shared blockDeviceSpec — the CFN counterpart to
// parser.go's aws_launch_template/aws_launch_configuration block device
// reads (round 28, see ebsChildrenFromBlockDevices' doc comment). Unlike
// AWS::EC2::Instance's identical-looking BlockDeviceMappings (round 27,
// confirmed to have NO Throughput field), both LaunchTemplateData's and
// LaunchConfiguration's Ebs sub-objects DO expose a real Throughput property
// (confirmed against the live CloudFormation registry schemas for
// aws-ec2-launchtemplate and aws-autoscaling-launchconfiguration) — a real
// schema difference from the plain-instance case, not an inconsistency in
// this code. Entries with only VirtualName (an ephemeral/instance-store
// mapping, no Ebs sub-object) are skipped, same as round 27's
// AWS::EC2::Instance handling.
func cfnBlockDeviceSpecs(props map[string]interface{}, params map[string]interface{}) []blockDeviceSpec {
	var specs []blockDeviceSpec
	for _, bdm := range cfnMapList(props, params, "BlockDeviceMappings") {
		ebs := cfnNestedMap(bdm, "Ebs")
		if ebs == nil {
			continue
		}
		volumeType := cfnString(ebs, params, "VolumeType")
		specs = append(specs, blockDeviceSpec{
			deviceName: cfnString(bdm, params, "DeviceName"),
			sizeGB:     cfnInt(ebs, params, "VolumeSize"),
			volumeType: volumeType,
			iops:       cfnInt(ebs, params, "Iops"),
			throughput: cfnFloat(ebs, params, "Throughput"),
		})
	}
	return specs
}

// cfnRefLogicalID returns the logical ID a `{"Ref": "LogicalID"}` intrinsic
// points at, regardless of whether that name also happens to be a template
// Parameter — unlike resolveCFNValue (which resolves a Ref against
// Parameters and leaves any other Ref target as the raw intrinsic), this is
// used specifically to join against another *resource* declared in the same
// template, so the logical ID itself is the wanted result, not a resolved
// value.
func cfnRefLogicalID(raw interface{}) (string, bool) {
	m, ok := raw.(map[string]interface{})
	if !ok || len(m) != 1 {
		return "", false
	}
	ref, ok := m["Ref"].(string)
	return ref, ok
}

// cfnAPIGatewayLambdaProxyTargets is CloudFormation's counterpart to
// parser.go's apiGatewayLambdaProxyTargets (Terraform) — same positively-
// confirmed-only contract (see model.Resource.APIGatewayLambdaProxySimpleTarget's
// doc comment), but deliberately Ref-only: this file's own loadCloudFormationBytes
// doc comment already establishes that Fn::GetAtt/Fn::Sub are left
// unresolved project-wide, and a real template's AWS::Lambda::Permission
// SourceArn / AWS::ApiGatewayV2::Integration IntegrationUri / (REST)
// AWS::ApiGateway::Method's embedded Integration.Uri are almost always
// built with Fn::Sub or Fn::GetAtt (API Gateway requires a specific ARN
// format Ref alone can't produce) — so this confirms real matches only for
// the minority of templates that happen to use plain Ref throughout,
// exactly the same "confirm positively or say nothing" posture as every
// other check here, not a weaker one.
//
// AWS::Lambda::Function's own Ref intrinsic resolves to its FunctionName
// (a real, documented CloudFormation behavior, not assumed) — so a
// `{"Ref": "MyFunction"}` FunctionName property on AWS::Lambda::Permission
// is genuinely resolvable via cfnRefLogicalID's logical-ID join alone.
func cfnAPIGatewayLambdaProxyTargets(all map[string]cfnResource, params map[string]interface{}) map[string]string {
	// Infrastructure-wide coarse disqualifier — same reasoning as
	// Terraform's apiGatewayInfraWideAdvancedFeatureTypes.
	for _, r := range all {
		switch r.Type {
		case "AWS::ApiGateway::UsagePlan", "AWS::ApiGateway::DomainName", "AWS::ApiGatewayV2::DomainName", "AWS::WAFv2::WebACLAssociation":
			return nil
		}
	}

	disqualified := map[string]bool{}   // API logical ID -> disqualified
	lambdaTarget := map[string]string{} // API logical ID -> Lambda logical ID

	recordLambda := func(apiID, lambdaID string) {
		if disqualified[apiID] {
			return
		}
		if existing, ok := lambdaTarget[apiID]; ok && existing != lambdaID {
			disqualified[apiID] = true
			delete(lambdaTarget, apiID)
			return
		}
		lambdaTarget[apiID] = lambdaID
	}

	for _, r := range all {
		switch r.Type {
		case "AWS::ApiGatewayV2::Authorizer":
			if apiID, ok := cfnRefLogicalID(r.Properties["ApiId"]); ok {
				disqualified[apiID] = true
			}
		case "AWS::ApiGateway::Authorizer":
			if apiID, ok := cfnRefLogicalID(r.Properties["RestApiId"]); ok {
				disqualified[apiID] = true
			}
		// A declared request limit: a Function URL has none.
		case "AWS::ApiGatewayV2::Stage":
			limited := cfnThrottles(cfnNestedMap(r.Properties, "DefaultRouteSettings"), params)
			// RouteSettings is an object keyed by route.
			for _, route := range cfnNestedMap(r.Properties, "RouteSettings") {
				settings, _ := route.(map[string]interface{})
				limited = limited || cfnThrottles(settings, params)
			}
			if apiID, ok := cfnRefLogicalID(r.Properties["ApiId"]); ok && limited {
				disqualified[apiID] = true
			}
		case "AWS::ApiGateway::Stage", "AWS::ApiGateway::Deployment":
			stage := r.Properties
			if r.Type == "AWS::ApiGateway::Deployment" {
				stage = cfnNestedMap(r.Properties, "StageDescription")
			}
			limited := cfnThrottles(stage, params)
			for _, settings := range cfnMapList(stage, params, "MethodSettings") {
				limited = limited || cfnThrottles(settings, params)
			}
			if apiID, ok := cfnRefLogicalID(r.Properties["RestApiId"]); ok && limited {
				disqualified[apiID] = true
			}
		case "AWS::ApiGatewayV2::Route":
			apiID, ok := cfnRefLogicalID(r.Properties["ApiId"])
			if !ok {
				continue
			}
			auth := cfnString(r.Properties, params, "AuthorizationType")
			if !strings.EqualFold(strings.TrimSpace(auth), "NONE") && strings.TrimSpace(auth) != "" {
				disqualified[apiID] = true
			}
		case "AWS::ApiGateway::Method":
			apiID, ok := cfnRefLogicalID(r.Properties["RestApiId"])
			if !ok {
				continue
			}
			auth := cfnString(r.Properties, params, "AuthorizationType")
			if !strings.EqualFold(strings.TrimSpace(auth), "NONE") && strings.TrimSpace(auth) != "" {
				disqualified[apiID] = true
				continue
			}
			// REST API's integration is an embedded property block on the
			// Method resource, not a separate resource type — unlike HTTP
			// API's aws:apigatewayv2/integration below.
			integration := cfnNestedMap(r.Properties, "Integration")
			if integration == nil {
				continue
			}
			integrationType := cfnString(integration, params, "Type")
			if !strings.EqualFold(integrationType, "AWS_PROXY") {
				disqualified[apiID] = true
				continue
			}
			lambdaID, ok := cfnRefLogicalID(integration["Uri"])
			if !ok {
				disqualified[apiID] = true
				continue
			}
			recordLambda(apiID, lambdaID)
		case "AWS::ApiGatewayV2::Integration":
			apiID, ok := cfnRefLogicalID(r.Properties["ApiId"])
			if !ok {
				continue
			}
			integrationType := cfnString(r.Properties, params, "IntegrationType")
			if !strings.EqualFold(integrationType, "AWS_PROXY") {
				disqualified[apiID] = true
				continue
			}
			lambdaID, ok := cfnRefLogicalID(r.Properties["IntegrationUri"])
			if !ok {
				disqualified[apiID] = true
				continue
			}
			recordLambda(apiID, lambdaID)
		}
	}

	permittedForAPI := map[string]string{} // API logical ID -> permitted Lambda logical ID
	for _, r := range all {
		if r.Type != "AWS::Lambda::Permission" {
			continue
		}
		if principal := cfnString(r.Properties, params, "Principal"); principal != "apigateway.amazonaws.com" {
			continue
		}
		lambdaID, ok := cfnRefLogicalID(r.Properties["FunctionName"])
		if !ok {
			continue
		}
		if apiID, ok := cfnRefLogicalID(r.Properties["SourceArn"]); ok {
			permittedForAPI[apiID] = lambdaID
		}
	}

	out := map[string]string{}
	for apiID, lambdaID := range lambdaTarget {
		if disqualified[apiID] {
			continue
		}
		if permittedForAPI[apiID] != lambdaID {
			continue
		}
		lambdaRes, ok := all[lambdaID]
		if !ok {
			continue
		}
		functionName := cfnString(lambdaRes.Properties, params, "FunctionName")
		if functionName == "" {
			continue
		}
		out[apiID] = functionName
	}
	return out
}

func cfnThrottles(settings, params map[string]interface{}) bool {
	return cfnFloat(settings, params, "ThrottlingRateLimit") > 0 || cfnFloat(settings, params, "ThrottlingBurstLimit") > 0
}

// applyAPIGatewayLambdaProxyTargetsCFN stamps
// APIGatewayLambdaProxySimpleTarget onto every "api_gateway" resource whose
// original CloudFormation logical ID (carried as model.Resource.Name — see
// convertCFNResourceByType's "AWS::ApiGateway::RestApi"/"AWS::ApiGatewayV2::Api"
// cases) is a key in targets.
func applyAPIGatewayLambdaProxyTargetsCFN(resources []model.Resource, targets map[string]string) {
	if len(targets) == 0 {
		return
	}
	for i := range resources {
		if resources[i].Type == "api_gateway" {
			if target, ok := targets[resources[i].Name]; ok {
				resources[i].APIGatewayLambdaProxySimpleTarget = target
			}
		}
	}
}

// convertCFNResource maps one CloudFormation resource to model.Resource,
// covering the same resource families the Terraform (.tf) and Terraform
// state converters do. Unrecognized types return nil and are skipped, the
// same way an unmapped Terraform resource type is skipped, rather than
// failing the whole template.
func convertCFNResource(logicalID string, res cfnResource, params map[string]interface{}, crossRefs cfnCrossRefIndex) *model.Resource {
	converted := convertCFNResourceByType(logicalID, res, params, crossRefs)
	if converted != nil {
		converted.Tags = cfnTags(res.Properties, params)
		converted.Untaggable = untaggableCloudFormationTypes[res.Type]
		converted.PublicIPv4Count = cfnPublicIPv4Count(res.Type, converted.Type, res.Properties, params)
	}
	return converted
}

func convertCFNResourceByType(logicalID string, res cfnResource, params map[string]interface{}, crossRefs cfnCrossRefIndex) *model.Resource {
	props := res.Properties

	switch res.Type {
	// NetworkInterfaces[0].AssociatePublicIpAddress mirrors the Terraform
	// associate_public_ip_address read (pkg/parser/parser.go) — CFN has no
	// top-level equivalent property (confirmed against the live registry
	// schema: AssociatePublicIpAddress only exists nested inside the
	// NetworkInterface definition, unlike Terraform's flat top-level bool),
	// so this reads the primary (first) network interface's value, same
	// "one primary ENI" assumption Terraform's own flat field encodes.
	// Previously left unread entirely here, so a real CloudFormation-
	// declared instance with an auto-assigned public IPv4 silently missed
	// that real per-address surcharge outright (see
	// model.Resource.PublicIPv4's doc comment).
	case "AWS::EC2::Instance":
		publicIPv4 := false
		if nics := cfnMapList(props, params, "NetworkInterfaces"); len(nics) > 0 {
			publicIPv4 = cfnBool(nics[0], params, "AssociatePublicIpAddress")
		}
		// An associated Elastic IP releases the auto-assigned public IPv4
		// (see cfnCrossRefIndex.eipAssociatedInstances) — one address, one
		// charge, kept on the EIP resource.
		if crossRefs.eipAssociatedInstances[logicalID] {
			publicIPv4 = false
		}
		r := &model.Resource{
			Type:         "ec2",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "InstanceType"),
			Tenancy:      cfnString(props, params, "Tenancy"),
			PublicIPv4:   publicIPv4,
		}
		// The AMI decides the OS rate (see ami_platform.go). Only a public
		// SSM parameter ({{resolve:ssm:...}}, or a Ref to an
		// AWS::SSM::Parameter::Value<AWS::EC2::Image::Id> parameter whose
		// Default is that path) says which OS; a literal ami-..., a
		// Fn::FindInMap region map or a parameter with no Default is
		// assumed Linux, disclosed.
		r.ImageID = cfnString(props, params, "ImageId")
		if r.ImageID == "" {
			if lt := cfnNestedMap(props, "LaunchTemplate"); lt != nil {
				r.ImageID = crossRefs.launchTemplateImage[cfnLaunchTemplateRef(lt, "LaunchTemplateId", "LaunchTemplateName")]
			}
		}
		r.OSAssumed = r.ImageID == ""
		// BlockDeviceMappings mirrors Terraform's root_block_device/
		// ebs_block_device read (parser.go's "aws_instance" case) --
		// confirmed against the real registry schema (schema.cloudformation.
		// us-east-1.amazonaws.com/aws-ec2-instance.json): each entry's Ebs
		// sub-object carries VolumeSize/VolumeType/Iops (no Throughput field
		// at all here, unlike Terraform/Pulumi's equivalent -- confirmed
		// absent from the real schema, not an oversight). Unlike Terraform,
		// CloudFormation has no separate "this one is the root volume" field
		// -- every mapping entry is structurally identical, and which
		// DeviceName is actually the root depends on the AMI's own
		// (unknowable without a real AWS lookup) root device name. Pricing
		// doesn't actually depend on that distinction (AWS bills every EBS
		// volume the same per-GB/type rate regardless of role), so this
		// prices every declared entry as its own "ebs" Children resource
		// rather than guessing which one is root -- previously this whole
		// real, often-declared storage cost was silently dropped to $0.
		// Entries with only VirtualName (an ephemeral/instance-store
		// mapping, no Ebs sub-object) are skipped -- genuinely free, not
		// unknown.
		for i, bdm := range cfnMapList(props, params, "BlockDeviceMappings") {
			ebs := cfnNestedMap(bdm, "Ebs")
			if ebs == nil {
				continue
			}
			volumeType := cfnString(ebs, params, "VolumeType")
			childName := logicalID + "-ebs-" + strconv.Itoa(i)
			if deviceName := cfnString(bdm, params, "DeviceName"); deviceName != "" {
				childName = logicalID + " (" + deviceName + ")"
			}
			r.Children = append(r.Children, model.Resource{
				Type:       "ebs",
				Name:       childName,
				SizeGB:     cfnInt(ebs, params, "VolumeSize"),
				VolumeType: volumeType,
				IOPS:       cfnInt(ebs, params, "Iops"),
			})
		}
		return r
	// AWS::EC2::SpotFleet / AWS::EC2::EC2Fleet — the CloudFormation
	// equivalents of Terraform's aws_spot_fleet_request / aws_ec2_fleet (see
	// that case in parser.go for the reasoning): resolve to a single "ec2"
	// node when every launch spec is one instance type, else an
	// "ec2_fleet_unresolved" node that renders [Not available] rather than $0.
	case "AWS::EC2::SpotFleet", "AWS::EC2::EC2Fleet":
		cfg := props
		spot := true
		capacity := 0
		if res.Type == "AWS::EC2::SpotFleet" {
			cfg = cfnNestedMap(props, "SpotFleetRequestConfigData")
			capacity = cfnInt(cfg, params, "TargetCapacity")
		} else {
			if tcs := cfnNestedMap(props, "TargetCapacitySpecification"); tcs != nil {
				capacity = cfnInt(tcs, params, "TotalTargetCapacity")
				spot = !strings.EqualFold(cfnString(tcs, params, "DefaultTargetCapacityType"), "on-demand")
			}
		}
		fleetTypes := map[string]bool{}
		for _, ls := range cfnMapList(cfg, params, "LaunchSpecifications") {
			if it := cfnString(ls, params, "InstanceType"); it != "" {
				fleetTypes[strings.ToLower(it)] = true
			}
		}
		for _, ltc := range cfnMapList(cfg, params, "LaunchTemplateConfigs") {
			overrides := cfnMapList(ltc, params, "Overrides")
			for _, ov := range overrides {
				if it := cfnString(ov, params, "InstanceType"); it != "" {
					fleetTypes[strings.ToLower(it)] = true
				}
			}
			if len(overrides) == 0 {
				if lts := cfnNestedMap(ltc, "LaunchTemplateSpecification"); lts != nil {
					raw, ok := lts["LaunchTemplateId"]
					if !ok {
						raw, ok = lts["LaunchTemplateName"]
					}
					if ok {
						if logicalRef, ok := cfnRefLogicalID(raw); ok {
							if it := crossRefs.launchTemplateInstanceType[logicalRef]; it != "" {
								fleetTypes[strings.ToLower(it)] = true
							}
						}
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
		r := &model.Resource{Type: fleetResourceType, Name: logicalID, InstanceType: fleetType, SpotMarket: spot}
		if capacity > 0 {
			r.Count = capacity
		}
		return r
	// AWS::AutoScaling::AutoScalingGroup: same cross-reference
	// launchTemplateIndex resolves for Terraform (see its doc comment in
	// parser.go) — this resource's own Properties never carry an
	// InstanceType, only a reference (LaunchTemplate.LaunchTemplateId or
	// the older LaunchConfigurationName) to a separate resource that
	// does, joined here by logical ID via cfnCrossRefIndex/
	// cfnRefLogicalID rather than by real post-apply ID (see
	// cfnCrossRefIndex's doc comment for why). mixed_instances_policy's
	// LaunchTemplate override isn't resolved, same documented gap as
	// Terraform's equivalent case.
	case "AWS::AutoScaling::AutoScalingGroup":
		instanceType := ""
		imageID := ""
		var blockDevices []blockDeviceSpec
		if lt := cfnNestedMap(props, "LaunchTemplate"); lt != nil {
			// AWS::AutoScaling::LaunchTemplateSpecification (this property's
			// real CFN type) accepts LaunchTemplateId or LaunchTemplateName;
			// only Id was checked before, so a template referencing its
			// launch template by name alone always missed this join. Both
			// forms resolve to the same {"Ref": "<logicalID>"} intrinsic, so
			// the same logical-ID-keyed launchTemplateInstanceType index
			// answers either one -- whichever property is actually present
			// wins, tried in the same order the AWS provider's own schema
			// lists them.
			raw, ok := lt["LaunchTemplateId"]
			if !ok {
				raw, ok = lt["LaunchTemplateName"]
			}
			if ok {
				if logicalRef, ok := cfnRefLogicalID(raw); ok {
					instanceType = crossRefs.launchTemplateInstanceType[logicalRef]
					blockDevices = crossRefs.launchTemplateBlockDevices[logicalRef]
					imageID = crossRefs.launchTemplateImage[logicalRef]
				}
			}
		}
		if instanceType == "" {
			if raw, ok := props["LaunchConfigurationName"]; ok {
				if logicalRef, ok := cfnRefLogicalID(raw); ok {
					instanceType = crossRefs.launchConfigInstanceType[logicalRef]
					blockDevices = crossRefs.launchConfigBlockDevices[logicalRef]
					imageID = crossRefs.launchConfigImage[logicalRef]
				}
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
			Name:         logicalID,
			InstanceType: instanceType,
		}
		if resourceType == "ec2" {
			r.ImageID = imageID
			r.OSAssumed = imageID == ""
		}
		r.AutoScaled = true
		if desired := cfnInt(props, params, "DesiredCapacity"); desired > 0 {
			r.Count = desired
		} else if cfnIsExplicitZeroInt(props, params, "DesiredCapacity") {
			// DesiredCapacity was explicitly declared as 0 (a deliberate
			// scale-to-zero), not simply omitted -- see the identical
			// Terraform aws_autoscaling_group case for why this must not
			// fall back to MaxSize/MinSize below.
			r.DesiredZero = true
		} else {
			r.AutoScalingMax = cfnInt(props, params, "MaxSize")
			r.AutoScalingMin = cfnInt(props, params, "MinSize")
		}
		// Round 28: same per-instance EBS volume children as the identical
		// Terraform aws_autoscaling_group fix in parser.go -- see
		// ebsChildrenFromBlockDevices' doc comment. No Region is threaded
		// through here, matching every other CFN resource in this file
		// (CloudFormation resources carry no per-resource Region field at
		// all -- see this case's own r above).
		if resourceType == "ec2" {
			r.Children = append(r.Children, ebsChildrenFromBlockDevices(blockDevices, logicalID, "", r.Count, r.DesiredZero, r.AutoScalingMax, r.AutoScalingMin)...)
		}
		return r
	case "AWS::EC2::Volume":
		volumeType := cfnString(props, params, "VolumeType")
		return &model.Resource{
			Type:       "ebs",
			Name:       logicalID,
			SizeGB:     cfnInt(props, params, "Size"),
			VolumeType: volumeType,
			IOPS:       cfnInt(props, params, "Iops"),
			Throughput: cfnFloat(props, params, "Throughput"),
		}
	case "AWS::S3::Bucket":
		// LifecycleConfiguration.Rules is CloudFormation's one, inline way of
		// declaring a bucket lifecycle policy (unlike Terraform, which has
		// both an inline lifecycle_rule block AND a separate resource --
		// see parser.go's aws_s3_bucket case). Without this, every
		// CloudFormation bucket read LifecycleConfigured as false regardless
		// of its real template, so ruleS3NoLifecyclePolicy (pkg/finops/
		// rules.go) false-flagged buckets that genuinely had one declared.
		hasLifecycle := len(cfnMapList(cfnNestedMap(props, "LifecycleConfiguration"), params, "Rules")) > 0
		bucket := &model.Resource{Type: "s3_bucket", Name: logicalID, LifecycleConfigured: hasLifecycle}
		// ReplicationConfiguration.Rules is CloudFormation's one, inline way
		// of declaring bucket replication (unlike Terraform, which has a
		// wholly separate aws_s3_bucket_replication_configuration resource
		// -- see parser.go's case for that type, and model.Resource.
		// S3ReplicationEnabled's doc comment for the real RTC surcharge this
		// enables). Modeled the same way MediaLive's channel outputs are
		// (a synthetic child resource, since CFN has no separate resource
		// to map 1:1 the way Terraform does) -- previously this whole
		// dimension was invisible for CloudFormation input, not just
		// unpriced.
		if repl := cfnNestedMap(props, "ReplicationConfiguration"); repl != nil {
			replicationEnabled := false
			rtcEnabled := false
			for _, rule := range cfnMapList(repl, params, "Rules") {
				if strings.EqualFold(cfnString(rule, params, "Status"), "Enabled") {
					replicationEnabled = true
				}
				replicationTime := cfnNestedMap(rule, "Destination", "ReplicationTime")
				if strings.EqualFold(cfnString(replicationTime, params, "Status"), "Enabled") {
					rtcEnabled = true
				}
			}
			bucket.Children = append(bucket.Children, model.Resource{
				Type:                            "s3_bucket_replication",
				Name:                            logicalID + "Replication",
				S3ReplicationEnabled:            replicationEnabled,
				S3ReplicationTimeControlEnabled: rtcEnabled,
			})
		}
		return bucket
	// AvailabilityZoneName/ThroughputMode/ProvisionedThroughputInMibps mirror
	// the Terraform aws_efs_file_system read (pkg/parser/parser.go) — see
	// model.Resource.EFSOneZone's doc comment.
	case "AWS::EFS::FileSystem":
		return &model.Resource{
			Type:                          "efs_file_system",
			Name:                          logicalID,
			EFSOneZone:                    cfnString(props, params, "AvailabilityZoneName") != "",
			EFSThroughputMode:             cfnString(props, params, "ThroughputMode"),
			EFSProvisionedThroughputMibps: cfnFloat(props, params, "ProvisionedThroughputInMibps"),
		}
	case "AWS::RDS::DBInstance":
		// AWS::RDS::DBInstance is CloudFormation's one resource type for both
		// a standalone RDS instance AND an Aurora cluster member — unlike
		// Terraform, which has a structurally separate aws_rds_cluster_instance
		// (see parser.go's case for that type). The only real signal
		// distinguishing the two is DBClusterIdentifier: when set, this
		// instance belongs to an Aurora cluster and must map to
		// "rds_cluster_instance" instead, or pkg/cost/prices.go's MultiAZ
		// multiplier, storage charge, and backup-retention surcharge (all
		// "rds"-only — Aurora bills storage/backups at the cluster level, not
		// per-instance) would be wrongly added on top of its instance-class
		// rate. Presence alone is the signal, not a resolved string value:
		// real templates almost always declare this as `{"Ref": "MyCluster"}`
		// pointing at the sibling AWS::RDS::DBCluster resource, which
		// resolveCFNValue can't resolve to a literal (a physical cluster ID
		// only exists post-deploy, same reasoning as cfnCrossRefIndex's doc
		// comment above) — requiring a resolved string here would mean this
		// case almost never fires.
		if _, hasClusterID := props["DBClusterIdentifier"]; hasClusterID {
			r := &model.Resource{
				Type:            "rds_cluster_instance",
				Name:            logicalID,
				InstanceType:    cfnString(props, params, "DBInstanceClass"),
				Engine:          cfnString(props, params, "Engine"),
				DBEngineVersion: cfnString(props, params, "EngineVersion"),
			}
			// Aurora Serverless v2's real min ACU floor lives on the
			// separate AWS::RDS::DBCluster this instance belongs to — same
			// cross-reference as parser.go's aws_rds_cluster_instance case,
			// joined by DBClusterIdentifier's Ref (see cfnCrossRefIndex's
			// doc comment). pkg/cost falls back to its assumed 0.5 ACU
			// floor when unresolved.
			if clusterRef, ok := cfnRefLogicalID(props["DBClusterIdentifier"]); ok {
				if strings.EqualFold(r.InstanceType, "db.serverless") {
					if acu, ok := crossRefs.rdsClusterServerlessACU[clusterRef]; ok {
						r.MinCapacity = acu
					}
				}
				// Aurora I/O-Optimized (owning cluster's StorageType
				// "aurora-iopt1") — a +30% per-instance compute rate, see
				// parser.go's aws_rds_cluster_instance case.
				if storageType, ok := crossRefs.rdsClusterStorageType[clusterRef]; ok {
					r.ClusterStorageType = storageType
				}
				if a, ok := crossRefs.rdsClusterEngine[clusterRef]; ok {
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
		}
		engine := cfnString(props, params, "Engine")
		volumeType := cfnString(props, params, "StorageType")
		allocatedStorage := cfnInt(props, params, "AllocatedStorage")
		licenseModel := cfnString(props, params, "LicenseModel")
		engineVersion := cfnString(props, params, "EngineVersion")
		esDisabled := extendedSupportDisabled(cfnString(props, params, "EngineLifecycleSupport"))
		iops := cfnInt(props, params, "Iops")
		throughput := cfnFloat(props, params, "StorageThroughput")
		// A read replica (SourceDBInstanceIdentifier = {"Ref": "<source>"})
		// provisions its own full copy of the source's storage and is billed
		// the source's real per-engine rate, but the idiomatic replica
		// declaration omits AllocatedStorage/Engine/StorageType/Iops — inherit
		// them from the source (see cfnCrossRefIndex.rdsInstanceSourceAttrs).
		if sourceRef, ok := cfnRefLogicalID(props["SourceDBInstanceIdentifier"]); ok {
			if a, ok := crossRefs.rdsInstanceSourceAttrs[sourceRef]; ok {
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
			Name:         logicalID,
			InstanceType: cfnString(props, params, "DBInstanceClass"),
			SizeGB:       allocatedStorage,
			VolumeType:   volumeType,
			IOPS:         iops,
			Throughput:   throughput,
			MultiAZ:      cfnBool(props, params, "MultiAZ"),
			BackupDays:   cfnBackupRetentionDays(props, params),
			// Engine/LicenseModel: see parser.go's "aws_db_instance" case --
			// same real per-engine/edition Multi-AZ premium lookup.
			Engine:                    engine,
			LicenseModel:              licenseModel,
			DBEngineVersion:           engineVersion,
			DBExtendedSupportDisabled: esDisabled,
			// A cross-region replica's SourceDBInstanceIdentifier is a full
			// ARN (not a {"Ref"} to a sibling), so rdsInstanceSourceAttrs
			// never resolved above -- see parser.go's "aws_db_instance" case.
			RDSCrossRegionReplicaUnpriced: allocatedStorage == 0 &&
				strings.HasPrefix(cfnString(props, params, "SourceDBInstanceIdentifier"), "arn:"),
		}
	case "AWS::RDS::DBCluster":
		// EngineMode/ScalingConfiguration.MinCapacity: Aurora Serverless v1's
		// declared capacity — see pkg/parser/parser.go's aws_rds_cluster case
		// for the equivalent Terraform read and pkg/cost/prices.go's
		// "rds_cluster" case for how EngineMode is used. BackupRetentionPeriod
		// mirrors that same Terraform case's backup_retention_period read.
		// Engine/StorageType mirror that same Terraform case too — both are
		// real AWS::RDS::DBCluster properties (StorageType: "aurora" |
		// "aurora-iopt1" for Aurora, "gp3" | "io1" for a Multi-AZ DB
		// cluster), read only by the Aurora cluster-storage surcharge in
		// prices.go's "rds_cluster" case (gated to real Aurora engines, and
		// keyed off VolumeType for the I/O-Optimized premium).
		cluster := &model.Resource{
			Type:                      "rds_cluster",
			Name:                      logicalID,
			EngineMode:                cfnString(props, params, "EngineMode"),
			MinCapacity:               cfnFloat(cfnNestedMap(props, "ScalingConfiguration"), params, "MinCapacity"),
			BackupDays:                cfnBackupRetentionDays(props, params),
			Engine:                    cfnString(props, params, "Engine"),
			VolumeType:                cfnString(props, params, "StorageType"),
			DBEngineVersion:           cfnString(props, params, "EngineVersion"),
			DBExtendedSupportDisabled: extendedSupportDisabled(cfnString(props, params, "EngineLifecycleSupport")),
		}
		// DBClusterInstanceClass present => non-Aurora "Multi-AZ DB cluster"
		// (see parser.go's aws_rds_cluster case + prices.go's multiAZDBCluster).
		if instanceClass := cfnString(props, params, "DBClusterInstanceClass"); instanceClass != "" {
			allocated := cfnInt(props, params, "AllocatedStorage")
			cluster.InstanceType = instanceClass
			cluster.SizeGB = allocated
			cluster.IOPS = cfnInt(props, params, "Iops")
			cluster.Throughput = cfnFloat(props, params, "StorageThroughput")
			cluster.MultiAZ = true
		}
		return cluster
	// AWS::DynamoDB::Table mirrors the Terraform aws_dynamodb_table read
	// (billing_mode/read_capacity/write_capacity/GSI/table_class) — no
	// Replicas property here, Global Tables V2 is its own resource type
	// below (V1's separate aws_dynamodb_global_table-style mechanism isn't
	// modeled, same posture as Terraform).
	case "AWS::DynamoDB::Table":
		gsiRCU, gsiWCU := cfnDynamoGSICapacity(props, params)
		pt := cfnNestedMap(props, "ProvisionedThroughput")
		// StreamSpecification mirrors the Terraform stream_enabled/
		// stream_view_type read (pkg/parser/parser.go) — CFN has no
		// separate "StreamEnabled" boolean at all (confirmed against the
		// live registry schema: "Including this property in your template
		// automatically enables streaming"), so the block's mere presence
		// is the enable flag, and StreamViewType is required within it.
		// Previously left unread entirely here, so a real CloudFormation-
		// declared table's DynamoDB Streams surcharge (once combined with
		// a --usage-file read-request-unit override) was silently missed
		// outright — see model.Resource.DynamoDBStreamEnabled's doc
		// comment.
		streamSpec := cfnNestedMap(props, "StreamSpecification")
		return &model.Resource{
			Type:                   "dynamodb_table",
			Name:                   logicalID,
			DynamoMode:             terraformDynamoMode(cfnString(props, params, "BillingMode")),
			DynamoRCU:              cfnInt(pt, params, "ReadCapacityUnits"),
			DynamoWCU:              cfnInt(pt, params, "WriteCapacityUnits"),
			DynamoGSIRCU:           gsiRCU,
			DynamoGSIWCU:           gsiWCU,
			TableClass:             cfnString(props, params, "TableClass"),
			DynamoDBStreamEnabled:  streamSpec != nil,
			DynamoDBStreamViewType: cfnString(streamSpec, params, "StreamViewType"),
		}
	// AWS::DynamoDB::GlobalTable (Global Tables V2) has a materially
	// different shape than ::Table above: write capacity is never a flat
	// number (AWS requires an autoscaling policy — WriteCapacityUnits
	// isn't even a settable property), so MinCapacity is read as the
	// provisioned floor, same posture as this project's other
	// autoscaled/serverless resources (e.g. Aurora Serverless v2's
	// MinCapacity). GSI throughput isn't read here — GlobalTable's own
	// GlobalSecondaryIndexes carry no throughput of their own, only each
	// Replicas[].GlobalSecondaryIndexes entry does, adding another layer
	// of nesting not worth the extraction effort for a secondary field.
	// Replicas is required to include the stack's own (origin) region, so
	// the extra rWCU-billed region count is len(Replicas)-1, not
	// len(Replicas).
	case "AWS::DynamoDB::GlobalTable":
		replicas := cfnMapList(props, params, "Replicas")
		replicaCount := len(replicas) - 1
		if replicaCount < 0 {
			replicaCount = 0
		}
		rcu := 0
		if len(replicas) > 0 {
			rt := cfnNestedMap(replicas[0], "ReadProvisionedThroughputSettings")
			rcu = cfnInt(rt, params, "ReadCapacityUnits")
			if rcu == 0 {
				rcu = cfnInt(cfnNestedMap(rt, "ReadCapacityAutoScalingSettings"), params, "MinCapacity")
			}
		}
		wcu := cfnInt(cfnNestedMap(props, "WriteProvisionedThroughputSettings", "WriteCapacityAutoScalingSettings"), params, "MinCapacity")
		return &model.Resource{
			Type:               "dynamodb_table",
			Name:               logicalID,
			DynamoMode:         terraformDynamoMode(cfnString(props, params, "BillingMode")),
			DynamoRCU:          rcu,
			DynamoWCU:          wcu,
			DynamoReplicaCount: replicaCount,
		}
	// CacheNodeType/Engine are shared property names across both real
	// resource types; the node-COUNT property name differs
	// (NumCacheNodes for CacheCluster, NumCacheClusters for
	// ReplicationGroup — res.Type disambiguates which). Mirrors the
	// Terraform aws_elasticache_cluster/aws_elasticache_replication_group
	// read (pkg/parser/parser.go), including engine defaulting to "redis".
	case "AWS::ElastiCache::CacheCluster", "AWS::ElastiCache::ReplicationGroup":
		engine := strings.ToLower(cfnString(props, params, "Engine"))
		if engine == "" {
			engine = "redis"
		}
		count := cfnInt(props, params, "NumCacheNodes")
		if res.Type == "AWS::ElastiCache::ReplicationGroup" {
			count = cfnInt(props, params, "NumCacheClusters")
			// NumNodeGroups/ReplicasPerNodeGroup/NodeGroupConfiguration
			// mirror aws_elasticache_replication_group's num_node_groups/
			// replicas_per_node_group/node_group_configuration
			// (pkg/parser/parser.go — see its doc comment for the real
			// per-shard formula). Without this, a cluster-mode-enabled
			// (sharded) replication group declared via CFN always fell back
			// to the unset NumCacheClusters (0, defaulting to 1 via the
			// generic count fallback), silently under-pricing a multi-shard
			// cluster as a single node.
			if nodeGroups := cfnInt(props, params, "NumNodeGroups"); nodeGroups > 0 {
				count = nodeGroups * (1 + cfnInt(props, params, "ReplicasPerNodeGroup"))
				if configs := cfnMapList(props, params, "NodeGroupConfiguration"); len(configs) > 0 {
					count = 0
					for _, cfg := range configs {
						count += 1 + cfnInt(cfg, params, "ReplicaCount")
					}
				}
			}
		}
		return &model.Resource{
			Type:            "elasticache_cluster",
			Name:            logicalID,
			InstanceType:    strings.ToLower(cfnString(props, params, "CacheNodeType")) + "_" + engine,
			Count:           count,
			Engine:          engine,
			DBEngineVersion: cfnString(props, params, "EngineVersion"),
		}
	// AWS::ElastiCache::ServerlessCache mirrors the Terraform
	// aws_elasticache_serverless_cache read (pkg/parser/parser.go) — Engine
	// ("redis"/"memcached"/"valkey", a required property) plus the declared
	// CacheUsageLimits.{ECPUPerSecond,DataStorage}.Minimum. Like the
	// Terraform case, no invented floor here — AWS's real metering floors
	// are applied in pkg/cost/prices.go's "elasticache_serverless" case.
	case "AWS::ElastiCache::ServerlessCache":
		limits := cfnNestedMap(props, "CacheUsageLimits")
		return &model.Resource{
			Type:         "elasticache_serverless",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "Engine"),
			MinCapacity:  cfnFloat(cfnNestedMap(limits, "ECPUPerSecond"), params, "Minimum"),
			SizeGB:       cfnInt(cfnNestedMap(limits, "DataStorage"), params, "Minimum"),
		}
	// MSK, OpenSearch/Elasticsearch, DocumentDB, Neptune, and Global
	// Accelerator were entirely unsupported before this pass — same gap as
	// the SQS/SNS/etc. block below, see its comment. DocDB/Neptune's
	// DBCluster resource is left unfetched deliberately (AWS bills per
	// instance-hour, not per cluster) — only their DBInstance carries real
	// cost.
	// InstanceType/NumberOfBrokerNodes/StorageInfo.EBSStorageInfo.VolumeSize
	// mirror the Terraform aws_msk_cluster read (pkg/parser/parser.go) —
	// see pkg/cost/prices.go's "msk_cluster" case for how these price.
	case "AWS::MSK::Cluster":
		ebsStorage := cfnNestedMap(props, "BrokerNodeGroupInfo", "StorageInfo", "EBSStorageInfo")
		provThroughput := 0
		if pt := cfnNestedMap(ebsStorage, "ProvisionedThroughput"); cfnBool(pt, params, "Enabled") {
			provThroughput = cfnInt(pt, params, "VolumeThroughput")
		}
		return &model.Resource{
			Type:                          "msk_cluster",
			Name:                          logicalID,
			InstanceType:                  cfnString(cfnNestedMap(props, "BrokerNodeGroupInfo"), params, "InstanceType"),
			Count:                         cfnInt(props, params, "NumberOfBrokerNodes"),
			SizeGB:                        cfnInt(ebsStorage, params, "VolumeSize"),
			MSKProvisionedThroughputMibps: provThroughput,
			MSKStorageMode:                strings.ToUpper(cfnString(props, params, "StorageMode")),
		}
	case "AWS::MSK::ServerlessCluster":
		return &model.Resource{Type: "msk_serverless_cluster", Name: logicalID}
	// InstanceType/EngineType/HighAvailabilityConfig.DesiredCapacity mirror
	// the Terraform aws_m2_environment read (pkg/parser/parser.go) — see
	// pkg/cost/prices.go's "m2_environment" case for how these price.
	case "AWS::M2::Environment":
		return &model.Resource{
			Type:         "m2_environment",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "InstanceType") + "_" + cfnString(props, params, "EngineType"),
			Count:        cfnInt(cfnNestedMap(props, "HighAvailabilityConfig"), params, "DesiredCapacity"),
		}
	// ClusterConfig (AWS::OpenSearchService::Domain) vs
	// ElasticsearchClusterConfig (the older AWS::Elasticsearch::Domain) —
	// same InstanceType/InstanceCount properties, different block name
	// depending on which of the two resource types this is. Mirrors the
	// Terraform aws_opensearch_domain/aws_elasticsearch_domain read
	// (pkg/parser/parser.go).
	case "AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain":
		clusterConfig := cfnNestedMap(props, "ClusterConfig")
		if clusterConfig == nil {
			clusterConfig = cfnNestedMap(props, "ElasticsearchClusterConfig")
		}
		version := cfnString(props, params, "EngineVersion")
		if res.Type == "AWS::Elasticsearch::Domain" {
			_, present := props["ElasticsearchVersion"]
			version = legacyElasticsearchVersion(cfnString(props, params, "ElasticsearchVersion"), present)
		}
		domain := &model.Resource{
			Type:                    "opensearch_domain",
			Name:                    logicalID,
			InstanceType:            cfnString(clusterConfig, params, "InstanceType"),
			Count:                   cfnInt(clusterConfig, params, "InstanceCount"),
			OpenSearchEngineVersion: version,
		}
		// EBSOptions/dedicated master/warm mirror
		// aws_opensearch_domain/aws_elasticsearch_domain's
		// ebs_options/cluster_config.{dedicated_master_*,warm_*}
		// (pkg/parser/parser.go — see its doc comment). Previously left
		// unread entirely here, so a real CFN-declared domain with EBS-backed
		// storage or dedicated master/UltraWarm nodes silently dropped that
		// entire cost.
		ebsOptions := cfnNestedMap(props, "EBSOptions")
		if cfnBool(ebsOptions, params, "EBSEnabled") {
			domain.VolumeType = cfnString(ebsOptions, params, "VolumeType")
			domain.SizeGB = cfnInt(ebsOptions, params, "VolumeSize")
			domain.OpenSearchIOPS = cfnInt(ebsOptions, params, "Iops")
			domain.OpenSearchThroughput = cfnInt(ebsOptions, params, "Throughput")
		}
		if cfnBool(clusterConfig, params, "DedicatedMasterEnabled") {
			domain.Children = append(domain.Children, model.Resource{
				Type:                    "opensearch_domain_master",
				Name:                    logicalID + "-master",
				InstanceType:            cfnString(clusterConfig, params, "DedicatedMasterType"),
				Count:                   cfnInt(clusterConfig, params, "DedicatedMasterCount"),
				OpenSearchEngineVersion: version,
			})
		}
		if cfnBool(clusterConfig, params, "WarmEnabled") {
			domain.Children = append(domain.Children, model.Resource{
				Type:                    "opensearch_domain_warm",
				Name:                    logicalID + "-warm",
				InstanceType:            cfnString(clusterConfig, params, "WarmType"),
				Count:                   cfnInt(clusterConfig, params, "WarmCount"),
				OpenSearchEngineVersion: version,
			})
		}
		return domain
	case "AWS::DocDB::DBCluster":
		return &model.Resource{
			Type:               "docdb_cluster",
			Name:               logicalID,
			BackupDays:         cfnBackupRetentionDays(props, params),
			ClusterStorageType: cfnString(props, params, "StorageType"),
		}
	case "AWS::DocDB::DBInstance":
		r := &model.Resource{
			Type:         "docdb_cluster_instance",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "DBInstanceClass"),
		}
		// DocumentDB's real StorageType lives on the separate
		// AWS::DocDB::DBCluster resource this instance belongs to, joined
		// via DBClusterIdentifier's Ref -- see cfnCrossRefIndex's doc
		// comment.
		if clusterRef, ok := cfnRefLogicalID(props["DBClusterIdentifier"]); ok {
			if storageType, ok := crossRefs.docdbClusterStorageType[clusterRef]; ok {
				r.ClusterStorageType = storageType
			}
		}
		return r
	case "AWS::Neptune::DBCluster":
		return &model.Resource{Type: "neptune_cluster", Name: logicalID}
	case "AWS::Neptune::DBInstance":
		r := &model.Resource{
			Type:         "neptune_cluster_instance",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "DBInstanceClass"),
		}
		// Neptune Serverless's real min NCU floor lives on the separate
		// AWS::Neptune::DBCluster this instance belongs to — same
		// cross-reference as parser.go's aws_neptune_cluster_instance case,
		// joined by DBClusterIdentifier's Ref (see cfnCrossRefIndex's doc
		// comment).
		if strings.EqualFold(r.InstanceType, "db.serverless") {
			if clusterRef, ok := cfnRefLogicalID(props["DBClusterIdentifier"]); ok {
				if ncu, ok := crossRefs.neptuneClusterServerlessNCU[clusterRef]; ok {
					r.MinCapacity = ncu
				}
			}
		}
		return r
	case "AWS::GlobalAccelerator::Accelerator":
		return &model.Resource{Type: "global_accelerator", Name: logicalID}
	// SubnetMappings mirrors the Terraform aws_networkfirewall_firewall
	// subnet_mapping read (pkg/parser/parser.go) — AWS bills one real
	// endpoint per subnet mapping, not one flat unit per firewall.
	case "AWS::NetworkFirewall::Firewall":
		return &model.Resource{
			Type:  "network_firewall",
			Name:  logicalID,
			Count: len(cfnMapList(props, params, "SubnetMappings")),
		}
	// AWS::Amplify::App: JobConfig.BuildComputeType picks the build-minute
	// rate (unset is AWS's STANDARD_8GB default); a WAFv2 association
	// targeting it adds Amplify's per-app firewall fee.
	case "AWS::Amplify::App":
		r := &model.Resource{Type: "amplify_app", Name: logicalID, AmplifyWAF: crossRefs.amplifyWAFApps[logicalID]}
		if jc := cfnNestedMap(props, "JobConfig"); jc != nil && !isCFNIntrinsic(jc) {
			r.AmplifyBuildComputeType = cfnString(jc, params, "BuildComputeType")
			raw, declared := jc["BuildComputeType"]
			if ref, ok := raw.(map[string]interface{}); ok && ref["Ref"] == "AWS::NoValue" {
				declared = false
			}
			if declared && r.AmplifyBuildComputeType == "" {
				r.AmplifyBuildComputeType = model.AmplifyBuildComputeTypeUnresolved
			}
		} else if _, declared := props["JobConfig"]; declared {
			// JobConfig itself is an intrinsic (Fn::If, ...): the size it
			// would set is unknown.
			r.AmplifyBuildComputeType = model.AmplifyBuildComputeTypeUnresolved
		}
		return r
	case "AWS::WAFv2::WebACL":
		return &model.Resource{
			Type:         "waf_web_acl",
			Name:         logicalID,
			WAFRuleCount: len(cfnMapList(props, params, "Rules")),
		}
	// AWS::ElasticBeanstalk::Environment's OptionSettings (Namespace/
	// OptionName/Value triples, confirmed against the real live
	// schema.cloudformation.us-east-1.amazonaws.com/
	// aws-elasticbeanstalk-environment.json registry schema) carry the same
	// real fields as Terraform's aws_elastic_beanstalk_environment.setting
	// block — see elasticBeanstalkEnvironmentResource's doc comment
	// (pkg/parser/parser.go) for the real, cited AWS-documented dimensions
	// this reads.
	case "AWS::ElasticBeanstalk::Environment":
		var settings []beanstalkSetting
		for _, s := range cfnMapList(props, params, "OptionSettings") {
			settings = append(settings, beanstalkSetting{
				namespace: cfnString(s, params, "Namespace"),
				name:      cfnString(s, params, "OptionName"),
				value:     cfnString(s, params, "Value"),
			})
		}
		return elasticBeanstalkEnvironmentResource(settings, logicalID, "")
	// StorageCapacity mirrors the Terraform aws_fsx_*_file_system
	// storage_capacity read (pkg/parser/parser.go) — see that case's doc
	// comment for why SizeGB (not a flat fallback) is what pkg/cost prices
	// when it's known. Windows/OpenZFS/Ontap-Configuration's DeploymentType
	// (nested per-type, unlike the top-level StorageCapacity) mirrors
	// Terraform's deployment_type read into MultiAZ — see
	// fsxDeploymentTypeIsMultiAZ's doc comment; Lustre has no Multi-AZ
	// deployment type.
	case "AWS::FSx::FileSystem":
		sizeGB := cfnInt(props, params, "StorageCapacity")
		switch strings.ToLower(cfnString(props, params, "FileSystemType")) {
		case "windows":
			dt, tp, iops := fsxExtrasCFN(cfnNestedMap(props, "WindowsConfiguration"), params)
			return &model.Resource{Type: "fsx_windows_file_system", Name: logicalID, SizeGB: sizeGB, MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops}
		case "lustre":
			lustreConfig := cfnNestedMap(props, "LustreConfiguration")
			storageType, throughput := fsxLustreExtrasCFN(props, lustreConfig, params)
			dt := strings.ToUpper(strings.TrimSpace(cfnString(lustreConfig, params, "DeploymentType")))
			return &model.Resource{Type: "fsx_lustre_file_system", Name: logicalID, SizeGB: sizeGB, VolumeType: storageType, FSxThroughputCapacity: throughput, FSxDeploymentType: dt}
		case "openzfs":
			dt, tp, iops := fsxExtrasCFN(cfnNestedMap(props, "OpenZFSConfiguration"), params)
			return &model.Resource{Type: "fsx_openzfs_file_system", Name: logicalID, SizeGB: sizeGB, MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops}
		case "ontap":
			dt, tp, iops := fsxExtrasCFN(cfnNestedMap(props, "OntapConfiguration"), params)
			return &model.Resource{Type: "fsx_ontap_file_system", Name: logicalID, SizeGB: sizeGB, MultiAZ: fsxDeploymentTypeIsMultiAZ(dt), FSxDeploymentType: dt, FSxThroughputCapacity: tp, FSxProvisionedIOPS: iops}
		default:
			return nil
		}
	case "AWS::Lightsail::Instance":
		return &model.Resource{
			Type:         "lightsail_instance",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "BundleId"),
			OS:           lightsailBlueprintOS(cfnString(props, params, "BlueprintId")),
		}
	// AWS::Lightsail::Database mirrors the Terraform aws_lightsail_database
	// read (pkg/parser/parser.go) — RelationalDatabaseBundleId is CFN's
	// name for the same bundle_id attribute.
	case "AWS::Lightsail::Database":
		return &model.Resource{
			Type:         "lightsail_database",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "RelationalDatabaseBundleId"),
		}
	// AWS::WorkSpaces::Workspace mirrors the Terraform
	// aws_workspaces_workspace read (pkg/parser/parser.go) — CFN's
	// WorkspaceProperties.RunningMode also allows "MANUAL" (a value
	// Terraform's own schema doesn't expose), which isn't a bulk-data-
	// confirmed price this tool has, so it falls through to
	// cost.PriceCatalog.HourlyRate's "unsupported workspaces running_mode"
	// case rather than being guessed at.
	case "AWS::WorkSpaces::Workspace":
		wsProps := cfnNestedMap(props, "WorkspaceProperties")
		return &model.Resource{
			Type:                  "workspaces_workspace",
			Name:                  logicalID,
			InstanceType:          cfnString(wsProps, params, "ComputeTypeName"),
			WorkspacesRunningMode: cfnString(wsProps, params, "RunningMode"),
		}
	// AWS::CodeBuild::Fleet mirrors the Terraform aws_codebuild_fleet read
	// (pkg/parser/parser.go) — note ComputeConfiguration's own nested
	// properties are lowerCamelCase ("instanceType", "vCpu", "memory",
	// "machineType"), unlike every top-level CFN property here, confirmed
	// directly against AWS's own template reference.
	case "AWS::CodeBuild::Fleet":
		computeConfig := cfnNestedMap(props, "ComputeConfiguration")
		return &model.Resource{
			Type:                          "codebuild_fleet",
			Name:                          logicalID,
			InstanceType:                  cfnString(props, params, "ComputeType"),
			CodeBuildFleetEnvironmentType: cfnString(props, params, "EnvironmentType"),
			CodeBuildFleetInstanceType:    cfnString(computeConfig, params, "instanceType"),
			CodeBuildFleetVCPU:            cfnInt(computeConfig, params, "vCpu"),
			CodeBuildFleetMemoryGiB:       cfnInt(computeConfig, params, "memory"),
			CodeBuildFleetMachineType:     cfnString(computeConfig, params, "machineType"),
			Count:                         cfnInt(props, params, "BaseCapacity"),
		}
	// AWS::SageMaker::App mirrors the Terraform aws_sagemaker_app read
	// (pkg/parser/parser.go).
	case "AWS::SageMaker::App":
		return &model.Resource{
			Type:                     "sagemaker_app",
			Name:                     logicalID,
			InstanceType:             cfnString(props, params, "AppType"),
			SageMakerAppInstanceType: cfnString(cfnNestedMap(props, "ResourceSpec"), params, "InstanceType"),
		}
	// AWS::MediaConvert::Queue mirrors the Terraform aws_media_convert_queue
	// read (pkg/parser/parser.go), but AWS's own CFN docs state CloudFormation
	// can only ever create ON_DEMAND queues (no ReservationPlanSettings
	// property exists in CFN at all) — so a CFN-sourced queue always falls
	// through to media_convert_queue's unpriced ON_DEMAND path, correctly,
	// with no special-casing needed here.
	case "AWS::MediaConvert::Queue":
		return &model.Resource{
			Type:                    "media_convert_queue",
			Name:                    logicalID,
			MediaConvertPricingPlan: cfnString(props, params, "PricingPlan"),
		}
	// AWS::MediaLive::Channel mirrors the Terraform aws_medialive_channel
	// read (pkg/parser/parser.go). CFN's real schema also exposes
	// Mpeg2Settings/Av1Settings (Terraform's doesn't), but this tool's
	// fetched output rates deliberately exclude MPEG-2/AV1 entirely (see
	// pkg/pricing.mediaLiveOutputHourlyPrices' doc comment), so CFN's
	// coverage here is intentionally kept identical to Terraform's:
	// H264Settings/H265Settings only.
	case "AWS::MediaLive::Channel":
		inputSpec := cfnNestedMap(props, "InputSpecification")
		channelClass := cfnString(props, params, "ChannelClass")
		channel := &model.Resource{
			Type:                     "medialive_channel",
			Name:                     logicalID,
			MediaLiveChannelClass:    channelClass,
			MediaLiveInputCodec:      cfnString(inputSpec, params, "Codec"),
			MediaLiveInputResolution: cfnString(inputSpec, params, "Resolution"),
			MediaLiveInputMaxBitrate: cfnString(inputSpec, params, "MaximumBitrate"),
		}

		encoderSettings := cfnNestedMap(props, "EncoderSettings")
		videoDescByName := map[string]map[string]interface{}{}
		for _, vd := range cfnMapList(encoderSettings, params, "VideoDescriptions") {
			if vdName := cfnString(vd, params, "Name"); vdName != "" {
				videoDescByName[vdName] = vd
			}
		}
		for _, og := range cfnMapList(encoderSettings, params, "OutputGroups") {
			for _, out := range cfnMapList(og, params, "Outputs") {
				vd, ok := videoDescByName[cfnString(out, params, "VideoDescriptionName")]
				if !ok {
					continue
				}
				if child := medialiveOutputChildFromCFNVideoDescription(vd, params, channelClass); child != nil {
					channel.Children = append(channel.Children, *child)
				}
			}
		}
		return channel
	case "AWS::DirectoryService::MicrosoftAD":
		return &model.Resource{
			Type:                    "directory_service",
			Name:                    logicalID,
			DirectoryServiceType:    "MicrosoftAD",
			DirectoryServiceEdition: cfnString(props, params, "Edition"),
		}
	case "AWS::DirectoryService::SimpleAD":
		return &model.Resource{
			Type:                 "directory_service",
			Name:                 logicalID,
			DirectoryServiceType: "SimpleAD",
			DirectoryServiceSize: cfnString(props, params, "Size"),
		}
	case "AWS::DAX::Cluster":
		// ReplicationFactor is DAX's real total node count (a required
		// property) -- see parser.go's aws_dax_cluster case. Scaled by the
		// generic resourceCount multiplier, not the per-node "dax_cluster"
		// pricing case.
		return &model.Resource{
			Type:         "dax_cluster",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "NodeType"),
			Count:        cfnInt(props, params, "ReplicationFactor"),
		}
	case "AWS::AmazonMQ::Broker":
		deploymentMode := cfnString(props, params, "DeploymentMode")
		return &model.Resource{
			Type:         "mq_broker",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "HostInstanceType"),
			MQEngineType: cfnString(props, params, "EngineType"),
			MultiAZ:      deploymentMode == "ACTIVE_STANDBY_MULTI_AZ" || deploymentMode == "CLUSTER_MULTI_AZ",
		}
	case "AWS::Backup::BackupVault":
		return &model.Resource{Type: "backup_vault", Name: logicalID}
	case "AWS::CloudHSM::Hsm":
		return &model.Resource{Type: "cloudhsm", Name: logicalID}
	// IpAddresses mirrors the Terraform aws_route53_resolver_endpoint
	// ip_address read (pkg/parser/parser.go) — AWS bills one real ENI/IP per
	// declared entry, not one flat unit per endpoint.
	case "AWS::Route53Resolver::ResolverEndpoint":
		return &model.Resource{
			Type:  "route53_resolver_endpoint",
			Name:  logicalID,
			Count: len(cfnMapList(props, params, "IpAddresses")),
		}
	case "AWS::SageMaker::NotebookInstance":
		return &model.Resource{
			Type:         "sagemaker_notebook",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "InstanceType"),
			// VolumeSizeInGB — the ML storage volume, priced per GB-month
			// (see parser.go's aws_sagemaker_notebook_instance case).
			SizeGB: cfnInt(props, params, "VolumeSizeInGB"),
		}
	// AWS::SageMaker::Endpoint: same cross-reference
	// sagemakerEndpointConfigIndex resolves for Terraform (see its doc
	// comment in parser.go) — joined here by logical ID via
	// cfnCrossRefIndex/cfnRefLogicalID, same "no live stack" reasoning
	// AutoScalingGroup's case above documents. Falls back to
	// "sagemaker_endpoint" with an empty InstanceType, unresolved, when
	// EndpointConfigName isn't a Ref to a config declared in the same
	// template. Every production variant is priced — see
	// sagemakerEndpointResource in parser.go.
	case "AWS::SageMaker::Endpoint":
		var variants []sagemakerEndpointVariant
		if raw, ok := props["EndpointConfigName"]; ok {
			if logicalRef, ok := cfnRefLogicalID(raw); ok {
				variants = crossRefs.sagemakerEndpointConfig[logicalRef]
			}
		}
		return sagemakerEndpointResource(logicalID, "", variants)
	// Protocols mirrors aws_transfer_server's protocols (pkg/parser/parser.go
	// — see its doc comment). CFN's schema requires at least one (minItems:
	// 1, no default), so this is always populated for real CFN input.
	case "AWS::Transfer::Server":
		return &model.Resource{
			Type:  "transfer_server",
			Name:  logicalID,
			Count: len(cfnStringList(props, params, "Protocols")),
		}
	case "AWS::DirectConnect::Connection":
		return &model.Resource{
			Type:                  "direct_connect_connection",
			Name:                  logicalID,
			InstanceType:          cfnString(props, params, "Bandwidth"),
			DirectConnectLocation: cfnString(props, params, "Location"),
		}
	case "AWS::ECR::Repository":
		return &model.Resource{Type: "ecr_repository", Name: logicalID}
	case "AWS::MWAA::Environment":
		return &model.Resource{
			Type:              "mwaa_environment",
			Name:              logicalID,
			InstanceType:      cfnString(props, params, "EnvironmentClass"),
			MWAAMinWorkers:    cfnInt(props, params, "MinWorkers"),
			MWAASchedulers:    cfnInt(props, params, "Schedulers"),
			MWAAMinWebservers: cfnInt(props, params, "MinWebservers"),
		}
	// UsageMode mirrors the Terraform aws_acmpca_certificate_authority
	// usage_mode read (pkg/parser/parser.go) — see that case's doc comment.
	case "AWS::ACMPCA::CertificateAuthority":
		if strings.EqualFold(cfnString(props, params, "UsageMode"), "SHORT_LIVED_CERTIFICATE") {
			return &model.Resource{Type: "acm_pca_short_lived_certificate", Name: logicalID}
		}
		return &model.Resource{Type: "acm_pca_general_purpose", Name: logicalID}
	// AWS::KinesisAnalyticsV2::Application: Count carries the real billed
	// KPU count (processing KPUs + the mandatory orchestration KPU), same
	// read as the Terraform aws_kinesisanalyticsv2_application case in
	// parser.go. See kdaFlinkKPUCount's doc comment.
	case "AWS::KinesisAnalyticsV2::Application":
		var kdaConfigType string
		var kdaParallelism, kdaParallelismPerKPU int
		if pc := cfnNestedMap(props, "ApplicationConfiguration", "FlinkApplicationConfiguration", "ParallelismConfiguration"); pc != nil {
			kdaConfigType = cfnString(pc, params, "ConfigurationType")
			kdaParallelism = cfnInt(pc, params, "Parallelism")
			kdaParallelismPerKPU = cfnInt(pc, params, "ParallelismPerKPU")
		}
		return &model.Resource{
			Type:  "kinesis_analytics_application",
			Name:  logicalID,
			Count: kdaFlinkKPUCount(cfnString(props, params, "RuntimeEnvironment"), kdaConfigType, kdaParallelism, kdaParallelismPerKPU),
		}
	case "AWS::AppRunner::Service":
		return &model.Resource{Type: "apprunner_service", Name: logicalID}
	case "AWS::ECR::PublicRepository":
		return &model.Resource{Type: "ecr_public_repository", Name: logicalID}
	// AWS::SSM::Parameter: same Advanced-only dispatch as aws_ssm_parameter
	// in parser.go (see its doc comment) — Standard is CloudFormation's
	// default when Type is unset.
	case "AWS::SSM::Parameter":
		if strings.ToLower(cfnString(props, params, "Tier")) != "advanced" {
			return nil
		}
		return &model.Resource{Type: "ssm_parameter_advanced", Name: logicalID}
	// DeploymentType mirrors the Terraform aws_timestreaminfluxdb_db_instance
	// deployment_type read (pkg/parser/parser.go) — see that case's doc
	// comment.
	case "AWS::Timestream::InfluxDBInstance":
		return &model.Resource{
			Type:         "timestream_influxdb_instance",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "DbInstanceType"),
			MultiAZ:      strings.EqualFold(cfnString(props, params, "DeploymentType"), "WITH_MULTIAZ_STANDBY"),
			// AllocatedStorage / DbStorageType — priced per GB-month (see
			// parser.go's aws_timestreaminfluxdb_db_instance case).
			SizeGB:     cfnInt(props, params, "AllocatedStorage"),
			VolumeType: cfnString(props, params, "DbStorageType"),
		}
	// AWS::EMR::Cluster: same master/core instance group extraction as
	// aws_emr_cluster in parser.go (see its doc comment and model.Resource.
	// EMRCoreInstanceType's doc comment).
	case "AWS::EMR::Cluster":
		instances := cfnNestedMap(props, "Instances")
		master := cfnNestedMap(instances, "MasterInstanceGroup")
		core := cfnNestedMap(instances, "CoreInstanceGroup")
		r := &model.Resource{
			Type:                   "emr_cluster",
			Name:                   logicalID,
			InstanceType:           cfnString(master, params, "InstanceType"),
			EMRMasterInstanceCount: cfnInt(master, params, "InstanceCount"),
		}
		if core != nil {
			r.EMRCoreInstanceType = cfnString(core, params, "InstanceType")
			count := cfnInt(core, params, "InstanceCount")
			if count <= 0 {
				count = 1
			}
			r.EMRCoreInstanceCount = count
		}
		return r
	// AWS::EMR::InstanceGroupConfig is EMR's real standalone resource for
	// adding CORE/TASK instance groups to an existing cluster (JobFlowId) —
	// the equivalent of Terraform's aws_emr_instance_group (parser.go). It
	// falls through the generic fallback to a $0 "emr_instancegroupconfig"
	// otherwise. The primary/master group is always declared inline in
	// AWS::EMR::Cluster.Instances (never as a standalone InstanceGroupConfig,
	// which requires an already-running JobFlowId), so mapping every
	// standalone group here can't double-count the cluster's own master.
	case "AWS::EMR::InstanceGroupConfig":
		count := cfnInt(props, params, "InstanceCount")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:         "emr_task_instance_group",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "InstanceType"),
			Count:        count,
		}
	// AWS::Kendra::Index: same developer/enterprise edition dispatch as
	// aws_kendra_index in parser.go (see its doc comment).
	case "AWS::Kendra::Index":
		edition := "enterprise"
		if strings.ToLower(cfnString(props, params, "Edition")) == "developer_edition" {
			edition = "developer"
		}
		capacityUnits := cfnNestedMap(props, "CapacityUnits")
		return &model.Resource{
			Type:                       "kendra_index",
			Name:                       logicalID,
			InstanceType:               edition,
			KendraQueryCapacityUnits:   cfnInt(capacityUnits, params, "QueryCapacityUnits"),
			KendraStorageCapacityUnits: cfnInt(capacityUnits, params, "StorageCapacityUnits"),
		}
	// AWS::MemoryDB::Cluster: same node_type/engine composite key as
	// aws_memorydb_cluster in parser.go (see its doc comment).
	case "AWS::MemoryDB::Cluster":
		engine := strings.ToLower(cfnString(props, params, "Engine"))
		if engine == "" {
			engine = "redis"
		}
		return &model.Resource{
			Type:         "memorydb_cluster",
			Name:         logicalID,
			InstanceType: strings.ToLower(cfnString(props, params, "NodeType")) + "_" + engine,
			Count:        memoryDBNodeCount(cfnInt(props, params, "NumShards"), hasKey(props, "NumReplicasPerShard"), cfnInt(props, params, "NumReplicasPerShard")),
		}
	// AWS::ManagedBlockchain::Node — a dedicated node resource whose
	// NodeConfiguration.InstanceType is a real, separately-billed
	// "Blockchain Instance" (bc.m5.xlarge ≈ $0.307/hr in us-east-1, keyed
	// in managedBlockchainNodeHourly). CloudFormation is the only IaC
	// format that can create the resource — the Terraform provider has no
	// managedblockchain resources at all and pulumi-aws has no
	// managedblockchain module, so parser.go's / pulumi.go's
	// aws_managedblockchain_node cases only ever match hand-written
	// fixtures. (The member's optional bundled initial node,
	// AWS::ManagedBlockchain::Member.NodeConfiguration, stays unmapped —
	// same instance-type shape but enough surrounding ambiguity that it's
	// not worth the guess.)
	case "AWS::ManagedBlockchain::Node":
		return &model.Resource{
			Type:         "managedblockchain_node",
			Name:         logicalID,
			InstanceType: cfnString(cfnNestedMap(props, "NodeConfiguration"), params, "InstanceType"),
		}
	case "AWS::GameLift::Fleet":
		return &model.Resource{
			Type:         "gamelift_fleet",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "EC2InstanceType"),
		}
	// AWS::KafkaConnect::Connector: same provisioned-capacity-only dispatch
	// as aws_mskconnect_connector in parser.go (see its doc comment).
	case "AWS::KafkaConnect::Connector":
		capacity := cfnNestedMap(props, "Capacity")
		provisioned := cfnNestedMap(capacity, "ProvisionedCapacity")
		if provisioned == nil {
			return nil
		}
		mcuCount := cfnInt(provisioned, params, "McuCount")
		workerCount := cfnInt(provisioned, params, "WorkerCount")
		if mcuCount <= 0 {
			mcuCount = 1
		}
		if workerCount <= 0 {
			workerCount = 1
		}
		return &model.Resource{
			Type:  "mskconnect_connector",
			Name:  logicalID,
			Count: mcuCount * workerCount,
		}
	case "AWS::DocDBElastic::Cluster":
		shardCapacity := cfnInt(props, params, "ShardCapacity")
		shardCount := cfnInt(props, params, "ShardCount")
		if shardCapacity <= 0 {
			shardCapacity = 1
		}
		if shardCount <= 0 {
			shardCount = 1
		}
		return &model.Resource{
			Type:  "docdb_elastic_cluster",
			Name:  logicalID,
			Count: shardCapacity * shardCount,
		}
	case "AWS::OpenSearchServerless::Collection":
		return &model.Resource{Type: "opensearchserverless_collection", Name: logicalID}
	// AWS::AppStream::Fleet: same instance_type/desired_instances extraction
	// as aws_appstream_fleet in parser.go (see its doc comment).
	case "AWS::AppStream::Fleet":
		computeCapacity := cfnNestedMap(props, "ComputeCapacity")
		desired := cfnInt(computeCapacity, params, "DesiredInstances")
		if desired <= 0 {
			desired = 1
		}
		return &model.Resource{
			Type:         "appstream_fleet",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "InstanceType"),
			Count:        desired,
		}
	// AWS::StorageGateway::Gateway: same FILE_FSX_SMB-only dispatch as
	// aws_storagegateway_gateway in parser.go (see its doc comment).
	case "AWS::StorageGateway::Gateway":
		if strings.ToUpper(cfnString(props, params, "GatewayType")) != "FILE_FSX_SMB" {
			return nil
		}
		return &model.Resource{Type: "storagegateway_fsx_smb", Name: logicalID}
	// AWS::EC2::Host: same instance_family/instance_type dispatch as
	// aws_ec2_host in parser.go (see its doc comment) — InstanceType (e.g.
	// "m5.2xlarge") derives the family prefix when InstanceFamily isn't set.
	case "AWS::EC2::Host":
		family := cfnString(props, params, "InstanceFamily")
		if family == "" {
			if instanceType := cfnString(props, params, "InstanceType"); instanceType != "" {
				if dot := strings.Index(instanceType, "."); dot > 0 {
					family = instanceType[:dot]
				}
			}
		}
		if family == "" {
			return nil
		}
		return &model.Resource{Type: "ec2_dedicated_host", Name: logicalID, InstanceType: family}
	// AWS::NeptuneGraph::Graph: same provisioned_memory dispatch as
	// aws_neptunegraph_graph in parser.go (see its doc comment).
	case "AWS::NeptuneGraph::Graph":
		provisionedMemory := cfnInt(props, params, "ProvisionedMemory")
		if provisionedMemory <= 0 {
			provisionedMemory = 16
		}
		r := &model.Resource{Type: "neptune_analytics_graph", Name: logicalID, Count: provisionedMemory}
		if _, ok := props["ReplicaCount"]; ok {
			n := cfnInt(props, params, "ReplicaCount")
			r.NeptuneGraphReplicas = &n
		}
		return r
	// AWS::QBusiness::Index: same edition/units dispatch as
	// aws_qbusiness_index in parser.go (see its doc comment).
	case "AWS::QBusiness::Index":
		edition := strings.ToLower(cfnString(props, params, "Type"))
		if edition == "" {
			edition = "starter"
		}
		capacityConfig := cfnNestedMap(props, "CapacityConfiguration")
		units := cfnInt(capacityConfig, params, "Units")
		if units <= 0 {
			units = 1
		}
		return &model.Resource{
			Type:         "qbusiness_index",
			Name:         logicalID,
			InstanceType: edition,
			Count:        units,
		}
	case "AWS::EC2::ClientVpnEndpoint":
		// AWS bills the endpoint-hour rate per associated subnet, not per
		// endpoint (see cfnCrossRefIndex.clientVPNAssociationCount). 0 (no
		// associations found in this same template) falls back to one
		// endpoint-hour via resourceCount.
		return &model.Resource{
			Type:  "ec2_client_vpn_endpoint",
			Name:  logicalID,
			Count: crossRefs.clientVPNAssociationCount[logicalID],
		}
	// AWS::Lambda::Alias's optional ProvisionedConcurrencyConfig property
	// (round 29) mirrors Terraform's dedicated aws_lambda_provisioned_
	// concurrency_config resource — CloudFormation has no separate resource
	// type for this (confirmed against the live CloudFormation registry
	// schema, schema.cloudformation.us-east-1.amazonaws.com/
	// aws-lambda-alias.json: ProvisionedConcurrencyConfig.
	// ProvisionedConcurrentExecutions, a required integer once the block is
	// present), so it's configured as a property on the Alias resource
	// instead — previously left unmapped entirely (no property shape had
	// been confirmed), silently pricing every CloudFormation-declared
	// provisioned-concurrency alias at $0. Same Count/LambdaArchitecture
	// reuse as parser.go's "aws_lambda_provisioned_concurrency_config" case;
	// FunctionName is typically a {"Ref": "..."} to the function's logical
	// ID (see cfnCrossRefIndex.lambdaFunctionArchitecture's doc comment), so
	// LambdaArchitecture only resolves when the Alias references a Lambda
	// function declared in this same template. A plain alias with no
	// ProvisionedConcurrencyConfig block falls through to the generic
	// "lambda_alias" type below (correctly $0 — an alias by itself has no
	// real AWS charge).
	case "AWS::Lambda::Alias":
		pcConfig := cfnNestedMap(props, "ProvisionedConcurrencyConfig")
		count := cfnInt(pcConfig, params, "ProvisionedConcurrentExecutions")
		if pcConfig == nil || count <= 0 {
			// No provisioned concurrency declared -- same generic
			// "lambda_alias" type normalizeCFNResourceType's fallback would
			// have produced, still counted in total_resources (correctly
			// $0: a plain alias has no real AWS charge of its own).
			return &model.Resource{Type: "lambda_alias", Name: logicalID}
		}
		r := &model.Resource{Type: "lambda_provisioned_concurrency_config", Name: logicalID, Count: count}
		if functionID, ok := cfnRefLogicalID(props["FunctionName"]); ok {
			r.LambdaArchitecture = crossRefs.lambdaFunctionArchitecture[functionID]
		}
		return r
	// CloudFormation has no resource type for creating a standalone EBS
	// snapshot at all (only AWS::EC2::Volume, whose own SnapshotId is a
	// source to restore from, not a snapshot being created) — so unlike
	// Terraform's aws_ebs_snapshot and Pulumi's aws:ebs/snapshot:Snapshot,
	// there's nothing to map here.
	case "AWS::OSIS::Pipeline":
		minUnits := cfnInt(props, params, "MinUnits")
		if minUnits <= 0 {
			minUnits = 1
		}
		return &model.Resource{Type: "osis_pipeline", Name: logicalID, Count: minUnits}
	// WorkerType/NumberOfWorkers mirror aws_glue_job's worker_type/
	// number_of_workers (pkg/parser/parser.go — see its doc comment). Had no
	// case at all before this fix — a real CFN-declared Glue Job resolved to
	// the right "glue_job" resource.Type via the generic type normalizer,
	// but with InstanceType/Count always empty/zero, so it was always
	// unpriced (HourlyRate's "glue_job" case errors on a missing
	// worker_type/number_of_workers) regardless of what was really declared.
	case "AWS::Glue::Job":
		return &model.Resource{
			Type:         "glue_job",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "WorkerType"),
			Count:        cfnInt(props, params, "NumberOfWorkers"),
		}
	case "AWS::DMS::ReplicationInstance":
		return &model.Resource{
			Type:         "dms_replication_instance",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "ReplicationInstanceClass"),
			MultiAZ:      cfnBool(props, params, "MultiAZ"),
		}
	// AWS::DMS::ReplicationConfig is DMS's newer serverless replication mode
	// — see parser.go's "aws_dms_replication_config" case for the real
	// per-DCU-hour pricing model this feeds. ComputeConfig.MinCapacityUnits/
	// MultiAZ mirror Terraform's compute_config.min_capacity_units/multi_az
	// exactly (confirmed against the real CFN resource provider schema,
	// schema.cloudformation.us-east-1.amazonaws.com/aws-dms-replicationconfig.json).
	case "AWS::DMS::ReplicationConfig":
		computeConfig := cfnNestedMap(props, "ComputeConfig")
		return &model.Resource{
			Type:        "dms_replication_config",
			Name:        logicalID,
			MinCapacity: cfnFloat(computeConfig, params, "MinCapacityUnits"),
			MultiAZ:     cfnBool(computeConfig, params, "MultiAZ"),
		}
	// AWS::Synthetics::Canary is priced by CloudWatch Synthetics' real flat
	// per-run rate combined with a real runs/month figure derived from its
	// own declared Schedule.Expression -- see parser.go's
	// "aws_synthetics_canary" case for the shared pricing model this feeds.
	// Schedule.Expression mirrors Terraform's schedule.expression exactly
	// (confirmed against the real CFN resource provider schema,
	// schema.cloudformation.us-east-1.amazonaws.com/aws-synthetics-canary.json
	// -- Schedule.Expression is Required).
	case "AWS::Synthetics::Canary":
		schedule := cfnNestedMap(props, "Schedule")
		return &model.Resource{
			Type:                               "synthetics_canary",
			Name:                               logicalID,
			SyntheticsCanaryScheduleExpression: cfnString(schedule, params, "Expression"),
		}
	// AWS::EMRServerless::Application mirrors Terraform's
	// aws_emrserverless_application -- see parser.go's case for the shared
	// pricing model this feeds. InitialCapacity is a real list of
	// {Key,Value} pairs (confirmed against the real CFN resource provider
	// schema's InitialCapacityConfigMap definition -- NOT a plain keyed
	// JSON object), each Value.WorkerCount/WorkerConfiguration.
	// {Cpu,Memory,Disk} mirroring Terraform's
	// initial_capacity_config.worker_count/worker_configuration.
	// {cpu,memory,disk} exactly.
	case "AWS::EMRServerless::Application":
		architecture := cfnString(props, params, "Architecture")
		app := &model.Resource{
			Type:                      "emrserverless_application",
			Name:                      logicalID,
			EMRServerlessArchitecture: architecture,
		}
		for _, ic := range cfnMapList(props, params, "InitialCapacity") {
			value := cfnNestedMap(ic, "Value")
			if value == nil {
				continue
			}
			workerConfig := cfnNestedMap(value, "WorkerConfiguration")
			app.Children = append(app.Children, model.Resource{
				Type:                        "emrserverless_application_worker_group",
				Name:                        cfnString(ic, params, "Key"),
				Count:                       cfnInt(value, params, "WorkerCount"),
				EMRServerlessArchitecture:   architecture,
				EMRServerlessWorkerVCPU:     emrServerlessParseWorkerResourceString(cfnString(workerConfig, params, "Cpu")),
				EMRServerlessWorkerMemoryGB: emrServerlessParseWorkerResourceString(cfnString(workerConfig, params, "Memory")),
				EMRServerlessWorkerDiskGB:   emrServerlessParseWorkerResourceString(cfnString(workerConfig, params, "Disk")),
			})
		}
		return app
	// InstancePlatform/Tenancy mirror aws_ec2_capacity_reservation's
	// instance_platform/tenancy (pkg/parser/parser.go — see its doc
	// comment). Both are required top-level properties in the real CFN
	// schema, using the same underlying EC2 API enum values Terraform's
	// instance_platform passes through unmodified, so
	// capacityReservationOS's mapping applies unchanged. Previously left
	// unread entirely here, so a real CFN-declared Windows/RHEL/SUSE or
	// dedicated-tenancy reservation silently priced as a cheaper Linux/
	// shared-tenancy one.
	case "AWS::EC2::CapacityReservation":
		count := cfnInt(props, params, "InstanceCount")
		if count <= 0 {
			count = 1
		}
		return &model.Resource{
			Type:         "ec2_capacity_reservation",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "InstanceType"),
			OS:           capacityReservationOS(cfnString(props, params, "InstancePlatform")),
			Tenancy:      cfnString(props, params, "Tenancy"),
			Count:        count,
		}
	case "AWS::CodePipeline::Pipeline":
		return &model.Resource{Type: "codepipeline", Name: logicalID}
	// AWS::RedshiftServerless::Workgroup: same real base_capacity dispatch
	// as aws_redshiftserverless_workgroup in parser.go (see its doc
	// comment).
	case "AWS::RedshiftServerless::Workgroup":
		baseCapacity := cfnInt(props, params, "BaseCapacity")
		if baseCapacity <= 0 {
			baseCapacity = 128
		}
		return &model.Resource{Type: "redshiftserverless_workgroup", Name: logicalID, Count: baseCapacity}
	case "AWS::EC2::NatGateway":
		return &model.Resource{Type: "nat_gateway", Name: logicalID}
	// AWS::EC2::VerifiedAccessEndpoint: EndpointType mirrors the Terraform
	// aws_verifiedaccess_endpoint read (pkg/parser/parser.go) — see its
	// comment for the real AWS rate split.
	case "AWS::EC2::VerifiedAccessEndpoint":
		resourceType := "verifiedaccess_endpoint"
		if strings.EqualFold(cfnString(props, params, "EndpointType"), "cidr") {
			resourceType = "verifiedaccess_endpoint_non_http"
		}
		return &model.Resource{Type: resourceType, Name: logicalID}
	// AWS::VpcLattice::Service mirrors the Terraform aws_vpclattice_service
	// read (pkg/parser/parser.go) — flat per-hour, no priced attribute.
	case "AWS::VpcLattice::Service":
		return &model.Resource{Type: "vpclattice_service", Name: logicalID}
	// AWS::APS::Scraper mirrors the Terraform aws_prometheus_scraper read
	// (pkg/parser/parser.go) — flat per-hour, no priced attribute.
	case "AWS::APS::Scraper":
		return &model.Resource{Type: "prometheus_scraper", Name: logicalID}
	// AWS::DataSync::Task mirrors the Terraform aws_datasync_task read
	// (pkg/parser/parser.go) — no TaskMode property exists in CFN's real
	// schema at all (confirmed against AWS's CFN docs), so every
	// CFN-declared task is treated as Basic mode, matching AWS's own
	// default when the mode isn't specified.
	case "AWS::DataSync::Task":
		return &model.Resource{Type: "datasync_task", Name: logicalID}
	// AWS::KinesisVideo::Stream mirrors the Terraform aws_kinesis_video_stream
	// read (pkg/parser/parser.go).
	case "AWS::KinesisVideo::Stream":
		return &model.Resource{
			Type:                       "kinesis_video_stream",
			Name:                       logicalID,
			KinesisVideoStreamName:     cfnString(props, params, "Name"),
			KinesisVideoRetentionHours: cfnInt(props, params, "DataRetentionInHours"),
		}
	// AWS::DSQL::Cluster mirrors the Terraform aws_dsql_cluster read
	// (pkg/parser/parser.go) — no capacity attribute to read.
	case "AWS::DSQL::Cluster":
		return &model.Resource{Type: "aurora_dsql_cluster", Name: logicalID}
	// AWS::StepFunctions::StateMachine mirrors the Terraform
	// aws_sfn_state_machine read (pkg/parser/parser.go) —
	// StateMachineType is CFN's real property name for the same
	// STANDARD/EXPRESS choice ("type" in Terraform).
	case "AWS::StepFunctions::StateMachine":
		return &model.Resource{
			Type:              "step_functions",
			Name:              logicalID,
			StepFunctionsType: cfnString(props, params, "StateMachineType"),
		}
	// AWS::Logs::LogGroup mirrors the Terraform aws_cloudwatch_log_group
	// read (pkg/parser/parser.go) — LogGroupClass is CFN's real property
	// name for the same STANDARD/INFREQUENT_ACCESS/DELIVERY choice
	// ("log_group_class" in Terraform).
	case "AWS::Logs::LogGroup":
		return &model.Resource{
			Type:                            "cloudwatch_log_group",
			Name:                            logicalID,
			CloudWatchLogGroupClass:         cfnString(props, params, "LogGroupClass"),
			CloudWatchLogGroupRetentionDays: cfnInt(props, params, "RetentionInDays"),
		}
	// AWS::CloudWatch::Alarm mirrors the Terraform
	// aws_cloudwatch_metric_alarm read (pkg/parser/parser.go) — "Period"
	// is CFN's real property name for the same seconds-based resolution
	// choice ("period" in Terraform).
	case "AWS::CloudWatch::Alarm":
		period := cfnInt(props, params, "Period")
		return &model.Resource{
			Type:                          "cloudwatch_alarm",
			Name:                          logicalID,
			CloudWatchAlarmHighResolution: period > 0 && period < 60,
		}
	// AWS::CloudWatch::CompositeAlarm mirrors the Terraform
	// aws_cloudwatch_composite_alarm read (pkg/parser/parser.go) — no
	// period/resolution property exists in either real schema.
	case "AWS::CloudWatch::CompositeAlarm":
		return &model.Resource{Type: "cloudwatch_composite_alarm", Name: logicalID}
	case "AWS::EC2::EIP":
		return &model.Resource{Type: "eip", Name: logicalID}
	case "AWS::EC2::VPC":
		return &model.Resource{Type: "vpc", Name: logicalID}
	case "AWS::ElasticLoadBalancingV2::LoadBalancer":
		typeName := "alb"
		switch strings.ToLower(cfnString(props, params, "Type")) {
		case "network":
			typeName = "nlb"
		case "gateway":
			typeName = "gwlb"
		}
		return &model.Resource{Type: typeName, Name: logicalID}
	case "AWS::ElasticLoadBalancing::LoadBalancer":
		return &model.Resource{Type: "elb", Name: logicalID}
	// DistributionConfig.Origins[].OriginShield.Enabled mirrors the
	// Terraform origin[].origin_shield.enabled read (pkg/parser/parser.go)
	// — confirmed present in the live CloudFormation registry schema
	// (schema.cloudformation.us-east-1.amazonaws.com/
	// aws-cloudfront-distribution.json, DistributionConfig.Origins is a
	// plain array of Origin, each with an OriginShield.Enabled). Previously
	// left unread entirely here, so a real CloudFormation-declared
	// distribution with Origin Shield enabled silently missed that real
	// per-request surcharge outright (once combined with a --usage-file
	// request-count override — see
	// model.Resource.CloudFrontOriginShieldEnabled's doc comment).
	case "AWS::CloudFront::Distribution":
		originShieldEnabled := false
		distConfig := cfnNestedMap(props, "DistributionConfig")
		for _, origin := range cfnMapList(distConfig, params, "Origins") {
			if cfnBool(cfnNestedMap(origin, "OriginShield"), params, "Enabled") {
				originShieldEnabled = true
				break
			}
		}
		return &model.Resource{
			Type:                          "cloudfront_distribution",
			Name:                          logicalID,
			CloudFrontOriginShieldEnabled: originShieldEnabled,
		}
	// SnapStart.ApplyOn mirrors the Terraform snap_start.apply_on read
	// (pkg/parser/parser.go) — confirmed present in the live CloudFormation
	// registry schema (schema.cloudformation.us-east-1.amazonaws.com/
	// aws-lambda-function.json, enum PublishedVersions/None). Previously
	// left unread entirely here, so a real CloudFormation-declared function
	// with SnapStart's Cached tier enabled silently missed that real
	// GB-second surcharge outright.
	case "AWS::Lambda::Function":
		return &model.Resource{
			Type:                     "lambda_function",
			Name:                     logicalID,
			LambdaMemoryMB:           cfnInt(props, params, "MemorySize"),
			LambdaArchitecture:       lambdaArchitectureFrom(cfnStringList(props, params, "Architectures")),
			LambdaEphemeralStorageMB: cfnInt(cfnNestedMap(props, "EphemeralStorage"), params, "Size"),
			LambdaSnapStartApplyOn:   cfnString(cfnNestedMap(props, "SnapStart"), params, "ApplyOn"),
		}
	// AWS::Batch::ComputeEnvironment mirrors aws_batch_compute_environment
	// (pkg/parser/parser.go) — had no case at all before this fix, so a
	// real CloudFormation-declared EC2 Batch compute environment was
	// invisible to this tool entirely, not just unpriced (see
	// model.Resource.BatchComputeEnvironmentType's doc comment for why
	// only "EC2" carries pricing-relevant fields, and why
	// InstanceTypes==["optimal"]/desired vCPU 0 stay unguessed). Confirmed
	// via the live CloudFormation registry schema: ComputeResources.Type/
	// InstanceTypes/DesiredvCpus/MinvCpus are the real property names
	// (InstanceTypes plural, unlike Terraform's confusingly-singular-named
	// but list-typed instance_type — cfnStringListFirst takes the first
	// declared type, same as Terraform's getString-on-a-list behavior).
	case "AWS::Batch::ComputeEnvironment":
		computeResources := cfnNestedMap(props, "ComputeResources")
		envType := cfnString(computeResources, params, "Type")
		r := &model.Resource{
			Type:                        "batch_compute_environment",
			Name:                        logicalID,
			BatchComputeEnvironmentType: envType,
		}
		if strings.EqualFold(envType, "EC2") {
			if it := cfnStringListFirst(computeResources, params, "InstanceTypes"); it != "optimal" {
				r.InstanceType = it
			}
			// min_vcpus is the billed floor, not desired_vcpus — see
			// parser.go's aws_batch_compute_environment case.
			r.MinCapacity = float64(cfnInt(computeResources, params, "MinvCpus"))
			if desired := cfnInt(computeResources, params, "DesiredvCpus"); desired > 0 {
				r.BatchDesiredVCPU = float64(desired)
			}
		}
		return r
	// AWS::ECS::Service's real declared DesiredCount and, when its
	// TaskDefinition can be resolved against a Fargate-compatible
	// AWS::ECS::TaskDefinition (round 29 — see cfnCrossRefIndex.
	// taskDefinitionFargateSize's doc comment), that task's real cpu/
	// memory -- mirrors parser.go's "aws_ecs_service" case, including the
	// same LaunchType "EC2"/"EXTERNAL" exclusion (an explicit real signal
	// the service does NOT run on Fargate even if its task definition
	// happens to be Fargate-compatible). TaskDefinition only resolves when
	// it's a {"Ref": "..."} to a task definition declared in this same
	// template -- a plain string (a literal family:revision, or an
	// imported ARN) stays unresolved rather than guessed, same posture as
	// every other cfnRefLogicalID-based join in this file.
	case "AWS::ECS::Service":
		r := &model.Resource{Type: "ecs_service", Name: logicalID}
		if desired := cfnInt(props, params, "DesiredCount"); desired > 0 {
			r.Count = desired
		} else if cfnIsExplicitZeroInt(props, params, "DesiredCount") {
			r.DesiredZero = true
		}
		launchType := strings.ToLower(strings.TrimSpace(cfnString(props, params, "LaunchType")))
		if launchType == "ec2" || launchType == "external" {
			r.ECSEC2LaunchType = true
		} else {
			var providers []string
			if list, ok := props["CapacityProviderStrategy"].([]interface{}); ok {
				for _, item := range list {
					if m, ok := item.(map[string]interface{}); ok {
						providers = append(providers, cfnString(m, params, "CapacityProvider"))
					}
				}
			}
			r.ECSFargateSpot = ecsUsesFargateSpot(providers)
			if taskDefID, ok := cfnRefLogicalID(props["TaskDefinition"]); ok {
				if size, ok := crossRefs.taskDefinitionFargateSize[taskDefID]; ok {
					applyServiceTaskDefinitionSize(r, size, ecsServiceRunsOnFargate(launchType, providers))
				}
			}
		}
		return r
	// AWS::ECS::TaskDefinition's real Cpu/Memory (both real, string-typed
	// top-level properties, same units as Terraform's cpu/memory) only
	// mean Fargate pricing when RequiresCompatibilities is unambiguously
	// exactly ["FARGATE"] -- same reasoning as parser.go's
	// buildTaskDefinitionFargateIndex doc comment. Already resolved by (and
	// priced through) some AWS::ECS::Service in this same template -- see
	// cfnCrossRefIndex.referencedFargateTaskDefinitions' doc comment for
	// why pricing this standalone resource too would double-count the same
	// running Fargate compute (same "_referenced" sentinel-type mechanism
	// as parser.go's "aws_ecs_task_definition" case).
	case "AWS::ECS::TaskDefinition":
		r := &model.Resource{Type: "ecs_task_definition", Name: logicalID}
		compat := cfnStringList(props, params, "RequiresCompatibilities")
		if len(compat) == 1 && strings.EqualFold(compat[0], "FARGATE") {
			if cpuUnits := cfnFloat(props, params, "Cpu"); cpuUnits > 0 {
				r.PodVCPU = cpuUnits / 1024
			}
			if memoryMB := cfnFloat(props, params, "Memory"); memoryMB > 0 {
				r.PodMemoryGB = memoryMB / 1024
			}
			r.SizeGB = cfnInt(cfnNestedMap(props, "EphemeralStorage"), params, "SizeInGiB")
			runtimePlatform := cfnNestedMap(props, "RuntimePlatform")
			r.ECSCPUArchitecture = cfnString(runtimePlatform, params, "CpuArchitecture")
			r.ECSOperatingSystemFamily = cfnString(runtimePlatform, params, "OperatingSystemFamily")
		} else if ecsCompatExcludesFargate(compat) {
			r.ECSEC2LaunchType = true
		}
		if crossRefs.referencedFargateTaskDefinitions[logicalID] {
			r.Type = "ecs_task_definition_referenced"
		}
		return r
	// UpgradePolicy.SupportType/ComputeConfig.Enabled mirror
	// aws_eks_cluster's upgrade_policy.support_type/compute_config.enabled
	// (pkg/parser/parser.go) — confirmed present in the live CloudFormation
	// registry schema (schema.cloudformation.us-east-1.amazonaws.com/
	// aws-eks-cluster.json has both at the top level, same shape as
	// Terraform's). Previously left unread entirely here, so a real
	// CloudFormation-declared EKS cluster with Extended Support enabled
	// silently missed that surcharge outright — see
	// model.Resource.EKSUpgradePolicySupportType's doc comment for why
	// support_type is read literally, not inferred from version.
	case "AWS::EKS::Cluster":
		return &model.Resource{
			Type:                        "eks_cluster",
			Name:                        logicalID,
			EKSUpgradePolicySupportType: cfnString(cfnNestedMap(props, "UpgradePolicy"), params, "SupportType"),
			EKSAutoModeEnabled:          cfnBool(cfnNestedMap(props, "ComputeConfig"), params, "Enabled"),
		}
	// AWS::EKS::Capability mirrors aws_eks_capability (pkg/parser/parser.go)
	// — confirmed real: schema.cloudformation.us-east-1.amazonaws.com/
	// aws-eks-capability.json exists with a required top-level "Type"
	// property (ACK/KRO/ARGOCD), the same real per-capability-hour rate
	// dimension Terraform's case already reads. This resource type had no
	// case at all before this fix — a real CloudFormation-declared EKS
	// Capability was invisible to this tool entirely, not even flagged
	// unpriced. No cross-reference to the owning cluster needed (unlike
	// Terraform's nesting) — pkg/cost.HourlyRate's "eks_capability" case
	// only needs CapabilityType.
	case "AWS::EKS::Capability":
		return &model.Resource{
			Type:           "eks_capability",
			Name:           logicalID,
			CapabilityType: cfnString(props, params, "Type"),
		}
	// AWS::EKS::FargateProfile: same "no per-pod cpu/memory to read,
	// priced via the assumed Fargate baseline" reasoning as
	// aws_eks_fargate_profile in parser.go (see its doc comment).
	case "AWS::EKS::FargateProfile":
		return &model.Resource{Type: "eks_fargate_profile", Name: logicalID}
	// AWS::EKS::Nodegroup: round 25 -- mirrors aws_eks_node_group's
	// launch_template cross-reference in parser.go (see its doc comment for
	// why this is a real, needed cross-reference despite this case's former
	// assumption otherwise). The real LaunchTemplateSpecification type
	// (confirmed against schema.cloudformation.us-east-1.amazonaws.com/
	// aws-eks-nodegroup.json) uses plain "Id"/"Name" properties -- a
	// different shape from AWS::AutoScaling::AutoScalingGroup's
	// "LaunchTemplateId"/"LaunchTemplateName" above, so not reusable
	// verbatim -- resolved the same logical-ID-Ref way via
	// crossRefs.launchTemplateInstanceType.
	case "AWS::EKS::Nodegroup":
		scalingConfig := cfnNestedMap(props, "ScalingConfig")
		instanceType := cfnStringListFirst(props, params, "InstanceTypes")
		// blockDevices is looked up independent of whether instanceType
		// above already resolved from InstanceTypes -- see the identical
		// Terraform aws_eks_node_group case's doc comment for why a real
		// node group can declare InstanceTypes directly AND still reference
		// a LaunchTemplate purely for its BlockDeviceMappings/other config.
		var blockDevices []blockDeviceSpec
		var ltImage string
		if lt := cfnNestedMap(props, "LaunchTemplate"); lt != nil {
			ltImage = crossRefs.launchTemplateImage[cfnLaunchTemplateRef(lt, "Id", "Name")]
			raw, ok := lt["Id"]
			if !ok {
				raw, ok = lt["Name"]
			}
			if ok {
				if logicalRef, ok := cfnRefLogicalID(raw); ok {
					blockDevices = crossRefs.launchTemplateBlockDevices[logicalRef]
					if instanceType == "" {
						instanceType = crossRefs.launchTemplateInstanceType[logicalRef]
					}
				}
			}
		}
		r := &model.Resource{
			Type:         "ec2",
			Name:         logicalID,
			InstanceType: instanceType,
			// CapacityType "SPOT" (vs "ON_DEMAND"/"CAPACITY_BLOCK") — see
			// model.Resource.SpotMarket.
			SpotMarket: strings.EqualFold(cfnString(props, params, "CapacityType"), "SPOT"),
		}
		setEKSNodeGroupOS(r, cfnString(props, params, "AmiType"), ltImage)
		r.AutoScaled = true
		if desired := cfnInt(scalingConfig, params, "DesiredSize"); desired > 0 {
			r.Count = desired
		} else if cfnIsExplicitZeroInt(scalingConfig, params, "DesiredSize") {
			// DesiredSize was explicitly declared as 0 (a deliberate
			// scale-to-zero node group) -- see the Terraform
			// aws_autoscaling_group case for why this must not fall back
			// to MaxSize/MinSize below.
			r.DesiredZero = true
		} else {
			r.AutoScalingMax = cfnInt(scalingConfig, params, "MaxSize")
			r.AutoScalingMin = cfnInt(scalingConfig, params, "MinSize")
		}
		// Round 28: same per-instance EBS volume children as the identical
		// Terraform aws_eks_node_group fix in parser.go -- see
		// ebsChildrenFromBlockDevices' doc comment.
		r.Children = append(r.Children, ebsChildrenFromBlockDevices(blockDevices, logicalID, "", r.Count, r.DesiredZero, r.AutoScalingMax, r.AutoScalingMin)...)
		return r
	// Same gap the Terraform parser had (see parser.go's equivalent block
	// for the full story): these resource types are documented as
	// supported (README's "Supported AWS resources") but weren't listed
	// here at all, so the "default: return nil" below dropped them from
	// the model entirely — not even priced at $0, just invisible, so a
	// template's own resource count didn't match the report's
	// total_resources. Confirmed with a real CloudFormation template
	// fixture: 3 declared resources, 1 counted, before this existed.
	// QueueName mirrors the Terraform aws_sqs_queue read
	// (pkg/parser/parser.go) — see model.Resource.SQSQueueName's doc
	// comment. FifoQueue mirrors that same case's fifo_queue read.
	case "AWS::SQS::Queue":
		queueType := "sqs"
		if cfnBool(props, params, "FifoQueue") {
			queueType = "sqs_fifo"
		}
		return &model.Resource{Type: queueType, Name: logicalID, SQSQueueName: cfnString(props, params, "QueueName")}
	// TopicName mirrors the Terraform aws_sns_topic read
	// (pkg/parser/parser.go) — see model.Resource.SNSTopicName's doc
	// comment. FifoTopic (confirmed against the real CFN schema
	// aws-sns-topic.json) mirrors that same case's fifo_topic read — round
	// 24's real, separate, cheaper FIFO SNS rate.
	case "AWS::SNS::Topic":
		topicType := "sns"
		if cfnBool(props, params, "FifoTopic") {
			topicType = "sns_fifo"
		}
		return &model.Resource{Type: topicType, Name: logicalID, SNSTopicName: cfnString(props, params, "TopicName")}
	// AWS::ApiGateway::RestApi (REST) and AWS::ApiGatewayV2::Api (HTTP)
	// mirror the Terraform read (pkg/parser/parser.go) — see
	// model.Resource.APIGatewayType/APIGatewayName's doc comment for why
	// they need to be told apart despite pricing identically.
	case "AWS::ApiGateway::RestApi":
		return &model.Resource{
			Type: "api_gateway", Name: logicalID,
			APIGatewayType: "REST", APIGatewayName: cfnString(props, params, "Name"),
		}
	case "AWS::ApiGatewayV2::Api":
		return &model.Resource{Type: "api_gateway", Name: logicalID, APIGatewayType: "HTTP"}
	// AWS::GuardDuty::Detector has no AccountId property at all (the
	// account is implicit to the stack's deploy target, not something a
	// static template declares) — GuardDutyAccountID stays unset for CFN
	// input, same class of format-specific gap as ASG mixed_instances_policy
	// needing --stack-name; --with-usage's real AnalyzedCount refinement
	// simply won't activate for CFN-declared detectors, falling back to
	// the existing heuristic rate.
	case "AWS::GuardDuty::Detector":
		return &model.Resource{Type: "guardduty", Name: logicalID}
	case "AWS::SecurityHub::Hub":
		return &model.Resource{Type: "securityhub", Name: logicalID}
	case "AWS::Config::ConfigurationRecorder":
		return &model.Resource{Type: "config", Name: logicalID}
	// KinesisStreamSourceConfiguration mirrors the Terraform
	// kinesis_source_configuration read (pkg/parser/parser.go) — see
	// model.Resource.KinesisFirehoseSourceType's doc comment. CFN has no
	// MSK-source property yet (only Terraform does), so only the KDS case
	// is checked here.
	case "AWS::KinesisFirehose::DeliveryStream":
		sourceType := ""
		if cfnNestedMap(props, "KinesisStreamSourceConfiguration") != nil {
			sourceType = "KDS"
		}
		return &model.Resource{
			Type:                      "kinesis_firehose",
			Name:                      logicalID,
			KinesisFirehoseSourceType: sourceType,
			KinesisFirehoseStreamName: cfnString(props, params, "DeliveryStreamName"),
		}
	// RetentionPeriodHours mirrors the Terraform retention_period read
	// (pkg/parser/parser.go) — confirmed present in the live CloudFormation
	// registry schema (schema.cloudformation.us-east-1.amazonaws.com/
	// aws-kinesis-stream.json, minimum 24) — previously left unread here,
	// so a real CloudFormation-declared stream with extended retention
	// (>24h) silently missed that real per-shard-hour surcharge outright.
	// See model.Resource.KinesisRetentionHours' doc comment.
	case "AWS::Kinesis::Stream":
		return &model.Resource{
			Type:                    "kinesis_stream",
			Name:                    logicalID,
			KinesisStreamShardCount: cfnInt(props, params, "ShardCount"),
			KinesisStreamMode:       cfnString(cfnNestedMap(props, "StreamModeDetails"), params, "StreamMode"),
			KinesisRetentionHours:   cfnInt(props, params, "RetentionPeriodHours"),
		}
	// AWS::Kinesis::StreamConsumer (Enhanced Fan-Out) mirrors Terraform's
	// aws_kinesis_stream_consumer (round 29) — confirmed as a real
	// CloudFormation resource type (schema.cloudformation.us-east-1.
	// amazonaws.com/aws-kinesis-streamconsumer.json), previously
	// unrecognized here entirely: the generic fallback's
	// normalizeCFNResourceType turns "Kinesis::StreamConsumer" into
	// "kinesis_streamconsumer" (no separating underscore), which never
	// matched pkg/cost.HourlyRate's "kinesis_stream_consumer" case, so this
	// resource silently priced $0 with no unpriced note at all — worse than
	// the honest "could not resolve owning stream" message below. Unlike
	// parser.go's kinesisConsumerShardCounts, KinesisConsumerShardCount is
	// NOT cross-referenced here: the schema's required StreamARN property
	// is a stream's Arn attribute, which (per AWS::Kinesis::Stream's own
	// Ref returning its Name, not its Arn) is only ever reachable via
	// Fn::GetAtt in a real template — and this file's loadCloudFormationBytes
	// doc comment already establishes Fn::GetAtt is left unresolved
	// project-wide, so this stays genuinely unresolvable rather than a
	// guess (see pkg/cost.HourlyRate's "kinesis_stream_consumer" case for
	// how KinesisConsumerShardCount<=0 surfaces as an explicit unpriced
	// note, not a silent $0).
	case "AWS::Kinesis::StreamConsumer":
		return &model.Resource{Type: "kinesis_stream_consumer", Name: logicalID}
	// ScalingParameters.DesiredInstanceType mirrors the Terraform
	// scaling_parameters.desired_instance_type read (pkg/parser/parser.go)
	// — see model.Resource.InstanceType's reuse there for why no dedicated
	// field exists.
	case "AWS::CloudSearch::Domain":
		return &model.Resource{
			Type:         "cloudsearch_domain",
			Name:         logicalID,
			InstanceType: cfnString(cfnNestedMap(props, "ScalingParameters"), params, "DesiredInstanceType"),
		}
	// AWS::Athena::CapacityReservation mirrors the Terraform
	// aws_athena_capacity_reservation read (pkg/parser/parser.go).
	case "AWS::Athena::CapacityReservation":
		return &model.Resource{
			Type:  "athena_capacity_reservation",
			Name:  logicalID,
			Count: cfnInt(props, params, "TargetDpus"),
		}
	// AWS::Lightsail::Container mirrors the Terraform
	// aws_lightsail_container_service read (pkg/parser/parser.go).
	case "AWS::Lightsail::Container":
		return &model.Resource{
			Type:         "lightsail_container_service",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "Power"),
			Count:        cfnInt(props, params, "Scale"),
		}
	case "AWS::AppStream::ImageBuilder":
		return &model.Resource{
			Type:         "appstream_image_builder",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "InstanceType"),
		}
	// AWS::ApiGateway::Stage mirrors the Terraform aws_api_gateway_stage
	// read (pkg/parser/parser.go) — see pkg/cost.PriceCatalog.HourlyRate's
	// "api_gateway_stage_cache" case for why an empty InstanceType (no
	// cache) prices at $0 rather than erroring.
	case "AWS::ApiGateway::Stage":
		cacheSize := ""
		if cfnBool(props, params, "CacheClusterEnabled") {
			cacheSize = cfnString(props, params, "CacheClusterSize")
		}
		return &model.Resource{
			Type:         "api_gateway_stage_cache",
			Name:         logicalID,
			InstanceType: cacheSize,
		}
	case "AWS::SecretsManager::Secret":
		return &model.Resource{Type: "secretsmanager", Name: logicalID}
	case "AWS::RDS::DBProxy":
		return &model.Resource{Type: "rds_proxy", Name: logicalID}
	// NodeType/NumberOfNodes mirror the Terraform aws_redshift_cluster read
	// (pkg/parser/parser.go) — see pkg/cost/prices.go's "redshift" case.
	case "AWS::Redshift::Cluster":
		return &model.Resource{
			Type:         "redshift",
			Name:         logicalID,
			InstanceType: cfnString(props, params, "NodeType"),
			Count:        cfnInt(props, params, "NumberOfNodes"),
		}
	case "AWS::EC2::TransitGatewayAttachment":
		return &model.Resource{Type: "transit_gateway", Name: logicalID}
	// AWS::EC2::TransitGatewayConnect/TransitGatewayPeeringAttachment mirror
	// the Terraform aws_ec2_transit_gateway_connect/
	// aws_ec2_transit_gateway_peering_attachment read (pkg/parser/parser.go)
	// — see that case's doc comment for why these are real, separate SKUs
	// from the VPC attachment above. Resource type names confirmed against
	// the live CloudFormation registry resource schemas. Previously
	// undispatched entirely, so a real CFN-declared TGW Connect/Peering
	// attachment fell through to the generic type normalizer and was
	// silently priced $0.
	case "AWS::EC2::TransitGatewayConnect":
		return &model.Resource{Type: "transit_gateway_connect", Name: logicalID}
	case "AWS::EC2::TransitGatewayPeeringAttachment":
		return &model.Resource{Type: "transit_gateway_peering", Name: logicalID}
	// AWS Cloud WAN attachments — mirror the Terraform aws_networkmanager_*
	// read (pkg/parser/parser.go) for the confirmed real bulk-API/schema
	// evidence; resource type names confirmed against
	// docs.aws.amazon.com/AWSCloudFormation/.../AWS_NetworkManager.html.
	case "AWS::NetworkManager::VpcAttachment":
		return &model.Resource{Type: "cloudwan_vpc_attachment", Name: logicalID}
	case "AWS::NetworkManager::ConnectAttachment":
		return &model.Resource{Type: "cloudwan_connect_attachment", Name: logicalID}
	case "AWS::NetworkManager::SiteToSiteVpnAttachment":
		return &model.Resource{Type: "cloudwan_s2s_vpn_attachment", Name: logicalID}
	case "AWS::NetworkManager::TransitGatewayPeering":
		return &model.Resource{Type: "cloudwan_tgw_peering", Name: logicalID}
	// AWS::NetworkManager::CoreNetwork — see parser.go's
	// aws_networkmanager_core_network case and
	// model.Resource.CloudWANCoreNetworkEdges' doc comment for the real
	// per-edge SKU this drives. Unlike Terraform's opaque policy_document
	// string, the real CFN schema types PolicyDocument as a native JSON
	// object (confirmed against schema.cloudformation.us-east-1.amazonaws.com/
	// aws-networkmanager-corenetwork.json), so its real
	// "core-network-configuration"/"edge-locations" keys (confirmed against
	// AWS's own core-network-policy JSON schema — note the hyphenated keys,
	// a different convention from Terraform's snake_case block names for the
	// same concept) are walkable directly, no string parsing needed. Edges
	// (the schema's own read-only, post-creation attribute) is checked first
	// in case this template reflects an already-deployed stack's resolved
	// properties.
	case "AWS::NetworkManager::CoreNetwork":
		edges := len(cfnMapList(props, params, "Edges"))
		if edges == 0 {
			policy := cfnNestedMap(props, "PolicyDocument", "core-network-configuration")
			edges = len(cfnMapList(policy, params, "edge-locations"))
		}
		return &model.Resource{Type: "cloudwan_core_network", Name: logicalID, CloudWANCoreNetworkEdges: edges}
	// VpcEndpointType/SubnetIds mirror the Terraform aws_vpc_endpoint read
	// (pkg/parser/parser.go) — see pkg/cost/prices.go's "vpc_endpoint"
	// remap for how these price (Gateway endpoints are genuinely free; the
	// other types each have their own real per-hour rate).
	case "AWS::EC2::VPCEndpoint":
		return &model.Resource{
			Type:            "vpc_endpoint",
			Name:            logicalID,
			VpcEndpointType: cfnString(props, params, "VpcEndpointType"),
			Count:           cfnStringListLen(props, params, "SubnetIds"),
		}
	// TunnelBandwidth mirrors aws_vpn_connection's tunnel_bandwidth
	// (pkg/parser/parser.go — see model.Resource.VPNTunnelBandwidth's doc
	// comment).
	case "AWS::EC2::VPNConnection":
		r := &model.Resource{
			Type:               "vpn_connection",
			Name:               logicalID,
			VPNTunnelBandwidth: cfnString(props, params, "TunnelBandwidth"),
		}
		// TransitGatewayId mirrors the Terraform aws_vpn_connection
		// transit_gateway_id read (pkg/parser/parser.go) — see that case's
		// doc comment. Presence alone is the signal, not a resolved string
		// value, same reasoning as DBClusterIdentifier above (a real
		// template almost always declares this as a Ref that only resolves
		// post-deploy).
		if _, hasTGW := props["TransitGatewayId"]; hasTGW {
			r.Children = append(r.Children, model.Resource{
				Type: "transit_gateway",
				Name: logicalID + "-tgw-attachment",
			})
		}
		return r
	case "AWS::EC2::VPNGateway":
		return &model.Resource{Type: "vpn_gateway", Name: logicalID}
	case "AWS::CloudTrail::Trail":
		return &model.Resource{Type: "cloudtrail", Name: logicalID}
	case "AWS::Route53::HostedZone":
		return &model.Resource{Type: "route53_zone", Name: logicalID}
	// HealthCheckConfig.{Type,MeasureLatency,RequestInterval} feed
	// route53HealthCheckOptionalFeatureCount's real per-feature surcharge
	// (Round 7 sweep) — see pkg/cost/prices.go's "route53_health_check"
	// case.
	case "AWS::Route53::HealthCheck":
		hcConfig := cfnNestedMap(props, "HealthCheckConfig")
		return &model.Resource{
			Type:                               "route53_health_check",
			Name:                               logicalID,
			Route53HealthCheckOptionalFeatures: route53HealthCheckOptionalFeatureCount(cfnString(hcConfig, params, "Type"), cfnBool(hcConfig, params, "MeasureLatency"), cfnInt(hcConfig, params, "RequestInterval")),
			Route53HealthCheckEndpoint:         route53HealthCheckEndpoint(cfnString(hcConfig, params, "Type"), cfnString(hcConfig, params, "FullyQualifiedDomainName"), cfnString(hcConfig, params, "IPAddress")),
		}
	// CertificateExport/CertificateAuthorityArn/DomainName/
	// SubjectAlternativeNames feed acmCertificateExportDomainCounts' real
	// per-domain export surcharge — see that function's and
	// pkg/cost.HourlyRate's "acm_certificate" case's doc comments.
	case "AWS::CertificateManager::Certificate":
		exportEnabled := strings.EqualFold(cfnString(props, params, "CertificateExport"), "ENABLED")
		wildcard, standard := acmCertificateExportDomainCounts(exportEnabled, cfnString(props, params, "CertificateAuthorityArn"), cfnString(props, params, "DomainName"), cfnStringList(props, params, "SubjectAlternativeNames"))
		return &model.Resource{
			Type:                          "acm_certificate",
			Name:                          logicalID,
			ACMCertificateWildcardDomains: wildcard,
			ACMCertificateStandardDomains: standard,
		}
	case "AWS::KMS::Key":
		return &model.Resource{Type: "kms_key", Name: logicalID}
	// fms_policy is a flat, real, confirmed-identical rate across every
	// protection type (Round 7 sweep) — see fmsPolicyMonthly's doc
	// comment.
	case "AWS::FMS::Policy":
		return &model.Resource{Type: "fms_policy", Name: logicalID}
	// Note: CloudFormation's real type name drops Terraform's "Config"
	// suffix (AWS::Route53RecoveryControl::Cluster, not
	// ...RecoveryControlConfig — confirmed live against AWS's own docs,
	// not assumed from the Terraform resource name). No capacity
	// attribute — a flat, real, confirmed per-cluster rate.
	case "AWS::Route53RecoveryControl::Cluster":
		return &model.Resource{Type: "route53recoverycontrolconfig_cluster", Name: logicalID}
	default:
		// Same generic fallback Terraform's convertTerraformResource already
		// has (see its normalizeTerraformResourceType): a resource type this
		// tool hasn't explicitly mapped yet still shows up in the tree,
		// correctly counted in total_resources and priced $0/"free" (not yet
		// priced, distinguishable from "intentionally free" only by that it
		// has no resourceHourly entry) — rather than vanishing from the
		// report entirely the way a bare "return nil" here used to (an
		// AWS::Batch::ComputeEnvironment or AWS::EC2::ClientVpnEndpoint, say,
		// simply wasn't in total_resources at all before this existed).
		// Non-"AWS::" types (a custom resource, a third-party provider) are
		// still dropped — this tool only has pricing data for AWS.
		if !strings.HasPrefix(res.Type, "AWS::") {
			return nil
		}
		generic := normalizeCFNResourceType(res.Type)
		if generic == "" {
			return nil
		}
		return &model.Resource{Type: generic, Name: logicalID}
	}
}

// normalizeCFNResourceType turns "AWS::Service::ResourceType" into a
// lowercase, underscore-joined generic type string ("service_resourcetype")
// — the CloudFormation equivalent of normalizeTerraformResourceType's
// "strip aws_ and lowercase". Deliberately simple (no camelCase word
// splitting): this is only reached for a type with no explicit mapping
// above, so the result is never expected to match a real catalog key — its
// only job is to keep the resource visible (in the tree, in
// total_resources) instead of disappearing.
func normalizeCFNResourceType(cfnType string) string {
	trimmed := strings.TrimPrefix(cfnType, "AWS::")
	if trimmed == "" {
		return ""
	}
	return strings.ToLower(strings.ReplaceAll(trimmed, "::", "_"))
}

// fsxExtrasCFN is fsxExtrasTF's CloudFormation counterpart — pulls
// DeploymentType / total throughput / user-provisioned SSD IOPS from one
// FSx *Configuration block (WindowsConfiguration / OpenZFSConfiguration /
// OntapConfiguration). See fsxExtrasTF's doc comment.
func fsxExtrasCFN(config, params map[string]interface{}) (deploymentType string, totalThroughput, provisionedIOPS int) {
	deploymentType = strings.ToUpper(strings.TrimSpace(cfnString(config, params, "DeploymentType")))
	totalThroughput = fsxTotalThroughput(
		cfnInt(config, params, "ThroughputCapacity"),
		cfnInt(config, params, "ThroughputCapacityPerHAPair"),
		cfnInt(config, params, "HAPairs"),
	)
	if blk := cfnNestedMap(config, "DiskIopsConfiguration"); blk != nil &&
		strings.EqualFold(cfnString(blk, params, "Mode"), "USER_PROVISIONED") {
		provisionedIOPS = cfnInt(blk, params, "Iops")
	}
	return
}

// fsxLustreExtrasCFN is fsxLustreExtrasTF's CloudFormation counterpart (see
// its doc comment) — top-level StorageType plus LustreConfiguration's
// PerUnitStorageThroughput/DriveCacheType, confirmed against the live
// CloudFormation registry docs (aws-properties-fsx-filesystem-
// lustreconfiguration.html): DriveCacheType is "Required... when
// StorageType is set to HDD" (Allowed values NONE | READ).
func fsxLustreExtrasCFN(props, lustreConfig, params map[string]interface{}) (storageType string, throughput int) {
	storageType = strings.ToLower(strings.TrimSpace(cfnString(props, params, "StorageType")))
	if storageType == "" {
		storageType = "ssd"
	}
	if storageType == "hdd" && strings.EqualFold(cfnString(lustreConfig, params, "DriveCacheType"), "READ") {
		storageType = "hdd_read"
	}
	throughput = cfnInt(lustreConfig, params, "PerUnitStorageThroughput")
	return
}

// isCFNIntrinsic reports whether m is a single intrinsic function call
// ({"Fn::If": ...}, {"Ref": ...}) rather than a literal property object.
// {"Ref": "AWS::NoValue"} removes the property, so it is not counted.
func isCFNIntrinsic(m map[string]interface{}) bool {
	if len(m) != 1 {
		return false
	}
	for k, v := range m {
		if k == "Ref" {
			return v != "AWS::NoValue"
		}
		return strings.HasPrefix(k, "Fn::")
	}
	return false
}

// cfnNestedMap walks a chain of nested object properties (e.g.
// AWS::EMR::Cluster's Instances.MasterInstanceGroup) and returns the
// innermost map, or nil if any step along the way is absent or not itself
// an object — same "just isn't there" semantics cfnString/cfnInt already
// have for a missing top-level property.
func cfnNestedMap(props map[string]interface{}, keys ...string) map[string]interface{} {
	cur := props
	for _, k := range keys {
		raw, ok := cur[k]
		if !ok {
			return nil
		}
		m, ok := raw.(map[string]interface{})
		if !ok {
			return nil
		}
		cur = m
	}
	return cur
}

// cfnMapList reads a repeated CloudFormation property list of objects (e.g.
// AWS::DynamoDB::Table's GlobalSecondaryIndexes, or ::GlobalTable's
// Replicas) — mirrors pkg/parser/parser.go's getBlockList for Terraform's
// equivalent repeated blocks.
func cfnMapList(props, params map[string]interface{}, key string) []map[string]interface{} {
	raw, ok := props[key]
	if !ok {
		return nil
	}
	list, ok := resolveCFNValue(raw, params).([]interface{})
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

// cfnDynamoGSICapacity sums AWS::DynamoDB::Table's GlobalSecondaryIndexes'
// own ProvisionedThroughput — the CloudFormation equivalent of Terraform's
// dynamoGSICapacity (pkg/parser/parser.go), same "sum across every GSI"
// reasoning documented on model.Resource.DynamoGSIRCU/DynamoGSIWCU.
func cfnDynamoGSICapacity(props, params map[string]interface{}) (rcu, wcu int) {
	for _, gsi := range cfnMapList(props, params, "GlobalSecondaryIndexes") {
		pt := cfnNestedMap(gsi, "ProvisionedThroughput")
		rcu += cfnInt(pt, params, "ReadCapacityUnits")
		wcu += cfnInt(pt, params, "WriteCapacityUnits")
	}
	return rcu, wcu
}

// medialiveOutputChildFromCFNVideoDescription is the CloudFormation
// equivalent of pkg/parser/parser.go's
// medialiveOutputChildFromVideoDescription — see that function's doc
// comment for why only H264Settings/H265Settings are handled.
func medialiveOutputChildFromCFNVideoDescription(vd, params map[string]interface{}, channelClass string) *model.Resource {
	codecSettings := cfnNestedMap(vd, "CodecSettings")
	name := cfnString(vd, params, "Name")
	width := cfnInt(vd, params, "Width")
	height := cfnInt(vd, params, "Height")

	if h264 := cfnNestedMap(codecSettings, "H264Settings"); h264 != nil {
		return &model.Resource{
			Type:                        "medialive_channel_output",
			Name:                        name,
			InstanceType:                "avc",
			MediaLiveChannelClass:       channelClass,
			MediaLiveOutputWidth:        width,
			MediaLiveOutputHeight:       height,
			MediaLiveOutputBitrateBps:   cfnInt(h264, params, "Bitrate"),
			MediaLiveOutputFramerate:    medialiveFramerateFromFraction(float64(cfnInt(h264, params, "FramerateNumerator")), float64(cfnInt(h264, params, "FramerateDenominator"))),
			MediaLiveOutputQualityLevel: cfnString(h264, params, "QualityLevel"),
		}
	}
	if h265 := cfnNestedMap(codecSettings, "H265Settings"); h265 != nil {
		return &model.Resource{
			Type:                      "medialive_channel_output",
			Name:                      name,
			InstanceType:              "hevc",
			MediaLiveChannelClass:     channelClass,
			MediaLiveOutputWidth:      width,
			MediaLiveOutputHeight:     height,
			MediaLiveOutputBitrateBps: cfnInt(h265, params, "Bitrate"),
			MediaLiveOutputFramerate:  medialiveFramerateFromFraction(float64(cfnInt(h265, params, "FramerateNumerator")), float64(cfnInt(h265, params, "FramerateDenominator"))),
		}
	}
	return nil
}

// cfnTags extracts a resource's Tags property into the same
// map[string]string shape getTags produces for Terraform input, so the
// policy engine's tag-based rules (see pkg/policy) work identically
// regardless of input format. CloudFormation represents tags as a
// "[{Key, Value}]" list (unlike Terraform's plain map), so this needs its
// own extraction rather than reusing getTags. A Value set via an
// unresolved intrinsic (anything but a literal string or a Ref this tool
// can resolve) reads as an empty string, same "unresolved reads as absent
// content" behavior cfnString already has for any other property.
func cfnTags(props, params map[string]interface{}) map[string]string {
	raw, ok := props["Tags"]
	if !ok {
		return nil
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	tags := make(map[string]string, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		key, _ := entry["Key"].(string)
		if key == "" {
			continue
		}
		value, _ := resolveCFNValue(entry["Value"], params).(string)
		tags[key] = value
	}
	if len(tags) == 0 {
		return nil
	}
	return tags
}

func cfnString(props, params map[string]interface{}, key string) string {
	raw, ok := props[key]
	if !ok {
		return ""
	}
	switch v := resolveCFNValue(raw, params).(type) {
	case string:
		return v
	case float64:
		// CloudFormation takes a number where it wants text, and a YAML
		// template rarely quotes a version (EngineVersion: 15.4).
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// cfnStringListFirst reads the first element of a list-shaped property
// (e.g. AWS::EKS::Nodegroup's InstanceTypes) — same "take the first
// element" behavior getString already has for Terraform's list attributes.
func cfnStringListFirst(props, params map[string]interface{}, key string) string {
	raw, ok := props[key]
	if !ok {
		return ""
	}
	list, ok := resolveCFNValue(raw, params).([]interface{})
	if !ok || len(list) == 0 {
		return ""
	}
	s, _ := list[0].(string)
	return s
}

// cfnStringListLen returns a string-list property's real element count
// (e.g. SubnetIds) — unlike cfnStringListFirst, this doesn't discard the
// rest of the list.
func cfnStringListLen(props, params map[string]interface{}, key string) int {
	raw, ok := props[key]
	if !ok {
		return 0
	}
	list, ok := resolveCFNValue(raw, params).([]interface{})
	if !ok {
		return 0
	}
	return len(list)
}

// cfnStringList returns every element of a string-list property (e.g.
// SubjectAlternativeNames) — unlike cfnStringListLen, keeps the actual
// values, not just the count.
func cfnStringList(props, params map[string]interface{}, key string) []string {
	raw, ok := props[key]
	if !ok {
		return nil
	}
	list, ok := resolveCFNValue(raw, params).([]interface{})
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

// cfnBackupRetentionDays is BackupRetentionPeriod, or AWS's default when
// it isn't declared (see awsDefaultBackupRetentionDays).
func cfnBackupRetentionDays(props, params map[string]interface{}) int {
	if v, ok := props["BackupRetentionPeriod"]; !ok || v == nil {
		return awsDefaultBackupRetentionDays
	}
	return cfnInt(props, params, "BackupRetentionPeriod")
}

func cfnInt(props, params map[string]interface{}, key string) int {
	raw, ok := props[key]
	if !ok {
		return 0
	}
	switch v := resolveCFNValue(raw, params).(type) {
	case float64:
		return int(v)
	case string:
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return 0
}

// cfnIsExplicitZeroInt reports whether key resolves to a numeric value equal
// to 0 -- the CloudFormation counterpart to parser.go's isExplicitZeroInt.
// hasKey alone is too loose for a scale-to-zero check: an unresolved
// intrinsic (a Ref to a parameter with no default, an Fn::If) leaves the
// value a map, and cfnInt turns that into 0 -- misreading "we can't tell the
// desired count" as a deliberate DesiredCapacity: 0 and pricing the whole
// group at $0. Requiring a real resolved number that equals 0 excludes that.
func cfnIsExplicitZeroInt(props, params map[string]interface{}, key string) bool {
	raw, ok := props[key]
	if !ok {
		return false
	}
	switch v := resolveCFNValue(raw, params).(type) {
	case float64:
		return v == 0
	case string:
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n == 0
		}
	}
	return false
}

// cfnFloat mirrors cfnInt but preserves a fractional value — needed for
// ScalingConfiguration.MinCapacity (Aurora Serverless v1's ACU floor is
// declared in whole-or-fractional units), the same reason
// pkg/parser/parser.go's getFloat exists alongside getInt for Terraform
// input.
func cfnFloat(props, params map[string]interface{}, key string) float64 {
	raw, ok := props[key]
	if !ok {
		return 0
	}
	switch v := resolveCFNValue(raw, params).(type) {
	case float64:
		return v
	case string:
		var f float64
		if _, err := fmt.Sscanf(v, "%g", &f); err == nil {
			return f
		}
	}
	return 0
}

func cfnBool(props, params map[string]interface{}, key string) bool {
	raw, ok := props[key]
	if !ok {
		return false
	}
	switch v := resolveCFNValue(raw, params).(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	}
	return false
}

// markCFNDeployTimeHandlers flags every Lambda that is the ServiceToken of a
// custom resource (Custom::* or AWS::CloudFormation::CustomResource): it
// runs only when CloudFormation creates, updates or deletes that resource
// (see model.Resource.DeployTimeOnly).
func markCFNDeployTimeHandlers(resources map[string]cfnResource, nodes map[string]*cfnNode) {
	for _, res := range resources {
		if !strings.HasPrefix(res.Type, "Custom::") && res.Type != "AWS::CloudFormation::CustomResource" {
			continue
		}
		id := cfnGetAttTarget(res.Properties["ServiceToken"])
		if n := nodes[id]; n != nil && n.resource.Type == "lambda_function" {
			n.resource.DeployTimeOnly = true
		}
	}
}

// markCFNCloudMapInstances sets each Cloud Map service's registered
// instance count from the ECS services that register into it
// (ServiceRegistries[].RegistryArn = Fn::GetAtt [service, Arn]): one
// instance per running task, the same task count the ECS service itself is
// priced with (DesiredCount; explicit 0 = none; absent = 1, the default
// ecs_service pricing already uses).
func markCFNCloudMapInstances(resources map[string]cfnResource, nodes map[string]*cfnNode) {
	for id, res := range resources {
		if res.Type != "AWS::ECS::Service" {
			continue
		}
		ecs := nodes[id]
		if ecs == nil {
			continue
		}
		tasks := 1
		switch {
		case ecs.resource.DesiredZero:
			tasks = 0
		case ecs.resource.Count > 0:
			tasks = ecs.resource.Count
		}
		registries, _ := res.Properties["ServiceRegistries"].([]interface{})
		for _, r := range registries {
			m, _ := r.(map[string]interface{})
			target := nodes[cfnGetAttTarget(m["RegistryArn"])]
			if target == nil || target.resource.Type != "servicediscovery_service" {
				continue
			}
			target.resource.CloudMapRegisteredInstances += tasks
			target.resource.CloudMapInstancesKnown = true
		}
	}
}

// cfnGetAttTarget returns the logical ID an {"Fn::GetAtt": [id, attr]} (or
// "id.attr") value points at, or "".
func cfnGetAttTarget(v interface{}) string {
	m, ok := v.(map[string]interface{})
	if !ok {
		return ""
	}
	switch g := m["Fn::GetAtt"].(type) {
	case []interface{}:
		if len(g) > 0 {
			if id, ok := g[0].(string); ok {
				return id
			}
		}
	case string:
		return strings.SplitN(g, ".", 2)[0]
	}
	return ""
}
