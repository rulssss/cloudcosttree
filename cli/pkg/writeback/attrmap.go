package writeback

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/resourcespec"
)

// resolveMapping looks up flag's Terraform attribute path for tfType via
// resourcespec.Registry (see that package for the merged flag/type/path
// table this used to declare independently), returning a human-actionable
// skip reason (empty when a mapping was found) instead of a bool so every
// caller reports specifically why a change wasn't applied.
func resolveMapping(flag, tfType string) ([]string, string) {
	if !resourcespec.WritebackSupported(flag) {
		return nil, i18n.N("--%s isn't mapped for --write-changes yet — apply it by hand", flag)
	}
	path, ok := resourcespec.PathFor(flag, tfType)
	if !ok {
		return nil, i18n.N("--%s has no known Terraform attribute for resource type %s — apply it by hand", flag, tfType)
	}
	return path, ""
}

// resolvedValue reads flag's final, already-simulated value off r — the
// resolved result RunWhatIf/RunWhatIfScenario computed (applyFlagGroup,
// pkg/tree/whatif.go), never the raw --flag string (which may use
// "+20"/"-10" delta syntax that isn't a valid source literal on its own).
func resolvedValue(flag string, r model.Resource) (interface{}, bool) {
	switch flag {
	case "instance-type", "instance-class":
		if r.Type == "sagemaker_app" { // InstanceType holds its app_type
			return r.SageMakerAppInstanceType, r.SageMakerAppInstanceType != ""
		}
		return r.InstanceType, r.InstanceType != ""
	case "volume-size", "root-volume-size", "allocated-storage":
		return r.SizeGB, true
	case "volume-type", "root-volume-type":
		return r.VolumeType, r.VolumeType != ""
	case "multi-az", "no-multi-az":
		return r.MultiAZ, true
	case "rds-backup-retention":
		return r.BackupDays, true
	case "dynamo-rcu":
		return r.DynamoRCU, true
	case "dynamo-wcu":
		return r.DynamoWCU, true
	case "table-class":
		return r.TableClass, r.TableClass != ""
	case "count":
		return r.Count, true
	case "auto-scaling-min":
		return r.AutoScalingMin, true
	case "auto-scaling-max":
		return r.AutoScalingMax, true
	case "shards":
		return r.KinesisStreamShardCount, r.KinesisStreamShardCount > 0
	case "iops":
		switch {
		case r.Type == "opensearch_domain":
			return r.OpenSearchIOPS, true
		case strings.HasPrefix(r.Type, "fsx_"):
			return r.FSxProvisionedIOPS, true
		}
		return r.IOPS, true
	case "throughput":
		switch {
		case r.Type == "msk_cluster":
			return r.MSKProvisionedThroughputMibps, true
		case strings.HasPrefix(r.Type, "fsx_"):
			return r.FSxThroughputCapacity, true
		}
		return r.Throughput, true
	case "retention-days":
		return r.RetentionDays, true
	case "lambda-memory":
		return r.LambdaMemoryMB, true
	default:
		return nil, false
	}
}
