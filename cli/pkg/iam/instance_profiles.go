package iam

import (
	"slices"
	"sort"
	"strings"
)

// linkProfiles gives each instance the roles inside the instance profiles and
// the launch templates it names, when instances (or others, what a plan
// leaves as it is) has them. One that isn't there may have any role:
// ProfileRole. templateTags is what a template that tags the instances it
// launches declares.
func linkProfiles(instances, others []ResourceInstance, templateTags string) {
	l := profileLinks{templateTags: templateTags}
	for _, list := range [][]ResourceInstance{instances, others} {
		for _, inst := range list {
			switch {
			case inst.DataSource:
			case inst.Type == "aws_iam_instance_profile":
				l.profiles = append(l.profiles, inst)
			case inst.Type == "aws_launch_template":
				l.templates = append(l.templates, inst)
			}
		}
	}
	for i := range instances {
		inst := &instances[i]
		if !PassesRoles(inst.Type) {
			continue
		}
		var tags bool
		inst.Roles, tags = l.resolve(inst.Roles)
		inst.PriorRoles, _ = l.resolve(inst.PriorRoles)
		if tags {
			for _, set := range []map[string]bool{inst.Declared, inst.Planned} {
				if set != nil {
					set["templatetags"] = true
				}
			}
		}
	}
}

type profileLinks struct {
	profiles, templates []ResourceInstance
	templateTags        string
}

// resolve replaces the profiles and templates in roles with their roles. tags
// is true when one of the templates may tag what it launches.
func (l profileLinks) resolve(roles []string) (out []string, tags bool) {
	for _, role := range roles {
		if name, ok := strings.CutPrefix(role, templateRole); ok {
			found := named(l.templates, name, "launchtemplatename")
			if len(found) == 0 {
				out, tags = append(out, ProfileRole), true
			}
			for _, t := range found {
				inner, _ := l.resolve(t.Roles)
				out = append(out, inner...)
				if t.Declared == nil {
					out = append(out, ProfileRole)
				}
				tags = tags || t.Declared == nil || t.Declared[l.templateTags]
			}
			continue
		}
		name, ok := strings.CutPrefix(role, ProfileRole)
		if !ok {
			out = append(out, role)
			continue
		}
		found := named(l.profiles, name, "instanceprofilename")
		if len(found) == 0 {
			out = append(out, ProfileRole)
		}
		for _, p := range found {
			out = append(out, p.Roles...)
			if p.Declared == nil {
				out = append(out, UnreadRole)
			}
		}
	}
	sort.Strings(out)
	return slices.Compact(out), tags
}

// named returns the instances ref names: DeclaredRole and the name the code
// gives it, or its own name, ID or ARN. nameKey is CloudFormation's name for
// the name.
func named(list []ResourceInstance, ref, nameKey string) []ResourceInstance {
	var out []ResourceInstance
	label, declared := strings.CutPrefix(ref, DeclaredRole)
	for _, inst := range list {
		if declared {
			if inst.Name == label {
				out = append(out, inst)
			}
			continue
		}
		arn := attrOf(inst, "arn")
		short := ref
		if arn == "" && strings.HasPrefix(ref, "arn:") {
			short = ref[strings.LastIndex(ref, "/")+1:]
		}
		if ref == arn || short == attrOf(inst, "id") || short == attrOf(inst, "name", nameKey) {
			out = append(out, inst)
		}
	}
	return out
}

// vpcServices are the types whose network interfaces AWS may leave in a
// subnet and a security group for a while after they're gone, and the
// attribute that puts them there ("" is always).
var vpcServices = map[string]string{
	"aws_lambda_function":                "vpcconfig",
	"aws_comprehend_document_classifier": "vpcconfig",
	"aws_comprehend_entity_recognizer":   "vpcconfig",
	"aws_db_instance":                    "",
	"aws_rds_cluster_instance":           "",
	"aws_docdb_cluster_instance":         "",
	"aws_neptune_cluster_instance":       "",
	"aws_dms_replication_instance":       "",
	"aws_dms_replication_config":         "",
	"aws_quicksight_vpc_connection":      "",
}

// markLingeringInterfaces marks the subnets and security groups of a scan
// that also has one of vpcServices: to delete them the provider first deletes
// the interfaces left behind (deleteLingeringENIs, provider v6.75.0).
func markLingeringInterfaces(instances, others []ResourceInstance) {
	leaves := func(inst ResourceInstance) bool {
		attr, ok := vpcServices[inst.Type]
		return ok && !inst.DataSource && (attr == "" || inst.Declared == nil || inst.Declared[attr])
	}
	if !slices.ContainsFunc(instances, leaves) && !slices.ContainsFunc(others, leaves) {
		return
	}
	for _, inst := range instances {
		switch inst.Type {
		case "aws_security_group", "aws_subnet", "aws_default_subnet":
			for _, set := range []map[string]bool{inst.Declared, inst.Prior} {
				if set != nil {
					set["lingeringinterfaces"] = true
				}
			}
		}
	}
}
