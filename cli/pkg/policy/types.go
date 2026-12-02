// Package policy holds the types of CloudCostTree's governance policies
// (policies.yaml): a Policy, the Violation it produces, and their severity,
// action and scope values — what the core renders, scores and exports.
// Loading and evaluating policies is done by the linked edition (see
// pkg/edition).
package policy

// Policy is a single governance/cost rule loaded from a policies.yaml file.
type Policy struct {
	Name         string `yaml:"name" json:"name"`
	Description  string `yaml:"description,omitempty" json:"description,omitempty"`
	ResourceType string `yaml:"resource_type,omitempty" json:"resource_type,omitempty"`
	Condition    string `yaml:"condition" json:"condition"`
	Action       string `yaml:"action" json:"action"`
	Severity     string `yaml:"severity" json:"severity"`
	// Scope selects what a policy's Condition is evaluated against: the
	// default ScopeResource checks every matching resource individually
	// (one Violation per non-compliant resource, the whole engine's
	// original behavior); ScopeAggregate evaluates the condition exactly
	// once against whole-infrastructure facts (total_monthly_cost,
	// resource_count — see aggregateFactsFor in facts.go), producing at
	// most one Violation with no ResourceName/ModulePath. Mutually
	// exclusive with ResourceType (validatePolicies rejects the
	// combination): an aggregate condition has no single resource to match
	// a type against.
	Scope string `yaml:"scope,omitempty" json:"scope,omitempty"`
}

// Scope values a Policy can declare — see Policy.Scope's doc comment.
const (
	ScopeResource  = "resource"
	ScopeAggregate = "aggregate"
)

// File is the on-disk policies.yaml structure.
type File struct {
	Version  string   `yaml:"version" json:"version"`
	Policies []Policy `yaml:"policies" json:"policies"`
}

// Violation records one resource that failed one Policy's Condition — or,
// for a ScopeAggregate policy, the one whole-infrastructure check that
// failed (see Policy.Scope).
type Violation struct {
	Policy Policy
	// ResourceName is the resource's own label (its declared name, falling
	// back to a type-derived one — see baseLabel), not including ModulePath.
	// For a ScopeAggregate policy's Violation, this is the fixed string
	// "infrastructure" — the same root-node convention pkg/cost/pkg/tree
	// already use for whole-infrastructure totals — since there's no single
	// resource to name.
	ResourceName string
	// ResourceType is likewise "infrastructure" for a ScopeAggregate
	// Violation.
	ResourceType string
	// ModulePath is the Terraform module (or Terragrunt stack) the resource
	// was declared under, e.g. "module.rds"; empty for a top-level resource.
	ModulePath string
	// Detail is a human-readable, resource-specific reason the condition
	// failed (e.g. "Missing: Environment, Owner tags", or
	// "[EC2 m5.2xlarge] $312.45/month") — see buildDetail.
	Detail string
}

// Action values a Policy can declare. warn is informational; error/deny are
// blocking (see Violation.Blocking) — they fail "policy check" and any
// tree/analyze/diff run made with --policies with a non-zero exit code.
const (
	ActionWarn  = "warn"
	ActionError = "error"
	ActionDeny  = "deny"
)

// Severity values a Policy can declare, in display/priority order
// (critical first) — see severityRank.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
	SeverityLow      = "low"
)

// Blocking reports whether v's policy Action should fail a CI gate — true
// for "error"/"deny", false for "warn".
func (v Violation) Blocking() bool {
	return v.Policy.Action == ActionError || v.Policy.Action == ActionDeny
}

// DefaultFileName is the conventional policy file name "policy init" writes
// in the current directory, and the first place Resolve looks.
const DefaultFileName = "policies.yaml"
