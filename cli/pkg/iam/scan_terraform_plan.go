package iam

import (
	"encoding/json"
	"os"

	"regexp"

	tfjson "github.com/hashicorp/terraform-json"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// ScanTerraformPlan reads a `terraform show -json <planfile>` output file
// and returns one ResourceInstance per planned resource change, using the
// plan's real per-resource create/update/delete signal — more precise than
// ScanTerraformHCL's blanket ActionAll, same as iamatic's own ParsePlan
// (see mappings.go's package doc for provenance) this was ported from. When
// both a directory and a plan are available, the caller merges with the
// plan's entries taking precedence for the same resource address, exactly
// like iamatic's own `analyze --plan` precedence.
//
// A plan's `change.after` (or `change.before`, for a delete) carries the
// declared attribute values — often an already-resolved `arn` — which land
// in ResourceInstance.Attrs for arn.go to scope against.
func ScanTerraformPlan(planPath string) (ScanResult, error) {
	data, err := os.ReadFile(planPath)
	if err != nil {
		return ScanResult{}, i18n.Errorf("reading terraform plan: %w", err)
	}

	var plan tfjson.Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		return ScanResult{}, i18n.Errorf("parsing terraform plan JSON: %w", err)
	}

	byAddr := make(map[string]int) // address -> index into out.Instances
	var out ScanResult
	defaultTags := setsDefaultTags(plan.Config)

	for _, rc := range plan.ResourceChanges {
		if rc.Change == nil {
			continue
		}
		action, ok := resolveTerraformPlanAction(rc.Change.Actions)
		if !ok {
			continue // no-op / read-only
		}

		if idx, seen := byAddr[rc.Address]; seen {
			out.Instances[idx].Action = mergeTerraformPlanActions(out.Instances[idx].Action, action)
			out.Instances[idx].Changed, out.Instances[idx].Planned, out.Instances[idx].Prior = nil, nil, nil
			continue
		}

		attrs := planChangeAttrs(rc.Change.After)
		if len(attrs) == 0 {
			attrs = planChangeAttrs(rc.Change.Before)
		}
		code := configuredResource(plan.Config, rc)
		unknown := unknownFromCode(rc.Change.AfterUnknown, code, defaultTags)
		if action == ActionUpdate {
			attrs = withRemovedRoles(attrs, rc.Change.Before, unknown)
		}
		if before, _ := rc.Change.Before.(map[string]interface{}); rc.Change.Actions.Replace() && before["role_arn"] != nil &&
			(rc.Type == "aws_rds_cluster_role_association" || rc.Type == "aws_db_instance_role_association") {
			// Replacing one removes the old role, which AWS checks too.
			if attrs == nil {
				attrs = map[string]string{}
			}
			putRoles(attrs, []interface{}{before["role_arn"]})
		}
		declared := declaredKeys(rc.Change.After, rc.Change.Before)
		addUnknownKeys(declared, unknown)
		planned := declaredKeys(rc.Change.After)
		addUnknownKeys(planned, unknown)
		var changed map[string]bool
		switch {
		case action == ActionUpdate:
			changed = changedKeys(rc.Change.Before, rc.Change.After, unknown)
		case rc.Change.Actions.Replace():
			changed = map[string]bool{}
		}
		byAddr[rc.Address] = len(out.Instances)
		out.Instances = append(out.Instances, ResourceInstance{
			Type:     rc.Type,
			Name:     rc.Name,
			Action:   action,
			Attrs:    attrs,
			Declared: declared,
			Changed:  changed,
			Planned:  planned,
			Prior:    declaredKeys(rc.Change.Before),

			Roles:      plannedRoles(rc, code),
			PriorRoles: roleFinder{filledIn: true}.find(roleArguments[rc.Type], rc.Change.Before, nil),

			Addresses: nonEmpty(rc.Address, rc.PreviousAddress),
		})
	}

	if plan.Config != nil {
		collectPlanDataSources(plan.Config.RootModule, &out)
	}

	return out, nil
}

// plannedRoles returns the roles a planned resource will have.
func plannedRoles(rc *tfjson.ResourceChange, code *tfjson.ConfigResource) []string {
	f := roleFinder{}
	if code != nil {
		f.config = map[string]*tfjson.Expression{}
		if code.Expressions != nil {
			f.config = code.Expressions
		}
	}
	return f.find(roleArguments[rc.Type], rc.Change.After, rc.Change.AfterUnknown)
}

// providerFilled are optional attributes the provider fills in when the code
// leaves them out: a plan marks them unknown either way. Only plain
// attributes: a plan's configuration leaves dynamic blocks out, so a block
// missing from it proves nothing.
var providerFilled = map[string]bool{
	"iaminstanceprofile": true, "monitoring": true, "instanceinitiatedshutdownbehavior": true,
	"snapshotidentifier": true, "cacertidentifier": true, "multitenant": true, "applyimmediately": true,
	"optiongroupname": true, "parametergroupname": true, "dbparametergroupname": true, "dbsubnetgroupname": true,
	"dbclusterparametergroupname": true, "neptuneparametergroupname": true, "neptuneclusterparametergroupname": true,
	"neptunesubnetgroupname": true, "monitoringrolearn": true, "iamroles": true,
}

// providerFilledIn is providerFilled for names that are safe to read that way
// on one type only: a plan marks them unknown on every new resource, and
// createFollowUps would give it actions it doesn't need. The blocks of
// aws_s3_bucket and aws_iam_role are deprecated and here on purpose: a
// dynamic one whose for_each is unknown until apply isn't seen.
var providerFilledIn = map[string]map[string]bool{
	"aws_cloudsearch_domain":                   {"multiaz": true},
	"aws_cloudwatch_contributor_insight_rule":  {"rulestate": true},
	"aws_dataexchange_revision_assets":         {"finalized": true},
	"aws_directory_service_directory":          {"alias": true, "desirednumberofdomaincontrollers": true},
	"aws_directory_service_region":             {"desirednumberofdomaincontrollers": true},
	"aws_ebs_snapshot":                         {"storagetier": true},
	"aws_ebs_snapshot_copy":                    {"storagetier": true},
	"aws_ebs_snapshot_import":                  {"storagetier": true},
	"aws_ec2_transit_gateway":                  {"encryptionsupport": true},
	"aws_ec2_transit_gateway_vpc_attachment":   {"transitgatewaydefaultroutetableassociation": true, "transitgatewaydefaultroutetablepropagation": true},
	"aws_eip":                                  {"instance": true, "networkinterface": true},
	"aws_elasticache_global_replication_group": {"automaticfailoverenabled": true, "cachenodetype": true, "engine": true, "engineversion": true, "numnodegroups": true},
	"aws_elb":                             {"availabilityzones": true, "instances": true},
	"aws_iam_role":                        {"inlinepolicy": true, "managedpolicyarns": true},
	"aws_iam_user_ssh_key":                {"status": true},
	"aws_iot_certificate":                 {"certificatepem": true},
	"aws_kms_external_key":                {"enabled": true},
	"aws_lb":                              {"enforcesecuritygroupinboundrulesonprivatelinktraffic": true},
	"aws_lb_listener":                     {"routinghttprequestxamznmtlsclientcertheadername": true, "routinghttprequestxamznmtlsclientcertissuerheadername": true, "routinghttprequestxamznmtlsclientcertleafheadername": true, "routinghttprequestxamznmtlsclientcertserialnumberheadername": true, "routinghttprequestxamznmtlsclientcertsubjectheadername": true, "routinghttprequestxamznmtlsclientcertvalidityheadername": true, "routinghttprequestxamzntlsciphersuiteheadername": true, "routinghttprequestxamzntlsversionheadername": true, "routinghttpresponseaccesscontrolallowcredentialsheadervalue": true, "routinghttpresponseaccesscontrolallowheadersheadervalue": true, "routinghttpresponseaccesscontrolallowmethodsheadervalue": true, "routinghttpresponseaccesscontrolalloworiginheadervalue": true, "routinghttpresponseaccesscontrolexposeheadersheadervalue": true, "routinghttpresponseaccesscontrolmaxageheadervalue": true, "routinghttpresponsecontentsecuritypolicyheadervalue": true, "routinghttpresponseserverenabled": true, "routinghttpresponsestricttransportsecurityheadervalue": true, "routinghttpresponsexcontenttypeoptionsheadervalue": true, "routinghttpresponsexframeoptionsheadervalue": true, "tcpidletimeoutseconds": true},
	"aws_network_interface":               {"privateips": true},
	"aws_organizations_account":           {"parentid": true},
	"aws_pinpointsmsvoicev2_phone_number": {"selfmanagedoptoutsenabled": true, "twowaychannelarn": true, "twowaychannelenabled": true, "twowaychannelrole": true},
	"aws_pinpointsmsvoicev2_pool":         {"optoutlistname": true, "selfmanagedoptoutsenabled": true, "sharedroutesenabled": true, "twowayenabled": true},
	"aws_resourceexplorer2_view":          {"defaultview": true},
	"aws_route53_zone":                    {"enableacceleratedrecovery": true},
	"aws_route_table":                     {"propagatingvgws": true},
	"aws_s3_bucket":                       {"accelerationstatus": true, "corsrule": true, "grant": true, "lifecyclerule": true, "logging": true, "objectlockconfiguration": true, "policy": true, "replicationconfiguration": true, "requestpayer": true, "serversideencryptionconfiguration": true, "versioning": true, "website": true},
	"aws_s3tables_table":                  {"maintenanceconfiguration": true},
	"aws_s3tables_table_bucket":           {"maintenanceconfiguration": true},
	"aws_secretsmanager_secret_rotation":  {"rotationenabled": true},
	"aws_storagegateway_gateway":          {"smbsecuritystrategy": true},
	"aws_vpc_endpoint_service":            {"allowedprincipals": true},
	"aws_vpn_gateway":                     {"vpcid": true},
}

// setsDefaultTags reports whether a provider block has default_tags.
func setsDefaultTags(cfg *tfjson.Config) bool {
	if cfg == nil {
		return false
	}
	for _, p := range cfg.ProviderConfigs {
		if p != nil && p.Expressions["default_tags"] != nil {
			return true
		}
	}
	return false
}

// withRemovedRoles adds to attrs the roles an update takes away from a
// cluster, which AWS checks too.
func withRemovedRoles(attrs map[string]string, before, afterUnknown interface{}) map[string]string {
	old, _ := before.(map[string]interface{})
	unknown, _ := afterUnknown.(map[string]interface{})
	for k, v := range old {
		if normAttrKey(k) != roleListAttr {
			continue
		}
		if attrs == nil {
			attrs = map[string]string{}
		}
		if holdsTrue(unknown[k]) {
			putRoles(attrs, []interface{}{nil})
		}
		putRoles(attrs, v)
	}
	return attrs
}

// unknownFromCode returns afterUnknown without the providerFilled and
// providerFilledIn attributes the resource's configuration doesn't set. A plan with no configuration for
// it (cfg nil) can't tell, so everything stays. tags_all is filled in too,
// from the resource's tags and the provider's default_tags.
func unknownFromCode(afterUnknown interface{}, cfg *tfjson.ConfigResource, defaultTags bool) interface{} {
	obj, ok := afterUnknown.(map[string]interface{})
	if !ok || cfg == nil {
		return afterUnknown
	}
	out := make(map[string]interface{}, len(obj))
	for k, v := range obj {
		if k == "tags_all" && cfg.Expressions["tags"] == nil && !defaultTags {
			continue
		}
		name := normAttrKey(k)
		filled := providerFilled[name] || providerFilledIn[cfg.Type][name]
		if _, set := cfg.Expressions[k]; set || !filled {
			out[k] = v
		}
	}
	return out
}

var moduleStep = regexp.MustCompile(`^module\.([^.\[]+)(?:\[(?:"(?:[^"\\]|\\.)*"|\d+)\])?\.?`)

// configuredResource finds a planned resource's block in the plan's
// configuration, or nil.
func configuredResource(cfg *tfjson.Config, rc *tfjson.ResourceChange) *tfjson.ConfigResource {
	if cfg == nil {
		return nil
	}
	mod := cfg.RootModule
	for rest := rc.ModuleAddress; rest != "" && mod != nil; {
		m := moduleStep.FindStringSubmatch(rest)
		if m == nil {
			return nil
		}
		call := mod.ModuleCalls[m[1]]
		if call == nil {
			return nil
		}
		mod, rest = call.Module, rest[len(m[0]):]
	}
	if mod == nil {
		return nil
	}
	for _, r := range mod.Resources {
		if r != nil && r.Mode != tfjson.DataResourceMode && r.Type == rc.Type && r.Name == rc.Name {
			return r
		}
	}
	return nil
}

// collectPlanDataSources adds one DataSource instance per `data` block in the
// plan's configuration (root and every child module). The configuration is
// used, not resource_changes: data sources Terraform could read at plan time
// never appear as changes, yet they're read again on every plan and apply,
// so the deployer needs their read permissions all the same.
func collectPlanDataSources(m *tfjson.ConfigModule, out *ScanResult) {
	if m == nil {
		return
	}
	for _, r := range m.Resources {
		if r == nil || r.Mode != tfjson.DataResourceMode {
			continue
		}
		out.Instances = append(out.Instances, ResourceInstance{Type: r.Type, Name: r.Name, Action: ActionAll, DataSource: true})
	}
	for _, mc := range m.ModuleCalls {
		if mc != nil {
			collectPlanDataSources(mc.Module, out)
		}
	}
}

// planChangeAttrs flattens the top-level scalar attributes of a plan
// change's before/after object into the normalized Attrs map. A nested
// single config block (an object, or a single-element list — Terraform's
// plan JSON represents both NestingSingle and a MaxItems:1 NestingList the
// same way a real HCL block would be written) has its own scalar children
// flattened in one level too, since a handful of resources' real
// identifying attribute lives there (e.g. aws_s3control_multi_region_
// access_point_policy's "details.name") rather than at the top level —
// never overwriting a key the top level already set. A nested "id" or "arn"
// names something else (an instance's launch_template), never the resource,
// so those two are left out. A list with more
// than one element (multiple declared blocks) is genuinely ambiguous and
// stays dropped, same as before.
func planChangeAttrs(v interface{}) map[string]string {
	obj, ok := v.(map[string]interface{})
	if !ok {
		return nil
	}
	m := make(map[string]string)
	for k, raw := range obj {
		if s, ok := scalarString(raw); ok {
			putAttr(m, k, s)
			continue
		}
		switch normAttrKey(k) {
		case roleListAttr:
			putRoles(m, raw)
			continue
		case "tags", "tagsall", "volumetags":
			continue // a tag called "Name" or "Id" isn't the resource's
		}
		flattenSingleNestedBlock(m, raw)
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// flattenSingleNestedBlock adds the scalar children of a nested config
// block's resolved value — an object, or a single-element list holding one
// — into m, without overwriting a key already present. See planChangeAttrs.
func flattenSingleNestedBlock(m map[string]string, v interface{}) {
	obj, ok := v.(map[string]interface{})
	if !ok {
		if arr, isArr := v.([]interface{}); isArr && len(arr) == 1 {
			obj, ok = arr[0].(map[string]interface{})
		}
	}
	if !ok {
		return
	}
	for k, raw := range obj {
		key := normAttrKey(k)
		if _, exists := m[key]; exists || key == "id" || key == "arn" {
			continue
		}
		if s, ok := scalarString(raw); ok {
			putAttr(m, k, s)
		}
	}
}

func resolveTerraformPlanAction(actions tfjson.Actions) (Action, bool) {
	switch {
	case actions.DestroyBeforeCreate(), actions.CreateBeforeDestroy():
		return ActionAll, true
	case actions.Create():
		return ActionCreate, true
	case actions.Delete():
		return ActionDelete, true
	case actions.Update():
		return ActionUpdate, true
	default:
		return 0, false
	}
}

// mergeTerraformPlanActions keeps the most permissive action when the same
// resource address appears more than once in a plan with differing actions,
// so the generated policy covers every operation seen. Priority: All >
// Create > Update > Delete.
func mergeTerraformPlanActions(a, b Action) Action {
	priority := map[Action]int{ActionAll: 3, ActionCreate: 2, ActionUpdate: 1, ActionDelete: 0}
	if priority[b] > priority[a] {
		return b
	}
	return a
}
