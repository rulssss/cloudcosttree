package pricing

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// TestRefetchDimensions is a maintenance tool, not a regular test: it
// re-reads only some dimensions from AWS with the current fetchers and
// patches them into an existing catalog, without a full regeneration.
// Written for 2026-12-01, when ambiguous filters (EBS Multi-AZ, Network
// Firewall, Lambda, EMR Hunk, GameLift Windows, Backup Optimized, RDS
// vCPU) were fixed after the catalog had been regenerated; extended
// 2026-12-02 for Direct Connect facility prices and S3 RTC. Pick the
// dimensions with CCT_REFETCH_DIMENSIONS (comma-separated): network_firewall,
// gamelift, lambda, emr, backup, rds_vcpu, direct_connect, s3_rtc, and ebs
// (only in the regions CCT_REFETCH_EBS_REGIONS lists).
//
//	CCT_REFETCH_CATALOG="$PWD/data/prices.json" \
//	CCT_REFETCH_DIMENSIONS=direct_connect,s3_rtc \
//	go test ./pkg/pricing -run TestRefetchDimensions -v -timeout 2h
func TestRefetchDimensions(t *testing.T) {
	path := os.Getenv("CCT_REFETCH_CATALOG")
	if path == "" {
		t.Skip("maintenance tool: set CCT_REFETCH_CATALOG")
	}
	file, err := cost.LoadCatalogFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ebsRegions := map[string]bool{}
	for _, r := range strings.Split(os.Getenv("CCT_REFETCH_EBS_REGIONS"), ",") {
		if r = strings.TrimSpace(r); r != "" {
			ebsRegions[r] = true
		}
	}
	dims := map[string]bool{}
	for _, d := range strings.Split(os.Getenv("CCT_REFETCH_DIMENSIONS"), ",") {
		if d = strings.TrimSpace(d); d != "" {
			dims[d] = true
		}
	}
	if len(dims) == 0 {
		t.Fatal("set CCT_REFETCH_DIMENSIONS")
	}
	ctx := context.Background()
	indexes := newBulkIndexCache()
	for region, rp := range file.Regions {
		bc := newBulkClient(defaultBulkHTTPClient, indexes, newEC2BulkGate())
		fail := func(what string, err error) { t.Logf("%s: %s: %v (left as is)", region, what, err) }

		if dims["network_firewall"] {
			if p, err := networkFirewallEndpointHourly(ctx, bc, region); err == nil {
				rp.ResourceHourly["network_firewall"] = p
			} else {
				fail("network firewall", err)
			}
		}
		if dims["gamelift"] {
			if m, err := gameliftInstanceHourlyPrices(ctx, bc, region); err == nil {
				rp.GameLiftInstanceHourly = m
			} else {
				fail("gamelift", err)
			}
		}
		if dims["lambda"] {
			if req, gbs, gbsARM, eph, ephARM, err := lambdaRatesUSD(ctx, bc, region); err == nil {
				rp.ResourceHourly["lambda_function"] = monthlyToHourly(float64(cost.AssumedMonthlyRequests)*req + cost.AssumedLambdaGBSeconds*gbs)
				rp.UsageBasedPerUnitRates["lambda_function"] = req
				rp.LambdaPerGBSecondUSD, rp.LambdaPerGBSecondARMUSD = gbs, gbsARM
				rp.LambdaEphemeralPerGBSecondUSD, rp.LambdaEphemeralPerGBSecondARMUSD = eph, ephARM
			} else {
				fail("lambda", err)
			}
		}
		if dims["emr"] {
			for it := range rp.EMRInstanceTypeHourly {
				if p, err := emrInstanceTypeHourly(ctx, bc, region, it); err == nil {
					rp.EMRInstanceTypeHourly[it] = p
				} else {
					fail("emr "+it, err)
				}
			}
		}
		if dims["backup"] {
			if m, err := backupVaultWarmStorageGBMonthlyPrices(ctx, bc, region); err == nil {
				rp.BackupVaultWarmStorageGBMonthly = m
			} else {
				fail("backup warm", err)
			}
			if m, err := backupVaultColdStorageGBMonthlyPrices(ctx, bc, region); err == nil {
				rp.BackupVaultColdStorageGBMonthly = m
			} else {
				fail("backup cold", err)
			}
		}
		if dims["rds_vcpu"] {
			if m, err := rdsInstanceVCPU(ctx, bc, region); err == nil {
				rp.RDSInstanceVCPU = m
			} else {
				fail("rds vcpu", err)
			}
		}
		if dims["direct_connect"] {
			if m, err := directConnectPortHourlyPrices(ctx, bc, region); err == nil {
				rp.DirectConnectPortHourly = m
			} else {
				fail("direct connect", err)
			}
		}
		if dims["s3_rtc"] {
			if p, err := s3ReplicationRTCPerGB(ctx, bc, region); err == nil {
				rp.UsageBasedPerUnitRates["s3_replication_rtc"] = p
			} else {
				fail("s3 rtc", err)
			}
		}
		if dims["ebs"] && ebsRegions[region] {
			if m, err := ebsMonthlyPerGB(ctx, bc, region); err == nil {
				for k, v := range m {
					rp.EBSMonthlyPerGB[k] = v
				}
			} else {
				fail("ebs", err)
			}
		}
		file.Regions[region] = rp
		t.Logf("%s: done", region)
	}
	for _, w := range takeAmbiguityWarnings() {
		t.Log(w)
	}
	if err := cost.WriteCatalogFile(path, file); err != nil {
		t.Fatal(err)
	}
}
