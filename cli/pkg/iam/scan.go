package iam

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// ResourceInstance is one declared resource from a scan — a single
// `resource` block (Terraform), a single `Resources` entry (CloudFormation),
// or a single custom resource (Pulumi). Unlike the pre-ARN-scoping scanners,
// which collapsed every instance of a type into one map entry, this carries
// enough per-instance identity to (sometimes) resolve a scoped ARN for the
// Roots `Resource` narrowing — see arn.go.
type ResourceInstance struct {
	// Type is the Terraform resource type key Mappings is keyed by
	// (e.g. "aws_s3_bucket"), even for CloudFormation/Pulumi input — the
	// translate.go tables map those formats' own type strings onto this
	// vocabulary before a ResourceInstance is built.
	Type string
	// Name is the resource's logical/local name: the second label of a
	// Terraform `resource` block, a CloudFormation logical ID, or the last
	// URN segment of a Pulumi resource. Used only for human-readable notes,
	// never for ARN construction.
	Name string
	// Action is the lifecycle action for THIS instance (a plan's real
	// per-resource create/update/delete, or ActionAll for a static scan).
	Action Action
	// Attrs holds the declared, statically-knowable string attributes that
	// an ARN builder might need — keyed by a normalized form of the
	// attribute name (lower-cased, underscores stripped) so the three input
	// vocabularies collapse: Terraform `function_name`, CloudFormation
	// `FunctionName` and Pulumi `functionName` all land under "functionname".
	// Only literal values make it in — an interpolated / computed / unknown
	// attribute is omitted entirely rather than guessed: a value that
	// can't be confirmed is never invented. "arn" and "id", when a plan or a
	// Pulumi state export already carries the resolved value, are stored
	// verbatim under those keys.
	Attrs map[string]string
	// Declared holds the normalized names (see normAttrKey) of every
	// top-level attribute or nested block the source sets to a non-empty
	// value, literal or not (a block whose own "enabled" is false counts as
	// left out): a reference like
	// `iam_instance_profile = aws_iam_instance_profile.x.name` counts. nil
	// means the scan couldn't tell (an HCL file that didn't parse), so
	// nothing may be inferred from a name's absence. Read by
	// actionsForAttributes (attribute_actions.go).
	Declared map[string]bool
	// Changed holds the normalized names of the attributes a plan's in-place
	// update really changes; empty when a plan replaces the resource, which
	// updates nothing in place. nil means the scan couldn't tell.
	Changed map[string]bool
	// Planned is Declared for a plan's new values alone (Declared also counts
	// the old ones). nil when the scan has no such distinction.
	Planned map[string]bool
	// Prior is the same for a plan's old values: what a delete deletes.
	Prior map[string]bool
	// Sources are the versions of this resource the code declares, when Attrs
	// come from an already-applied state: the next apply sets the code's
	// values, not the deployed ones. Several when the type and name repeat
	// (modules, count/for_each), since the scans don't carry the address.
	Sources []ResourceInstance
	// Addresses are the Terraform addresses the scan knows for it: one with
	// its instance key from a state, that and the previous one (a moved
	// block) from a plan, and from code every module path the block is
	// reached through, without instance keys. Empty when a scan has none.
	Addresses []string
	// Roles are the IAM roles the resource hands to AWS (see roleArguments),
	// for the types listed there: literal ARNs and names as written, and
	// UnreadRole, DeclaredRole or ProfileRole for the rest.
	Roles []string
	// PriorRoles is the same for a plan's old values.
	PriorRoles []string
	// Region is the resource's AWS region when a scan can determine it (a
	// provider alias, an explicit attribute, or parsed from a resolved ARN);
	// usually "". Overrides ARNOptions.Region for this instance.
	Region string
	// DataSource marks a Terraform `data` block rather than a managed
	// resource. Terraform reads every data source during plan and apply, so
	// the deployer needs that data source's read permissions (looked up in
	// DataSourceMappings, never in Mappings: a data source can call
	// different APIs than the resource type of the same name). Action is
	// ignored for these.
	DataSource bool
}

// ScanResult is what every scanner returns: the per-instance list plus the
// input-type strings no mapping was found for (an unknown Terraform type, or
// a CloudFormation/Pulumi type with no translate.go entry — both surface to
// the caller identically, as they did before).
type ScanResult struct {
	Instances []ResourceInstance
	Unmapped  []string
	// Moves are the code's `moved` blocks.
	Moves []Move
}

// HasType reports whether any scanned instance is of the given Terraform
// resource type.
func (s ScanResult) HasType(t string) bool {
	for _, inst := range s.Instances {
		if inst.Type == t {
			return true
		}
	}
	return false
}

// Instance returns the first scanned instance matching key, which is either
// a bare type ("aws_s3_bucket") or a type.name pair ("aws_s3_bucket.assets").
func (s ScanResult) Instance(key string) (ResourceInstance, bool) {
	for _, inst := range s.Instances {
		if inst.Type == key || inst.Type+"."+inst.Name == key {
			return inst, true
		}
	}
	return ResourceInstance{}, false
}

// normAttrKey folds an attribute name from any of the three input formats to
// the common key ResourceInstance.Attrs uses.
func normAttrKey(k string) string {
	return strings.ToLower(strings.ReplaceAll(k, "_", ""))
}

// declaredKeys returns the normalized names of the keys in each object
// whose value is set: not null, not "", not an empty list or map. A
// non-object argument is skipped.
func declaredKeys(objs ...interface{}) map[string]bool {
	out := map[string]bool{}
	for _, o := range objs {
		obj, ok := o.(map[string]interface{})
		if !ok {
			continue
		}
		for k, v := range obj {
			switch t := v.(type) {
			case nil:
				continue
			case string:
				if t == "" {
					continue
				}
			case []interface{}:
				if len(t) == 0 || (len(t) == 1 && switchedOff(t[0])) {
					continue
				}
			case map[string]interface{}:
				if len(t) == 0 || switchedOff(t) {
					continue
				}
			}
			out[normAttrKey(k)] = true
		}
	}
	return out
}

// UpdatesInPlace reports whether applying inst may change it in place.
func (inst ResourceInstance) UpdatesInPlace() bool {
	if inst.Changed != nil && len(inst.Changed) == 0 {
		return false
	}
	return inst.Action == ActionUpdate || inst.Action == ActionAll
}

// next returns what the resource will declare once applied, as far as the
// scan knows; nil means it couldn't tell. With a state and no plan that
// includes what is deployed: a type and name can repeat across modules, so
// the code found for it may not be its own.
func (inst ResourceInstance) next() map[string]bool {
	if inst.Planned != nil {
		return inst.Planned
	}
	return inst.Declared
}

// blueGreenIgnores are the aws_db_instance changes the provider never runs a
// blue/green deployment for (resourceInstanceUpdate, provider v6.75.0).
var blueGreenIgnores = map[string]bool{
	"allowmajorversionupgrade": true, "bluegreenupdate": true, "deleteautomatedbackups": true,
	"finalsnapshotidentifier": true, "multitenant": true, "replicatesourcedb": true,
	"replicatesourcedbcluster": true, "skipfinalsnapshot": true, "tags": true, "tagsall": true,
	"deletionprotection": true, "password": true,
}

// RunsBlueGreen reports whether applying inst, an aws_db_instance, may go
// through a blue/green deployment; known is false when the scan couldn't
// read its settings.
func (inst ResourceInstance) RunsBlueGreen() (runs, known bool) {
	if !inst.UpdatesInPlace() {
		return false, true
	}
	if inst.Changed != nil {
		relevant := false
		for k := range inst.Changed {
			relevant = relevant || !blueGreenIgnores[k]
		}
		if !relevant {
			return false, true
		}
	}
	n := inst.next()
	return n["bluegreenupdate"], n != nil
}

// deployedKeys is declaredKeys for what is deployed, where every attribute
// has a value, set by the user or not: false, 0 and tenancy "default" are
// left out as nobody's setting. A block the provider fills in
// (metadata_options) can't be told apart from a declared one, and counts.
func deployedKeys(obj map[string]interface{}) map[string]bool {
	out := declaredKeys(obj)
	for k, v := range obj {
		if v == false || v == float64(0) || (k == "tenancy" && v == "default") {
			delete(out, normAttrKey(k))
		}
	}
	return out
}

func unionKeys(a, b map[string]bool) map[string]bool {
	for k := range b {
		a[k] = true
	}
	return a
}

// switchedOff reports whether v is a block that says enabled = false, like
// blue_green_update { enabled = false }.
func switchedOff(v interface{}) bool {
	obj, ok := v.(map[string]interface{})
	if !ok {
		return false
	}
	for k, e := range obj {
		if normAttrKey(k) == "enabled" && (e == false || e == "false") {
			return true
		}
	}
	return false
}

// changedKeys returns the normalized names of the top-level keys whose value
// differs between a plan change's before and after, or isn't known yet.
func changedKeys(before, after, afterUnknown interface{}) map[string]bool {
	b, _ := before.(map[string]interface{})
	a, _ := after.(map[string]interface{})
	out := map[string]bool{}
	for k, v := range a {
		if !reflect.DeepEqual(v, b[k]) {
			out[normAttrKey(k)] = true
		}
	}
	for k, v := range b {
		if !reflect.DeepEqual(v, a[k]) {
			out[normAttrKey(k)] = true
		}
	}
	addUnknownKeys(out, afterUnknown)
	return out
}

// addUnknownKeys adds to m the top-level keys a plan's after_unknown
// object marks unknown until apply (true, or a nested value holding a
// true): such an attribute may well end up set, so it counts as declared.
func addUnknownKeys(m map[string]bool, afterUnknown interface{}) {
	obj, ok := afterUnknown.(map[string]interface{})
	if !ok {
		return
	}
	for k, v := range obj {
		if holdsTrue(v) {
			m[normAttrKey(k)] = true
		}
	}
}

func holdsTrue(v interface{}) bool {
	switch t := v.(type) {
	case bool:
		return t
	case []interface{}:
		for _, e := range t {
			if holdsTrue(e) {
				return true
			}
		}
	case map[string]interface{}:
		for _, e := range t {
			if holdsTrue(e) {
				return true
			}
		}
	}
	return false
}

// roleListAttr is the one list attribute kept in Attrs: the roles a cluster
// is given, joined by RoleSeparator.
const roleListAttr = "iamroles"

// RoleSeparator is a character no role name or ARN has (a comma is valid).
const RoleSeparator = "\n"

// UnreadRole stands in Attrs' role list for an entry that isn't a literal.
const UnreadRole = "?"

// putRoles adds a list's roles to m's role list.
func putRoles(m map[string]string, v interface{}) {
	list, ok := v.([]interface{})
	if !ok {
		return
	}
	var out []string
	if have := m[roleListAttr]; have != "" {
		out = strings.Split(have, RoleSeparator)
	}
	for _, e := range list {
		s, ok := e.(string)
		if !ok || s == "" {
			s = UnreadRole
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	putAttr(m, roleListAttr, strings.Join(out, RoleSeparator))
}

// putAttr stores a non-empty attribute under its normalized key.
func putAttr(m map[string]string, key, val string) {
	if val == "" {
		return
	}
	m[normAttrKey(key)] = val
}

// attrOf returns the first non-empty value among the given candidate keys
// (each normalized before lookup), or "".
func attrOf(inst ResourceInstance, keys ...string) string {
	for _, k := range keys {
		if v := inst.Attrs[normAttrKey(k)]; v != "" {
			return v
		}
	}
	return ""
}

// scalarString renders a JSON scalar (from a decoded plan/Pulumi value) as a
// string, or returns ("", false) for anything that isn't a scalar. Bools and
// numbers are included because a few resource identifiers are declared that
// way (e.g. a numeric account segment); nested maps/slices are not.
func scalarString(v interface{}) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case bool:
		if t {
			return "true", true
		}
		return "false", true
	case float64:
		// Terraform/Pulumi JSON numbers: render without a trailing ".0" for
		// integers, which is what every identifier that's a number actually is.
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10), true
		}
		return strconv.FormatFloat(t, 'f', -1, 64), true
	default:
		return "", false
	}
}

// AttrOf returns the first non-empty attribute of inst among keys (matched
// the way the scanners normalize attribute names), or "".
func AttrOf(inst ResourceInstance, keys ...string) string { return attrOf(inst, keys...) }

// PutAttr stores a non-empty attribute in m under the same normalized key
// the scanners (and AttrOf) use.
func PutAttr(m map[string]string, key, val string) { putAttr(m, key, val) }
