package iam

import "sort"

// Action represents a lifecycle action on a resource (what an apply would
// actually do to it), mirroring iamatic's mapper.Action — see mappings.go's
// package doc for provenance.
type Action int

const (
	ActionCreate Action = iota
	ActionUpdate
	ActionDelete
	// ActionAll is used when the action is unknown — HCL-only Terraform
	// scans, and (until translate.go grows real create/update/delete
	// detection) every CloudFormation/Pulumi resource, since
	// model.Infrastructure doesn't currently carry a per-resource change
	// type the way a `terraform show -json` plan does.
	ActionAll
)

// InstanceActions pairs one scanned resource instance with the sorted,
// deduplicated IAM actions its (type, lifecycle-action) resolved to — what
// ARN scoping (see edition.IAMScoper) reads to decide which ARN(s) each
// action's statement should be scoped to.
type InstanceActions struct {
	Instance ResourceInstance
	Actions  []string
}

// Result is returned by Lookup/LookupInstances and contains the resolved IAM
// actions.
type Result struct {
	Actions  []string
	Unmapped []string // resource types with no entry in Mappings
	// PerResource maps each mapped Terraform resource type to the sorted,
	// deduplicated IAM actions it contributed to Actions. Callers that need
	// to attribute an action back to the resource that introduced it (the
	// privilege-escalation check in privesc.go) read this; it's redundant
	// with Actions for callers that only need the flat union.
	PerResource map[string][]string
	// PerInstance is the per-scanned-instance breakdown, in scan order —
	// what ARN scoping needs to key each action's statement to a resolved
	// ARN. Empty for the map-keyed Lookup shim's synthetic instances only
	// in the sense that each carries a bare Type with no Attrs.
	PerInstance []InstanceActions
}

// Lookup resolves the required IAM actions for a set of (Terraform resource
// type, Action) pairs. Retained for callers that only have type-collapsed
// data (the privilege-escalation tests, which don't exercise ARN scoping):
// it fabricates one attribute-less ResourceInstance per type and defers to
// LookupInstances.
func Lookup(resources map[string]Action) Result {
	types := make([]string, 0, len(resources))
	for t := range resources {
		types = append(types, t)
	}
	sort.Strings(types)

	instances := make([]ResourceInstance, 0, len(types))
	for _, t := range types {
		instances = append(instances, ResourceInstance{Type: t, Name: t, Action: resources[t]})
	}
	return LookupInstances(instances)
}

// LookupInstances resolves the required IAM actions for every scanned
// resource instance, preserving the per-instance attribution ARN scoping
// needs.
func LookupInstances(instances []ResourceInstance) Result {
	seen := make(map[string]struct{})
	var actions []string

	unmappedSeen := make(map[string]struct{})
	var unmapped []string

	perResource := make(map[string][]string)
	var perInstance []InstanceActions

	for _, inst := range instances {
		if inst.DataSource {
			key := "data." + inst.Type
			reads, known := DataSourceMappings[inst.Type]
			if !known {
				if _, dup := unmappedSeen[key]; !dup {
					unmappedSeen[key] = struct{}{}
					unmapped = append(unmapped, key)
				}
				continue
			}
			forInst := append([]string(nil), reads.Actions...)
			for _, p := range forInst {
				if _, dup := seen[p]; !dup {
					seen[p] = struct{}{}
					actions = append(actions, p)
				}
			}
			sort.Strings(forInst)
			perInstance = append(perInstance, InstanceActions{Instance: inst, Actions: forInst})
			if len(forInst) > 0 {
				perResource[key] = mergeSorted(perResource[key], forInst)
			}
			continue
		}
		entry, ok := Mappings[inst.Type]
		if !ok {
			if _, dup := unmappedSeen[inst.Type]; !dup {
				unmappedSeen[inst.Type] = struct{}{}
				unmapped = append(unmapped, inst.Type)
			}
			continue
		}

		var perms []string
		switch inst.Action {
		case ActionCreate:
			perms = merge(entry.Create, entry.Read)
		case ActionUpdate:
			perms = merge(entry.Update, entry.Read)
		case ActionDelete:
			perms = merge(entry.Delete, entry.Read)
		case ActionAll:
			perms = merge(entry.Create, entry.Read, entry.Update, entry.Delete)
		}
		perms = dropConditionalActions(inst, perms)

		var forInst []string
		for _, p := range perms {
			if p == "" {
				continue
			}
			forInst = append(forInst, p)
			if _, dup := seen[p]; !dup {
				seen[p] = struct{}{}
				actions = append(actions, p)
			}
		}
		sort.Strings(forInst)

		perInstance = append(perInstance, InstanceActions{Instance: inst, Actions: forInst})
		if len(forInst) > 0 {
			perResource[inst.Type] = mergeSorted(perResource[inst.Type], forInst)
		}
	}

	sort.Strings(actions)
	sort.Strings(unmapped)

	return Result{
		Actions:     actions,
		Unmapped:    unmapped,
		PerResource: perResource,
		PerInstance: perInstance,
	}
}

func merge(slices ...[]string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, s := range slices {
		for _, v := range s {
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				out = append(out, v)
			}
		}
	}
	return out
}

// mergeSorted returns the sorted union of a (already-sorted) accumulator and
// a new sorted slice.
func mergeSorted(acc, add []string) []string {
	seen := make(map[string]struct{}, len(acc)+len(add))
	out := make([]string, 0, len(acc)+len(add))
	for _, s := range [][]string{acc, add} {
		for _, v := range s {
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				out = append(out, v)
			}
		}
	}
	sort.Strings(out)
	return out
}

// conditionalActions lists, per resource type, mapped actions AWS asks for
// only when the resource declares one of the given attributes or blocks
// (normalized, see normAttrKey).
//
// aws_instance: RunInstances needs iam:PassRole only to launch an instance
// with an IAM role, i.e. an instance profile set directly or through a
// launch template ("permission to launch an Amazon EC2 instance with an IAM
// role", docs.aws.amazon.com/AWSEC2/latest/UserGuide/permission-to-pass-iam-roles.html).
// Granting it anyway on Resource "*" is the privilege-escalation path
// privesc.go warns about, flagged by IAM Access Analyzer as
// PASS_ROLE_WITH_STAR_IN_RESOURCE.
var conditionalActions = map[string]map[string][]string{
	"aws_instance": {
		"iam:PassRole": {"iaminstanceprofile", "launchtemplate"},
	},
}

// dropConditionalActions removes the conditionalActions entries an
// instance provably doesn't need: its scan knew every declared attribute
// (Declared != nil) and none of the triggers is among them. When the scan
// couldn't tell, every action stays: a missing permission fails the apply.
func dropConditionalActions(inst ResourceInstance, perms []string) []string {
	cond, ok := conditionalActions[inst.Type]
	if !ok || inst.Declared == nil {
		return perms
	}
	out := perms[:0:0]
	for _, p := range perms {
		if triggers, isCond := cond[p]; isCond && !anyDeclared(inst.Declared, triggers) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func anyDeclared(declared map[string]bool, names []string) bool {
	for _, n := range names {
		if declared[n] {
			return true
		}
	}
	return false
}
