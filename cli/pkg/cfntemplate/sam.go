package cfntemplate

import (
	"crypto/sha1" // #nosec G505 -- the names AWS gives, not security
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

// This file does what the AWS::Serverless transform does when a template is
// deployed: it turns the SAM resources into the real ones, with the names
// and the properties AWS gives them. Checked against AWS's own translator
// (github.com/aws/serverless-application-model); sam_test.go has the cases.
//
// Two things are only close: the names that end in a hash of the code
// (versions, deployments, layers) go without it, and the documents nobody
// reads (an API's OpenAPI body, a permission's source) aren't written.

const samPrefix = "AWS::Serverless::"

// samGlobals gives every SAM resource the defaults of the Globals section.
// It goes before the functions are worked out: a function counts as one
// value there, so it replaces the other side instead of being merged.
func samGlobals(globals any, resources any) {
	sections, _ := globals.(map[string]any)
	all, _ := resources.(map[string]any)
	for _, r := range all {
		r, _ := r.(map[string]any)
		kind, _ := r["Type"].(string)
		section, isSAM := strings.CutPrefix(kind, samPrefix)
		defaults, ok := sections[section].(map[string]any)
		if !isSAM || !ok || r["IgnoreGlobals"] == "*" {
			continue
		}
		own, _ := r["Properties"].(map[string]any)
		ignored, _ := r["IgnoreGlobals"].([]any)
		merged := make(map[string]any, len(defaults)+len(own))
		for name, v := range defaults {
			if !slices.Contains(ignored, any(name)) {
				merged[name] = v
			}
		}
		for name, v := range own {
			if g, ok := merged[name]; ok && (section != "Function" || name != "Architectures") {
				v = mergeGlobal(g, v)
			}
			merged[name] = v
		}
		r["Properties"] = merged
	}
}

// mergeGlobal puts a resource's value over the global one: maps are joined
// key by key, lists one after the other, and any other value replaces it.
func mergeGlobal(global, own any) any {
	switch own := own.(type) {
	case []any:
		if g, ok := global.([]any); ok {
			return append(slices.Clone(g), own...)
		}
	case map[string]any:
		g, ok := global.(map[string]any)
		if !ok || isOneValue(g) || isOneValue(own) {
			return own
		}
		out := make(map[string]any, len(g)+len(own))
		for k, v := range g {
			out[k] = v
		}
		for k, v := range own {
			if was, ok := out[k]; ok {
				v = mergeGlobal(was, v)
			}
			out[k] = v
		}
		return out
	}
	return own
}

func isOneValue(m map[string]any) bool {
	name, _, ok := function(m)
	return ok || len(m) == 1 && name == "Condition"
}

const (
	implicitAPI     = "ServerlessRestApi"
	implicitHTTPAPI = "ServerlessHttpApi"
)

// sam replaces the SAM resources that become other resources, and changes
// the map it gets. Those of a type it doesn't know stay as they are.
// values has what a Ref to a parameter gives, and computedStages the APIs of
// computedStageNames. With policies, a switch whose value isn't known counts
// as on: a permission too many is better than a deploy that fails.
func sam(resources, globals, values map[string]any, computedStages map[string]bool, policies bool) map[string]any {
	s := &samExpander{in: resources, out: make(map[string]any, len(resources)), generated: map[string]any{}, values: values, computedStages: computedStages, policies: policies}
	s.implicitAPIs(globals)
	for _, id := range sortedKeys(s.in) {
		// Connectors can also be written inside the resource they start from.
		r, _ := s.in[id].(map[string]any)
		connectors, _ := r["Connectors"].(map[string]any)
		for name := range connectors {
			s.generate(id+name, samPrefix+"Connector", map[string]any{}, nil)
		}
		if !s.expand(id, s.in[id]) {
			s.out[id] = s.in[id]
		}
	}
	s.codeDeploy()
	// A name the template gives by itself wins over a generated one.
	for id, r := range s.generated {
		if _, taken := s.out[id]; !taken {
			s.out[id] = r
		}
	}
	return s.out
}

type samExpander struct {
	in, out, generated, values map[string]any
	computedStages             map[string]bool
	policies                   bool
	deployments                []samDeployment
}

// computedStageNames returns the APIs whose StageName is a function: AWS
// leaves it out of the stage's logical ID. It has to look before the
// functions are worked out.
func computedStageNames(resources any) map[string]bool {
	all, _ := resources.(map[string]any)
	out := map[string]bool{}
	for id, r := range all {
		if _, props := samType(r); props != nil {
			_, computed := props["StageName"].(map[string]any)
			out[id] = computed
		}
	}
	return out
}

// value is v, or the value of the parameter it refers to.
func (s *samExpander) value(v any) any {
	if m, ok := v.(map[string]any); ok && len(m) == 1 {
		if id, ok := m["Ref"].(string); ok && s.values[id] != nil {
			return s.values[id]
		}
	}
	return v
}

func (s *samExpander) isTrue(v any) bool {
	v = s.value(v)
	if m, ok := v.(map[string]any); ok && s.policies {
		_, _, computed := function(m)
		return computed
	}
	t, _ := text(v)
	return strings.EqualFold(t, "true")
}

// implicitAPIs adds the API that SAM makes for the functions' Api and
// HttpApi events that don't name one.
func (s *samExpander) implicitAPIs(globals map[string]any) {
	rest, http := false, false
	tags := map[string]map[string]any{implicitAPI: {}, implicitHTTPAPI: {}}
	for _, id := range sortedKeys(s.in) {
		kind, props := samType(s.in[id])
		if kind != "Function" && kind != "StateMachine" {
			continue
		}
		events, _ := props["Events"].(map[string]any)
		for _, name := range sortedKeys(events) {
			e, _ := events[name].(map[string]any)
			p, _ := e["Properties"].(map[string]any)
			api := ""
			switch {
			case e["Type"] == "Api" && len(p) > 0 && namesAPI(p, "RestApiId", implicitAPI):
				rest, api = true, implicitAPI
			case e["Type"] == "HttpApi" && namesAPI(p, "ApiId", implicitHTTPAPI):
				http, api = true, implicitHTTPAPI
			default:
				continue
			}
			if own, ok := props["Tags"].(map[string]any); ok && s.isTrue(props["PropagateTags"]) {
				for k, v := range own {
					tags[api][k] = v
				}
			}
		}
	}
	add := func(id, section string, props map[string]any) {
		if len(tags[id]) > 0 {
			props["Tags"], props["PropagateTags"] = tags[id], true
		}
		r := map[string]any{"Type": samPrefix + section, "Properties": props}
		samGlobals(globals, map[string]any{id: r})
		s.in[id] = r
	}
	if rest {
		add(implicitAPI, "Api", map[string]any{"StageName": "Prod"})
	}
	if http {
		add(implicitHTTPAPI, "HttpApi", map[string]any{})
	}
}

// namesAPI reports whether an event is for the implicit API: it names none,
// or that one.
func namesAPI(event map[string]any, property, implicit string) bool {
	api, ok := event[property]
	if ref, isMap := api.(map[string]any); isMap {
		api = ref["Ref"]
	}
	return !ok || api == implicit
}

func samType(r any) (kind string, props map[string]any) {
	m, _ := r.(map[string]any)
	t, _ := m["Type"].(string)
	kind, isSAM := strings.CutPrefix(t, samPrefix)
	if !isSAM {
		return "", nil
	}
	props, _ = m["Properties"].(map[string]any)
	return kind, props
}

// functionProperties are the ones an AWS::Lambda::Function takes with the
// same name and value.
var functionProperties = []string{
	"AcceleratorConfig", "Architectures", "CodeSigningConfigArn", "Description", "DurableConfig",
	"Environment", "EphemeralStorage", "FileSystemConfigs", "FunctionName", "FunctionScalingConfig",
	"Handler", "ImageConfig", "KmsKeyArn", "Layers", "LoggingConfig", "MemorySize", "PackageType",
	"PublishToLatestPublished", "RecursiveLoop", "ReservedConcurrentExecutions", "Role", "Runtime",
	"RuntimeConfig", "RuntimeManagementConfig", "SnapStart", "TenancyConfig", "Timeout", "VpcConfig",
}

func (s *samExpander) expand(id string, r any) bool {
	kind, props := samType(r)
	tags, _ := props["Tags"].(map[string]any)
	var shared map[string]any // the tags the generated resources get too
	if s.isTrue(props["PropagateTags"]) {
		shared = tags
	}
	switch kind {
	case "Function":
		s.function(id, props, tags, shared)
	case "StateMachine":
		s.stateMachine(id, props, tags, shared)
	case "SimpleTable":
		p := pick(props, "PointInTimeRecoverySpecification", "ProvisionedThroughput", "SSESpecification", "TableName")
		if p["ProvisionedThroughput"] == nil {
			p["BillingMode"] = "PAY_PER_REQUEST"
		}
		name, kind := any("id"), any("S")
		if key, ok := props["PrimaryKey"].(map[string]any); ok {
			name, kind = key["Name"], key["Type"]
			if long, ok := s.value(kind).(string); ok && long != "" {
				kind = long[:1] // String, Number or Binary
			}
		}
		p["AttributeDefinitions"] = []any{map[string]any{"AttributeName": name, "AttributeType": kind}}
		p["KeySchema"] = []any{map[string]any{"AttributeName": name, "KeyType": "HASH"}}
		s.replace(id, "AWS::DynamoDB::Table", p, tagList(tags))
	case "LayerVersion":
		// AWS adds a hash to its name, which changes with every version.
		p := pick(props, "CompatibleArchitectures", "CompatibleRuntimes", "Description", "LayerName", "LicenseInfo")
		p["Content"] = artifact(props["ContentUri"], "S3Bucket", "S3Key", "S3ObjectVersion")
		if p["LayerName"] == nil {
			p["LayerName"] = id
		}
		s.replace(id, "AWS::Lambda::LayerVersion", p, nil)
	case "Api":
		api := pick(props, "ApiKeySourceType", "Description", "DisableExecuteApiEndpoint", "EndpointAccessMode", "FailOnWarnings",
			"MinimumCompressionSize", "Mode", "Name", "Policy", "SecurityPolicy")
		apiBody(api, props, "swagger")
		s.replace(id, "AWS::ApiGateway::RestApi", api, tagList(shared))
		s.generate(id+"Deployment", "AWS::ApiGateway::Deployment", map[string]any{"RestApiId": ref(id)}, nil)
		stage := pick(props, "AccessLogSetting", "CacheClusterEnabled", "CacheClusterSize", "CanarySetting",
			"MethodSettings", "StageName", "TracingEnabled", "Variables")
		stage["RestApiId"], stage["DeploymentId"] = ref(id), ref(id+"Deployment")
		stageID := id + s.stageID(id, props["StageName"])
		s.generate(stageID, "AWS::ApiGateway::Stage", stage, tagList(tags))
		s.domain(id, props, false, tagList(shared))
		s.authorizers(id, props, false)
		s.usagePlan(id, stageID, props, tagList(shared))
	case "HttpApi":
		// The rest of what the API has goes in its OpenAPI document, the
		// tags too; they are here because the API does get them.
		api := pick(props, "FailOnWarnings")
		if len(tags) > 0 {
			api["Tags"] = tags
		}
		apiBody(api, props, "openapi")
		s.replace(id, "AWS::ApiGatewayV2::Api", api, nil)
		stage := pick(props, "AccessLogSettings", "DefaultRouteSettings", "RouteSettings", "StageName", "StageVariables")
		if stage["StageName"] == nil {
			stage["StageName"] = "$default"
		}
		stage["ApiId"] = ref(id)
		stage["AutoDeploy"] = true
		if props["DefinitionUri"] == nil {
			stage["Tags"] = httpTags(tags)
		}
		s.generate(id+s.stageID(id, stage["StageName"]), "AWS::ApiGatewayV2::Stage", stage, nil)
		s.domain(id, props, true, tagList(httpTags(tags)))
		s.authorizers(id, props, true)
	default:
		return false
	}
	return true
}

// stageID is the end of a stage's logical ID.
func (s *samExpander) stageID(api string, stage any) string {
	name, _ := stage.(string)
	switch {
	case name == "" || s.computedStages[api]:
		return "Stage"
	case name == "$default":
		return "ApiGatewayDefaultStage"
	case isAlphanumeric(name):
		return name + "Stage"
	}
	return "Stage" + samHash(name)
}

func isAlphanumeric(s string) bool {
	return strings.IndexFunc(s, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsNumber(c) }) < 0
}

// samHash is the end SAM gives a logical ID that depends on v: the start of
// the SHA-1 of the text, or of the JSON of anything else.
func samHash(v any) string {
	s, ok := v.(string)
	if !ok {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if v == nil || enc.Encode(v) != nil {
			return ""
		}
		s = strings.TrimSpace(b.String())
	}
	sum := sha1.Sum([]byte(s)) // #nosec G401 -- see the import
	return hex.EncodeToString(sum[:])[:10]
}

// eventInvoke adds a function's settings for asynchronous invocations, with
// the queue or topic SAM makes for their result when the template doesn't
// say where it goes.
func (s *samExpander) eventInvoke(id string, qualifier any, props map[string]any, role *samRole, tags []any) {
	config, ok := props["EventInvokeConfig"].(map[string]any)
	if !ok {
		return
	}
	out := pick(config, "MaximumEventAgeInSeconds", "MaximumRetryAttempts")
	out["FunctionName"], out["Qualifier"] = ref(id), qualifier
	asked, _ := config["DestinationConfig"].(map[string]any)
	destinations := map[string]any{}
	for _, event := range []string{"OnSuccess", "OnFailure"} {
		d, _ := asked[event].(map[string]any)
		if d == nil {
			continue
		}
		name, to := id+"EventInvokeConfig"+event, d["Destination"]
		if missing(to) {
			made := ""
			switch d["Type"] {
			case "SQS":
				made, to = name+"Queue", getAtt(name+"Queue")
				s.generate(made, "AWS::SQS::Queue", map[string]any{}, tags)
			case "SNS":
				made, to = name+"Topic", ref(name+"Topic")
				s.generate(made, "AWS::SNS::Topic", map[string]any{}, tags)
			}
			to = fill(d["Destination"], to)
		}
		role.send(name, d["Type"], to)
		destinations[event] = map[string]any{"Destination": to}
	}
	out["DestinationConfig"] = destinations
	s.generate(id+"EventInvokeConfig", "AWS::Lambda::EventInvokeConfig", out, nil)
}

// missing reports whether a destination isn't there, or isn't in one side of
// an Fn::If: SAM makes the queue then too, under that condition.
func missing(destination any) bool {
	if destination == nil {
		return true
	}
	m, _ := destination.(map[string]any)
	sides, _ := m["Fn::If"].([]any)
	return len(sides) == 3 && isNoValue(sides[1]) != isNoValue(sides[2])
}

// fill puts v where was, or a side of its Fn::If, isn't there.
func fill(was, v any) any {
	m, _ := was.(map[string]any)
	sides, _ := m["Fn::If"].([]any)
	if len(sides) != 3 {
		return v
	}
	sides = slices.Clone(sides)
	for i := 1; i < 3; i++ {
		if isNoValue(sides[i]) {
			sides[i] = v
		}
	}
	return map[string]any{"Fn::If": sides}
}

func (s *samExpander) replace(id, kind string, props map[string]any, tags []any) {
	if len(tags) > 0 {
		props["Tags"] = tags
	}
	for name, v := range s.properties(id) {
		if IsUnreadKey(name) {
			props[name] = v // it could be any of them
		}
	}
	r := map[string]any{"Type": kind, "Properties": props}
	if was, _ := s.in[id].(map[string]any); was["DependsOn"] != nil {
		r["DependsOn"] = was["DependsOn"]
	}
	s.out[id] = r
}

func (s *samExpander) generate(id, kind string, props map[string]any, tags []any) {
	if len(tags) > 0 {
		props["Tags"] = tags
	}
	s.generated[id] = map[string]any{"Type": kind, "Properties": props}
}

func pick(props map[string]any, names ...string) map[string]any {
	out := make(map[string]any, len(names))
	for _, name := range names {
		if v := props[name]; v != nil {
			out[name] = v
		}
	}
	return out
}

func rename(out, props map[string]any, from, to string) {
	if v := props[from]; v != nil {
		out[to] = v
	}
}

// samTags is a resource's tags with the one SAM adds, which the tags of
// PropagateTags replace.
func samTags(service string, tags, shared map[string]any) []any {
	if len(shared) > 0 {
		return tagList(shared)
	}
	return append([]any{map[string]any{"Key": service + ":createdBy", "Value": "SAM"}}, tagList(tags)...)
}

func tagList(tags map[string]any) []any {
	out := make([]any, 0, len(tags))
	for _, k := range sortedKeys(tags) {
		v := tags[k]
		if v == nil {
			v = ""
		}
		out = append(out, map[string]any{"Key": k, "Value": v})
	}
	return out
}
