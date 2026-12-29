package iam

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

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
	// ActionRead is a resource the next apply leaves as it is: only the
	// refresh touches it.
	ActionRead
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
			if inst.setsTags() {
				perms = merge(perms, tagActions(entry.Update))
			}
		case ActionUpdate:
			perms = merge(entry.Update, entry.Read)
		case ActionRead:
			perms = merge(entry.Read)
		case ActionDelete:
			perms = merge(entry.Delete, entry.Read)
		case ActionAll:
			perms = merge(entry.Create, entry.Read, entry.Update, entry.Delete)
		}
		perms = merge(perms, actionsForAttributes(inst), passRoleActions(inst))
		if passesNone(inst) {
			perms = slices.DeleteFunc(perms, func(a string) bool { return a == "iam:PassRole" })
		}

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

// setsTags reports whether creating inst gives it tags, its own or the
// provider's default_tags. True when the scan couldn't tell.
func (inst ResourceInstance) setsTags() bool {
	declared := inst.next()
	return declared == nil || declared["tags"] || declared["tagsall"] || declared["tag"] || declared["volumetags"]
}

var addsTags = regexp.MustCompile(`:[A-Za-z]*Tag`)

// tagActions returns the actions of update that add tags. AWS authorizes
// them on a create that carries tags too (each operation's
// AuthorizedActions in its Service Reference), or the provider calls them
// right after it.
func tagActions(update []string) []string {
	var out []string
	for _, a := range update {
		_, name, _ := strings.Cut(a, ":")
		if addsTags.MatchString(a) && name != "PutImageTagMutability" && !strings.HasPrefix(name, "Untag") && !strings.HasPrefix(name, "Remove") && !strings.HasPrefix(name, "Delete") {
			out = append(out, a)
		}
	}
	return out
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
