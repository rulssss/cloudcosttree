package parser

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// extendedSupportDisabled reports whether an engine_lifecycle_support /
// EngineLifecycleSupport value opts out of RDS Extended Support.
func extendedSupportDisabled(v string) bool {
	return strings.EqualFold(strings.TrimSpace(v), "open-source-rds-extended-support-disabled")
}

type clusterEngineAttrs struct {
	engine     string
	version    string
	esDisabled bool
}

// rdsClusterInstanceEngines resolves, for every aws_rds_cluster_instance,
// its owning aws_rds_cluster's engine, engine_version and
// engine_lifecycle_support: an Aurora instance runs its cluster's version,
// and the lifecycle setting is cluster-level only. Same cross-reference as
// rdsClusterInstanceStorageTypes (config reference graph, then a
// planned-values literal fallback); keyed by the instance's address.
func rdsClusterInstanceEngines(show terraformShow) map[string]clusterEngineAttrs {
	if show.PlannedValues.RootModule == nil {
		return nil
	}
	flat := flattenTerraformResources(show.PlannedValues.RootModule)

	byClusterAddr := map[string]clusterEngineAttrs{}
	byClusterID := map[string]clusterEngineAttrs{}
	for _, r := range flat {
		if r.Type != "aws_rds_cluster" {
			continue
		}
		a := clusterEngineAttrs{
			engine:     getString(r.Values, "engine"),
			version:    getString(r.Values, "engine_version"),
			esDisabled: extendedSupportDisabled(getString(r.Values, "engine_lifecycle_support")),
		}
		byClusterAddr[stripIndexSuffix(r.Address)] = a
		for _, k := range []string{"cluster_identifier", "id"} {
			if v := getString(r.Values, k); v != "" {
				byClusterID[v] = a
			}
		}
	}

	clusterAddrOfInstance := map[string]string{}
	configIndex := map[string]terraformConfigResource{}
	flattenConfigResources(show.Configuration.RootModule, "", configIndex)
	for addr, cr := range configIndex {
		if cr.Type != "aws_rds_cluster_instance" {
			continue
		}
		if src, ok := referencedResourceAddress(cr.Expressions["cluster_identifier"], "aws_rds_cluster"); ok {
			clusterAddrOfInstance[stripIndexSuffix(addr)] = stripIndexSuffix(src)
		}
	}

	out := map[string]clusterEngineAttrs{}
	for _, r := range flat {
		if r.Type != "aws_rds_cluster_instance" {
			continue
		}
		if clusterAddr := clusterAddrOfInstance[stripIndexSuffix(r.Address)]; clusterAddr != "" {
			if a, ok := byClusterAddr[clusterAddr]; ok {
				out[r.Address] = a
				continue
			}
		}
		if lit := getString(r.Values, "cluster_identifier"); lit != "" {
			if a, ok := byClusterID[lit]; ok {
				out[r.Address] = a
			}
		}
	}
	return out
}

// applyRDSClusterInstanceEngines fills each rds_cluster_instance's engine,
// version and Extended Support opt-out from its cluster, keeping a value
// the instance declared itself. A post-build tree walk.
func applyRDSClusterInstanceEngines(resources []model.Resource, byAddr map[string]clusterEngineAttrs) {
	if len(byAddr) == 0 {
		return
	}
	var walk func([]model.Resource)
	walk = func(rs []model.Resource) {
		for i := range rs {
			if rs[i].Type == "rds_cluster_instance" {
				if a, ok := byAddr[rs[i].Address]; ok {
					if rs[i].Engine == "" {
						rs[i].Engine = a.engine
					}
					if rs[i].DBEngineVersion == "" {
						rs[i].DBEngineVersion = a.version
					}
					rs[i].DBExtendedSupportDisabled = rs[i].DBExtendedSupportDisabled || a.esDisabled
				}
			}
			walk(rs[i].Children)
		}
	}
	walk(resources)
}
