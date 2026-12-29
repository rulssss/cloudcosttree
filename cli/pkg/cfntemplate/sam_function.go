package cfntemplate

import "strings"

// function replaces an AWS::Serverless::Function.
func (s *samExpander) function(id string, props, tags, shared map[string]any) {
	p := pick(props, functionProperties...)
	p["Code"] = functionCode(props)
	role := &samRole{managed: []any{awsManagedFor + "AWSLambdaBasicExecutionRole"}}
	if props["DurableConfig"] != nil {
		role.managed = []any{awsManagedFor + "AWSLambdaBasicDurableExecutionRolePolicy"}
	}
	if mode := s.value(props["Tracing"]); mode != nil && mode != "Disabled" {
		p["TracingConfig"] = map[string]any{"Mode": mode}
		role.attach(awsManaged + "AWSXrayWriteOnlyAccess")
	}
	if props["VpcConfig"] != nil {
		role.attach(awsManagedFor + "AWSLambdaVPCAccessExecutionRole")
	}
	role.policies(id+"Role", props["Policies"])
	if dlq, ok := props["DeadLetterQueue"].(map[string]any); ok {
		p["DeadLetterConfig"] = pick(dlq, "TargetArn")
		role.send(id, dlq["Type"], dlq["TargetArn"])
	}

	to := samTarget{id: id, ref: ref(id), arn: getAtt(id)}
	qualifier := any("$LATEST")
	if alias := s.value(props["AutoPublishAlias"]); alias != nil && alias != "" {
		// AWS adds a hash to the version's name, which changes with the code.
		s.generate(id+"Version", "AWS::Lambda::Version", map[string]any{"FunctionName": ref(id)}, nil)
		name, _ := text(alias)
		aliasID := id + "Alias" + strings.NewReplacer("-", "D", "_", "U").Replace(name)
		a := pick(props, "ProvisionedConcurrencyConfig")
		a["Name"], a["FunctionName"] = alias, ref(id)
		a["FunctionVersion"] = map[string]any{"Fn::GetAtt": []any{id + "Version", "Version"}}
		s.generate(aliasID, "AWS::Lambda::Alias", a, nil)
		to.ref, to.arn, qualifier = ref(aliasID), ref(aliasID), alias
		s.deployment(id, aliasID, props["DeploymentPreference"], shared)
	}
	if url, ok := props["FunctionUrlConfig"].(map[string]any); ok {
		u := pick(url, "AuthType", "Cors", "InvokeMode")
		u["TargetFunctionArn"] = to.ref
		s.generate(id+"Url", "AWS::Lambda::Url", u, nil)
		if auth, computed := url["AuthType"].(map[string]any); url["AuthType"] == "NONE" || computed && s.isTrue(auth) {
			s.permission(id+"UrlPublicPermissions", to, "*")
			s.permission(id+"URLInvokeAllowPublicAccess", to, "*")
		}
	}
	s.eventInvoke(id, qualifier, props, role, tagList(shared))
	s.events(to, props, role, tagList(shared))
	own := samTags("lambda", tags, shared)
	p["Role"] = s.give(id, props["Role"], "lambda", role, props, own)
	s.replace(id, "AWS::Lambda::Function", p, own)
}

// functionCode is a function's Code. What is a local folder, or an image
// that SAM builds, goes to a bucket or a repository only the deploy knows.
func functionCode(props map[string]any) map[string]any {
	switch {
	case props["InlineCode"] != nil:
		return map[string]any{"ZipFile": props["InlineCode"]}
	case props["ImageUri"] != nil:
		return map[string]any{"ImageUri": props["ImageUri"]}
	case props["PackageType"] == "Image":
		return map[string]any{"ImageUri": uploaded}
	}
	return artifact(props["CodeUri"], "S3Bucket", "S3Key", "S3ObjectVersion")
}

// uploaded stands for where `sam deploy` leaves a local file.
var uploaded = map[string]any{"Ref": "AWS::Serverless::Artifact"}

// artifact turns a file's URI into where it is in S3, under the names the
// resource gives the bucket, the key and the version.
func artifact(uri any, bucket, key, version string) map[string]any {
	if at, ok := uri.(map[string]any); ok && at["Bucket"] != nil {
		out := map[string]any{}
		rename(out, at, "Bucket", bucket)
		rename(out, at, "Key", key)
		rename(out, at, "Version", version)
		return out
	}
	if s, ok := uri.(string); ok {
		if path, ok := strings.CutPrefix(s, "s3://"); ok {
			path, query, _ := strings.Cut(path, "?")
			name, file, _ := strings.Cut(path, "/")
			out := map[string]any{bucket: name, key: file}
			if v, ok := strings.CutPrefix(query, "versionId="); ok {
				out[version] = v
			}
			return out
		}
	}
	return map[string]any{bucket: uploaded}
}

// apiBody gives an API its OpenAPI document. SAM writes one with the routes
// of the events when the template has none.
func apiBody(api, props map[string]any, format string) {
	switch {
	case props["DefinitionBody"] != nil:
		api["Body"] = props["DefinitionBody"]
	case props["DefinitionUri"] != nil:
		api["BodyS3Location"] = artifact(props["DefinitionUri"], "Bucket", "Key", "Version")
	default:
		api["Body"] = map[string]any{format: "written by SAM"}
	}
}

// stateMachine replaces an AWS::Serverless::StateMachine.
func (s *samExpander) stateMachine(id string, props, tags, shared map[string]any) {
	p := pick(props, "DefinitionSubstitutions")
	rename(p, props, "Name", "StateMachineName")
	rename(p, props, "Type", "StateMachineType")
	rename(p, props, "Logging", "LoggingConfiguration")
	rename(p, props, "Tracing", "TracingConfiguration")
	if props["Definition"] != nil {
		p["Definition"] = props["Definition"]
	} else {
		p["DefinitionS3Location"] = artifact(props["DefinitionUri"], "Bucket", "Key", "Version")
	}
	role := &samRole{}
	role.policies(id+"Role", props["Policies"])
	if tracing, ok := props["Tracing"].(map[string]any); ok && s.isTrue(tracing["Enabled"]) {
		role.attach(awsManaged + "AWSXrayWriteOnlyAccess")
	}
	own := samTags("stateMachine", tags, shared)
	p["RoleArn"] = props["Role"]
	if props["Role"] == nil {
		p["RoleArn"] = s.give(id, nil, "states", role, props, own)
	}
	s.replace(id, "AWS::StepFunctions::StateMachine", p, own)

	to := samTarget{id: id, ref: ref(id), arn: ref(id), isMachine: true}
	if alias := s.value(props["AutoPublishAlias"]); alias != nil && alias != "" {
		s.generate(id+"Version", "AWS::StepFunctions::StateMachineVersion", map[string]any{"StateMachineArn": ref(id)}, nil)
		name, _ := text(alias)
		preference := map[string]any{"Type": "ALL_AT_ONCE"}
		if own, ok := props["DeploymentPreference"].(map[string]any); ok {
			preference = pick(own, sortedKeys(own)...)
		}
		preference["StateMachineVersionArn"] = ref(id + "Version")
		s.generate(id+"Alias"+name, "AWS::StepFunctions::StateMachineAlias", map[string]any{"Name": alias, "DeploymentPreference": preference}, nil)
		if s.isTrue(props["UseAliasAsEventTarget"]) {
			to.arn = ref(id + "Alias" + name)
		}
	}
	s.events(to, props, role, tagList(shared))
}

// samDeployment is a function whose new versions CodeDeploy rolls out.
type samDeployment struct {
	id         string
	preference map[string]any
	tags       map[string]any
}

func (s *samExpander) deployment(id, alias string, preference any, tags map[string]any) {
	p, ok := preference.(map[string]any)
	if !ok || p["Enabled"] != nil && !s.isTrue(p["Enabled"]) {
		return
	}
	s.deployments = append(s.deployments, samDeployment{id, p, tags})
	a := s.generated[alias].(map[string]any)
	a["UpdatePolicy"] = map[string]any{"CodeDeployLambdaAliasUpdate": map[string]any{
		"ApplicationName": ref(deployApplication), "DeploymentGroupName": ref(id + "DeploymentGroup"),
	}}
}

const (
	deployApplication = "ServerlessDeploymentApplication"
	deployRole        = "CodeDeployServiceRole"
)

// codeDeploy adds the application and the groups of the deployments, and
// the role of those that have none.
func (s *samExpander) codeDeploy() {
	if len(s.deployments) == 0 {
		return
	}
	needsRole := false
	all := map[string]any{}
	for _, d := range s.deployments {
		group := pick(d.preference, "TriggerConfigurations")
		group["ApplicationName"] = ref(deployApplication)
		group["DeploymentConfigName"] = d.preference["Type"]
		group["ServiceRoleArn"] = d.preference["Role"]
		if d.preference["Role"] == nil {
			needsRole = true
			group["ServiceRoleArn"] = getAtt(deployRole)
		}
		if alarms, ok := d.preference["Alarms"].([]any); ok && len(alarms) > 0 {
			names := make([]any, len(alarms))
			for i, a := range alarms {
				names[i] = map[string]any{"Name": a}
			}
			group["AlarmConfiguration"] = map[string]any{"Enabled": true, "Alarms": names}
		}
		for k, v := range d.tags {
			all[k] = v
		}
		s.generate(d.id+"DeploymentGroup", "AWS::CodeDeploy::DeploymentGroup", group, tagList(d.tags))
	}
	s.generate(deployApplication, "AWS::CodeDeploy::Application", map[string]any{"ComputePlatform": "Lambda"}, tagList(all))
	if needsRole {
		s.generateRole(deployRole, "codedeploy", &samRole{managed: []any{awsManagedFor + "AWSCodeDeployRoleForLambda"}}, map[string]any{}, tagList(all))
	}
}

func httpTags(tags map[string]any) map[string]any {
	out := map[string]any{"httpapi:createdBy": "SAM"}
	for k, v := range tags {
		out[k] = v
	}
	return out
}
