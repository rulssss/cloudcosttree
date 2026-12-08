package iam

import (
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
	// value, literal or not: a reference like
	// `iam_instance_profile = aws_iam_instance_profile.x.name` counts. nil
	// means the scan couldn't tell (an HCL file that didn't parse), so
	// nothing may be inferred from a name's absence. Read by
	// dropConditionalActions (mapper.go).
	Declared map[string]bool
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
				if len(t) == 0 {
					continue
				}
			case map[string]interface{}:
				if len(t) == 0 {
					continue
				}
			}
			out[normAttrKey(k)] = true
		}
	}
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
