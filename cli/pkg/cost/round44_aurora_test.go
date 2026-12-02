package cost

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Round 44: a provisioned Aurora rds_cluster_instance is priced from
// Aurora's own per-node rate (auroraInstanceHourly), ~1.2x the RDS-MySQL
// rate it used to fall through to; an I/O-Optimized cluster
// (ClusterStorageType "aurora-iopt1") is a uniform +30% on top
// (auroraInstanceHourlyIOOptimized). Falls back to the RDS-MySQL table
// pre-regen.
func TestHourlyRateAuroraClusterInstanceUsesAuroraRates(t *testing.T) {
	catalog := &PriceCatalog{
		rdsInstanceHourly:               map[string]float64{"db.r6g.large": 0.215, "db.r6g.xlarge": 0.43},
		auroraInstanceHourly:            map[string]float64{"db.r6g.large": 0.26},
		auroraInstanceHourlyIOOptimized: map[string]float64{"db.r6g.large": 0.338},
	}

	// Standard Aurora: the Aurora rate, not the RDS-MySQL 0.215.
	got, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.r6g.large"})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-0.26) > 1e-9 {
		t.Errorf("standard Aurora db.r6g.large = %v, want 0.26 (not the RDS-MySQL 0.215)", got)
	}

	// I/O-Optimized: +30% rate.
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.r6g.large", ClusterStorageType: "aurora-iopt1"})
	if math.Abs(got-0.338) > 1e-9 {
		t.Errorf("I/O-Optimized Aurora db.r6g.large = %v, want 0.338", got)
	}

	// "iopt1" (DocDB/Neptune spelling) also selects the I/O-Optimized map.
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.r6g.large", ClusterStorageType: "iopt1"})
	if math.Abs(got-0.338) > 1e-9 {
		t.Errorf(`ClusterStorageType "iopt1" db.r6g.large = %v, want 0.338`, got)
	}

	// Pre-regen: a class absent from the Aurora maps falls back to the
	// RDS-MySQL rate (unchanged behaviour, no regression).
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.r6g.xlarge"})
	if math.Abs(got-0.43) > 1e-9 {
		t.Errorf("pre-regen fallback db.r6g.xlarge = %v, want 0.43 (RDS-MySQL rate)", got)
	}
}

// Round 44: a db.serverless (Aurora Serverless v2) cluster_instance on an
// I/O-Optimized cluster is billed at the I/O-Optimized ACU rate ($0.16 vs
// $0.12/ACU-hr), falling back to Standard pre-regen.
func TestHourlyRateAuroraServerlessV2IOOptimizedACU(t *testing.T) {
	catalog := &PriceCatalog{
		auroraServerlessV2ACUHourly:            0.12,
		auroraServerlessV2ACUHourlyIOOptimized: 0.16,
	}
	// Standard: 8 ACU x 0.12.
	got, err := catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.serverless", MinCapacity: 8})
	if err != nil {
		t.Fatalf("HourlyRate: %v", err)
	}
	if math.Abs(got-8*0.12) > 1e-9 {
		t.Errorf("standard serverless v2 = %v, want %v", got, 8*0.12)
	}
	// I/O-Optimized: 8 ACU x 0.16.
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.serverless", MinCapacity: 8, ClusterStorageType: "aurora-iopt1"})
	if math.Abs(got-8*0.16) > 1e-9 {
		t.Errorf("I/O-Optimized serverless v2 = %v, want %v", got, 8*0.16)
	}
	// Pre-regen: no I/O-Optimized rate → Standard.
	catalog.auroraServerlessV2ACUHourlyIOOptimized = 0
	got, _ = catalog.HourlyRate(model.Resource{Type: "rds_cluster_instance", InstanceType: "db.serverless", MinCapacity: 8, ClusterStorageType: "aurora-iopt1"})
	if math.Abs(got-8*0.12) > 1e-9 {
		t.Errorf("pre-regen I/O-Optimized serverless v2 = %v, want Standard %v", got, 8*0.12)
	}
}
