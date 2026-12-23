package pricing

import (
	"context"
	"fmt"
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
// 2026-12-02 for Direct Connect facility prices, S3 RTC and DynamoDB
// (Standard-IA rates, table storage). Pick the dimensions with
// CCT_REFETCH_DIMENSIONS (comma-separated): acm_export (exportable public
// certificate fees), network_firewall, gamelift,
// lambda, emr, backup, rds_vcpu, direct_connect, s3_rtc, dynamodb,
// ec2_reserved (rebuilt from scratch for every on-demand type, so rates AWS
// no longer publishes go away), derived (recomputes the values built from
// other catalog rates, such as assumed-volume ones, without AWS),
// usage_tiers (per-unit volume ladders, usageTierSpecs), per_unit (rates
// of declared usage, usagePerUnitRateSpecs), msk_express_ingest (only the
// two MSK Express data-written rates), msk_brokers (rebuilt from
// scratch), neptune_analytics (price per graph size),
// opensearch_extended_support (per-type surcharge + instance rates rebuilt
// from the ESInstance rows only), aurora_instances (one table per engine),
// amplify (Amplify Hosting rates), db_extended_support (RDS / Aurora per
// vCPU / ACU and ElastiCache per node), and ebs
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
		if dims["acm_export"] {
			for key, fetch := range map[string]func(context.Context, *bulkClient, string) (float64, error){
				"acm_certificate_export_standard": acmExportableCertificateStandardDomainMonthly,
				"acm_certificate_export_wildcard": acmExportableCertificateWildcardDomainMonthly,
			} {
				if p, err := fetch(ctx, bc, region); err == nil {
					rp.ResourceHourly[key] = monthlyToHourly(p)
				} else {
					fail(key, err)
				}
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
		if dims["ec2_reserved"] {
			fresh := map[string]float64{}
			for instanceType := range rp.EC2Hourly {
				if p, err := ec2LinuxReservedPrice(ctx, bc, region, instanceType); err == nil {
					fresh[instanceType] = p
				}
			}
			if len(fresh) > 0 {
				for k := range rp.EC2ReservedHourly {
					if _, ok := fresh[k]; !ok {
						t.Logf("%s: ec2 reserved %s: AWS no longer publishes it, removed", region, k)
					}
				}
				rp.EC2ReservedHourly = fresh
			} else {
				fail("ec2 reserved", fmt.Errorf("nothing fetched, previous prices kept"))
			}
		}
		if dims["usage_tiers"] {
			tiers := map[string][]cost.DataTransferTier{}
			for _, spec := range usageTierSpecs {
				ladder, err := usageRateTiers(ctx, bc, region, spec)
				if err != nil {
					fail(spec.key+" tiers", err)
					continue
				}
				if ladder != nil {
					tiers[spec.key] = ladder
				}
			}
			rp.UsageRateTiers = tiers
		}
		if dims["neptune_analytics"] {
			if fresh, err := neptuneAnalyticsGraphHourlyPrices(ctx, bc, region); err == nil {
				rp.NeptuneAnalyticsGraphHourly = fresh
			} else {
				rp.NeptuneAnalyticsGraphHourly = nil
				fail("neptune analytics sizes", err)
			}
		}
		if dims["opensearch_extended_support"] {
			if fresh, err := openSearchExtendedSupportHourlyPrices(ctx, bc, region); err == nil {
				rp.OpenSearchExtendedSupportHourly = fresh
			} else {
				rp.OpenSearchExtendedSupportHourly = nil
				fail("opensearch extended support", err)
			}
			if fresh, err := openSearchInstanceHourlyPrices(ctx, bc, region); err == nil {
				rp.OpenSearchInstanceHourly = fresh
			} else {
				fail("opensearch instances", err)
			}
		}
		if dims["aurora_instances"] {
			if std, iopt, pgStd, pgIopt, err := auroraInstancePrices(ctx, bc, region); err == nil {
				rp.AuroraInstanceHourly, rp.AuroraInstanceHourlyIOOptimized = std, iopt
				rp.AuroraPostgreSQLInstanceHourly, rp.AuroraPostgreSQLInstanceHourlyIOOptimized = pgStd, pgIopt
			} else {
				fail("aurora instances", err)
			}
			if my, pg, err := auroraInstanceReservedPrices(ctx, bc, region); err == nil {
				rp.AuroraInstanceReservedHourly, rp.AuroraPostgreSQLInstanceReservedHourly = my, pg
			} else {
				rp.AuroraInstanceReservedHourly, rp.AuroraPostgreSQLInstanceReservedHourly = nil, nil
				fail("aurora reserved", err)
			}
		}
		if dims["db_extended_support"] {
			if fresh, err := rdsExtendedSupportHourlyPrices(ctx, bc, region); err == nil {
				rp.RDSExtendedSupportHourly = fresh
			} else {
				rp.RDSExtendedSupportHourly = nil
				fail("rds extended support", err)
			}
			if fresh, err := elastiCacheExtendedSupportHourlyPrices(ctx, bc, region); err == nil {
				rp.ElastiCacheExtendedSupportHourly = fresh
			} else {
				rp.ElastiCacheExtendedSupportHourly = nil
				fail("elasticache extended support", err)
			}
		}
		if dims["route53_nonaws"] {
			for key, fetch := range map[string]func(context.Context, *bulkClient, string) (float64, error){
				"route53_health_check_nonaws":        route53NonAWSHealthCheckMonthly,
				"route53_health_check_option_nonaws": route53NonAWSHealthCheckOptionMonthly,
			} {
				if monthly, err := fetch(ctx, bc, region); err == nil {
					rp.ResourceHourly[key] = monthly / cost.HoursPerMonth
				} else {
					fail(key, err)
				}
			}
		}
		if dims["msk_express_ingest"] {
			// Only the two MSK Express data-written keys (one row per
			// broker family, see usagePerUnitRateSpecs).
			for _, spec := range usagePerUnitRateSpecs {
				if spec.key != "msk_express_ingest" && spec.key != "msk_express_ingest_m8g" {
					continue
				}
				rate, err := usagePerUnitRate(ctx, bc, region, spec.service, spec.usageType, spec.operation)
				if err != nil {
					delete(rp.UsageBasedPerUnitRates, spec.key)
					fail(spec.key, err)
					continue
				}
				if rp.UsageBasedPerUnitRates == nil {
					rp.UsageBasedPerUnitRates = map[string]float64{}
				}
				rp.UsageBasedPerUnitRates[spec.key] = rate
			}
		}
		if dims["msk_brokers"] {
			if fresh, err := mskBrokerInstanceHourlyPrices(ctx, bc, region); err == nil {
				rp.MSKBrokerInstanceHourly = fresh
			} else {
				fail("msk brokers", err)
			}
		}
		if dims["per_unit"] {
			for _, spec := range usagePerUnitRateSpecs {
				rate, err := usagePerUnitRate(ctx, bc, region, spec.service, spec.usageType, spec.operation)
				if err != nil {
					delete(rp.UsageBasedPerUnitRates, spec.key)
					fail(spec.key, err)
					continue
				}
				if rp.UsageBasedPerUnitRates == nil {
					rp.UsageBasedPerUnitRates = map[string]float64{}
				}
				rp.UsageBasedPerUnitRates[spec.key] = rate
			}
		}
		if dims["amplify"] {
			if rates, err := amplifyHostingRates(ctx, bc, region); err == nil {
				if rp.UsageBasedPerUnitRates == nil {
					rp.UsageBasedPerUnitRates = map[string]float64{}
				}
				for k, v := range rates {
					rp.UsageBasedPerUnitRates[k] = v
				}
			} else {
				fail("amplify", err)
			}
		}
		if dims["derived"] {
			fetchFallbackResourceHourly(&rp)
		}
		if dims["dynamodb"] {
			for _, f := range []struct {
				name  string
				fetch func(context.Context, *bulkClient, string) (float64, error)
				dst   *float64
			}{
				{"dynamodb ia rcu", dynamoIARCUPriceMonthly, &rp.DynamoIARCUPricePerUnitMonthly},
				{"dynamodb ia wcu", dynamoIAWCUPriceMonthly, &rp.DynamoIAWCUPricePerUnitMonthly},
				{"dynamodb ia rwcu", dynamoIARWCUPriceMonthly, &rp.DynamoIARWCUPricePerUnitMonthly},
			} {
				if p, err := f.fetch(ctx, bc, region); err == nil {
					*f.dst = p
				} else {
					fail(f.name, err)
				}
			}
			for key, fetch := range map[string]func(context.Context, *bulkClient, string) (float64, error){
				"dynamodb_table_ia": dynamoIAOnDemandReadRequestUnitPrice, "dynamodb_table_ia_write": dynamoIAOnDemandWriteRequestUnitPrice,
			} {
				if p, err := fetch(ctx, bc, region); err == nil {
					rp.UsageBasedPerUnitRates[key] = p
				} else {
					fail(key, err)
				}
			}
			if tiers, err := dynamoStorageTiers(ctx, bc, region); err == nil {
				rp.DynamoStorageTiers = tiers
			} else {
				fail("dynamodb storage", err)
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
	// The top-level block mirrors us-east-1, as UpdateCatalog writes it.
	if baseline, ok := file.Regions["us-east-1"]; ok {
		file.EC2Hourly = baseline.EC2Hourly
		file.EBSMonthlyPerGB = baseline.EBSMonthlyPerGB
		file.S3MonthlyPerGB = baseline.S3MonthlyPerGB
		file.EFSMonthlyPerGB = baseline.EFSMonthlyPerGB
		file.ResourceHourly = baseline.ResourceHourly
	}
	if err := cost.WriteCatalogFile(path, file); err != nil {
		t.Fatal(err)
	}
}
