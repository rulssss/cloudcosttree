// Package resourcespec is the single source of truth for "which resource
// types does what-if flag X apply to, and where does it live in Terraform
// HCL" — a merge of two tables that used to be declared independently and
// could silently drift: pkg/tree/whatif.go's flagCompatibleTypes (used to
// validate an explicit --target) and pkg/writeback/attrmap.go's
// flagMappings (used by --write-changes to patch the right HCL attribute).
// It centralizes per-resource-type registration.
//
// This is a mechanical, behavior-preserving merge: every (flag, type) pair
// from flagCompatibleTypes and every (flag, tfType, path) triple from
// flagMappings has exactly one FlagTarget entry below — nothing added or
// removed, just consolidated into one map instead of two.
//
// Deliberately NOT absorbed here (see the README's Architecture section
// for why): pkg/cost/prices.go's per-type pricing
// switch, pkg/finops/rules.go's incidental cross-type "ec2" literals (e.g.
// pricing a NAT Gateway "as if" a t3.micro — inherent to that comparison,
// not a type-dispatch duplication), and pkg/parser's three format-specific
// IaC-syntax-to-internal-type mapping switches (Terraform/CloudFormation/
// Pulumi each need their own, since the source syntax differs).
package resourcespec

// FlagTarget is one resource type a what-if flag may target.
type FlagTarget struct {
	// Type is the internal, normalized resource type (model.Resource.Type,
	// e.g. "ec2", "rds") — flagCompatibleTypes' key space. Every FlagTarget
	// has one.
	Type string
	// TFType is the canonical Terraform HCL resource type this flag patches
	// for --write-changes (e.g. "aws_instance") — flagMappings' key space.
	// Empty when this (flag, Type) pair is what-if-only: the flag applies
	// (Type is a valid --target), but no Terraform attribute mapping exists
	// yet, so --write-changes reports it unsupported rather than guessing —
	// the same "no entry = unsupported" behavior flagMappings always had.
	// "*" means the mapping applies regardless of the target's real
	// Terraform type — true only for "count", a meta-argument every
	// "resource" block accepts.
	TFType string
	// Path is the HCL attribute path Path resolves to under TFType (e.g.
	// []string{"root_block_device", "volume_size"}). Nil when TFType is
	// empty.
	Path []string
}

// Registry maps a what-if flag name to every resource type it may target.
// A flag with no entry here is unrestricted for what-if purposes (any
// --target type is accepted — see checkFlagCompatibility's "not found"
// case in pkg/tree/whatif.go) but always unsupported for --write-changes
// (see resolveMapping's "not found" case in pkg/writeback/attrmap.go) —
// each caller keeps its own default for a missing flag, since "unrestricted
// for what-if" and "unsupported for write-back" are different defaults for
// the same absence, deliberately not encoded here.
var Registry = map[string][]FlagTarget{
	"iops": {
		{Type: "rds", TFType: "aws_db_instance", Path: []string{"iops"}},
		{Type: "rds_cluster"},
		{Type: "ebs", TFType: "aws_ebs_volume", Path: []string{"iops"}},
		{Type: "ec2"},
	},
	"throughput": {
		{Type: "rds"},
		{Type: "rds_cluster"},
		{Type: "ebs", TFType: "aws_ebs_volume", Path: []string{"throughput"}},
		{Type: "ec2"},
	},
	"snapshot-size": {
		{Type: "rds"},
		{Type: "rds_cluster"},
		{Type: "ebs"},
	},
	"data-out": {
		{Type: "vpc"},
		{Type: "ec2"},
		{Type: "nat_gateway"},
	},
	"data-in": {
		{Type: "vpc"},
		{Type: "ec2"},
		{Type: "nat_gateway"},
	},
	"nat-data": {
		{Type: "nat_gateway"},
	},
	"nat-type": {
		{Type: "nat_gateway"},
	},
	"elastic-ips": {
		{Type: "vpc"},
		{Type: "eip"},
	},
	"multi-az": {
		{Type: "rds", TFType: "aws_db_instance", Path: []string{"multi_az"}},
		{Type: "rds_cluster", TFType: "aws_rds_cluster", Path: []string{"multi_az"}},
	},
	"no-multi-az": {
		{Type: "rds", TFType: "aws_db_instance", Path: []string{"multi_az"}},
		{Type: "rds_cluster", TFType: "aws_rds_cluster", Path: []string{"multi_az"}},
	},
	"rds-backup-retention": {
		{Type: "rds", TFType: "aws_db_instance", Path: []string{"backup_retention_period"}},
		{Type: "rds_cluster", TFType: "aws_rds_cluster", Path: []string{"backup_retention_period"}},
	},
	"dynamo-rcu": {
		{Type: "dynamodb_table", TFType: "aws_dynamodb_table", Path: []string{"read_capacity"}},
	},
	"dynamo-wcu": {
		{Type: "dynamodb_table", TFType: "aws_dynamodb_table", Path: []string{"write_capacity"}},
	},
	"dynamo-mode": {
		{Type: "dynamodb_table"},
	},
	"table-class": {
		{Type: "dynamodb_table", TFType: "aws_dynamodb_table", Path: []string{"table_class"}},
	},
	"os": {
		{Type: "ec2"},
	},
	"instance-type": {
		{Type: "ec2", TFType: "aws_instance", Path: []string{"instance_type"}},
	},
	"count": {
		{Type: "ec2", TFType: "*", Path: []string{"count"}},
	},
	"desired-capacity": {
		{Type: "ec2"},
	},
	"auto-scaling-min": {
		{Type: "ec2", TFType: "aws_autoscaling_group", Path: []string{"min_size"}},
	},
	"auto-scaling-max": {
		{Type: "ec2", TFType: "aws_autoscaling_group", Path: []string{"max_size"}},
	},
	"root-volume-size": {
		{Type: "ec2", TFType: "aws_instance", Path: []string{"root_block_device", "volume_size"}},
	},
	"root-volume-type": {
		{Type: "ec2", TFType: "aws_instance", Path: []string{"root_block_device", "volume_type"}},
	},
	"volume-size": {
		{Type: "ebs", TFType: "aws_ebs_volume", Path: []string{"size"}},
	},
	"volume-type": {
		{Type: "ebs", TFType: "aws_ebs_volume", Path: []string{"type"}},
	},
	"instance-class": {
		{Type: "rds", TFType: "aws_db_instance", Path: []string{"instance_class"}},
		{Type: "rds_cluster", TFType: "aws_rds_cluster_instance", Path: []string{"instance_class"}},
		// ElastiCache: the internal type is "elasticache_cluster" for both
		// aws_elasticache_cluster and aws_elasticache_replication_group (see
		// pkg/parser), and both carry the node type in "node_type". The
		// model's InstanceType is the composed "cache.<fam>.<size>_<engine>"
		// key — pkg/writeback strips the "_<engine>" suffix before the HCL
		// splice, pkg/tree/whatif re-adds it when applying the flag.
		{Type: "elasticache_cluster", TFType: "aws_elasticache_cluster", Path: []string{"node_type"}},
		{Type: "elasticache_cluster", TFType: "aws_elasticache_replication_group", Path: []string{"node_type"}},
	},
	"storage-type": {
		{Type: "rds"},
		{Type: "rds_cluster"},
	},
	"allocated-storage": {
		{Type: "rds", TFType: "aws_db_instance", Path: []string{"allocated_storage"}},
		{Type: "rds_cluster", TFType: "aws_rds_cluster", Path: []string{"allocated_storage"}},
	},
	"backup-storage": {
		{Type: "rds"},
		{Type: "rds_cluster"},
	},
	"lb-type": {
		{Type: "elb"},
		{Type: "alb"},
		{Type: "nlb"},
		{Type: "gwlb"},
	},
	"lb-scheme": {
		{Type: "elb"},
		{Type: "alb"},
		{Type: "nlb"},
		{Type: "gwlb"},
	},
	"retention-days": {
		{Type: "cloudwatch_log_group", TFType: "aws_cloudwatch_log_group", Path: []string{"retention_in_days"}},
		{Type: "s3_bucket"},
		{Type: "ebs"},
		{Type: "dynamodb_table"},
	},
	"lambda-memory": {
		{Type: "lambda_function", TFType: "aws_lambda_function", Path: []string{"memory_size"}},
	},
	"lambda-architecture": {
		{Type: "lambda_function", TFType: "aws_lambda_function", Path: []string{"architectures"}},
	},
	// The size lives on the task definition, often outside the
	// configuration entirely, so there is no single attribute of the
	// targeted resource to write back: priced, not written.
	"ecs-vcpu": {
		{Type: "ecs_service"},
		{Type: "ecs_task_definition"},
	},
	"ecs-memory": {
		{Type: "ecs_service"},
		{Type: "ecs_task_definition"},
	},
}

// TypesFor returns every internal resource type flag may target, in
// declaration order — the flagCompatibleTypes-shaped view of Registry, used
// by pkg/tree/whatif.go's compatibility check and its error message.
func TypesFor(flag string) []string {
	targets, ok := Registry[flag]
	if !ok {
		return nil
	}
	types := make([]string, len(targets))
	for i, t := range targets {
		types[i] = t.Type
	}
	return types
}

// HasType reports whether flag's target list includes resourceType.
func HasType(flag, resourceType string) bool {
	for _, t := range Registry[flag] {
		if t.Type == resourceType {
			return true
		}
	}
	return false
}

// PathFor returns the HCL attribute path flag resolves to for a target
// whose real Terraform type is tfType — the flagMappings-shaped view of
// Registry, used by pkg/writeback/attrmap.go. ok is false when no
// FlagTarget for flag matches tfType (including a "*" wildcard entry) or
// carries a Path, mirroring flagMappings' original "no entry" case.
func PathFor(flag, tfType string) (path []string, ok bool) {
	for _, t := range Registry[flag] {
		if t.Path != nil && (t.TFType == "*" || t.TFType == tfType) {
			return t.Path, true
		}
	}
	return nil, false
}

// WritebackSupported reports whether flag has a Terraform attribute mapping
// for ANY resource type — i.e. whether it was ever present in flagMappings'
// original key space, as opposed to being a what-if-only flag (e.g. "os")
// that only ever existed in flagCompatibleTypes. pkg/writeback/attrmap.go
// uses this to distinguish "this flag has no --write-changes support at
// all" from "this flag supports --write-changes, just not for this
// particular resource type" — two different skip-reason messages.
func WritebackSupported(flag string) bool {
	for _, t := range Registry[flag] {
		if t.Path != nil {
			return true
		}
	}
	return false
}
