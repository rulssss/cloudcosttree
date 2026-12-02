package pricing

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// DefaultConcurrency bounds how many regions' bulk-file fetches this package
// keeps in flight at once. Every service — including EC2, as of this
// session — is fetched from AWS's public, unauthenticated Price List Bulk
// API (bulk.go), which has no per-account rate limit the way the old
// pricing:GetProducts Query API did, so this is a plain concurrency/
// bandwidth cap rather than a throttling workaround. EC2's own bulk file is
// the one exception that additionally serializes across regions regardless
// of this setting — see ec2BulkGate's doc comment.
const DefaultConcurrency = 6

// bulkHTTPTimeout bounds a single bulk-file download. http.DefaultClient
// (this package's previous HTTP client) has no Timeout at all -- a single
// stalled connection (a network hiccup on the fetching machine's path to
// AWS, more likely on an ephemeral CI runner than a stable home/office
// connection) could hang the request indefinitely with zero visibility:
// no error, no retry (limiter.do below is a concurrency gate, not a
// retrier), nothing in the log — confirmed as the likely cause of two
// 2026-08-21 CI runs of update-prices.yml that sat silently at "Generating
// price catalog..." for 9 and 20 minutes respectively before being killed
// (SIGTERM, exit 143) by something outside this program's control, with no
// corresponding slowness in an equivalent local run. 5 minutes is generous
// enough for even AmazonEC2's bulk file (hundreds of MB) on a slow
// connection, while guaranteeing a single bad request fails fast and
// visibly instead of hanging until an external, unexplained kill.
const bulkHTTPTimeout = 5 * time.Minute

// defaultBulkHTTPClient is the *http.Client every bulk fetch uses instead of
// http.DefaultClient -- see bulkHTTPTimeout's doc comment. Satisfies the
// bulkHTTPClient interface (bulk.go) the same way http.DefaultClient did.
var defaultBulkHTTPClient = &http.Client{Timeout: bulkHTTPTimeout}

// UpdateOptions configures UpdateCatalog. Zero-value fields fall back to
// sensible defaults (see UpdateCatalog).
type UpdateOptions struct {
	// OutputPath is where the refreshed catalog is written (usually
	// data/prices.json). Required.
	OutputPath string

	// Regions limits the run to these region codes. Defaults to DefaultRegions.
	Regions []string

	// EC2InstanceTypes/RDSInstanceClasses limit which types/classes get
	// priced. Default to DefaultEC2InstanceTypes/DefaultRDSInstanceClasses.
	EC2InstanceTypes   []string
	RDSInstanceClasses []string

	// Concurrency bounds concurrent AWS API calls. Defaults to DefaultConcurrency.
	Concurrency int

	// OnProgress, if set, is called once per region as it finishes (in
	// completion order, not Regions order) with a one-line human-readable
	// status — for a CLI to print progress against.
	OnProgress func(line string)
}

// UpdateResult summarizes a successful UpdateCatalog run.
type UpdateResult struct {
	RegionCount          int
	EC2InstanceTypeCount int
	LastUpdated          time.Time
	// Warnings collects non-fatal per-dimension fetch failures (e.g. an
	// instance type not sold in some region): the run still succeeds and
	// writes a catalog, carrying over that dimension's previous value.
	Warnings []string
}

// UpdateCatalog fetches current AWS on-demand prices from the Price List
// Bulk API and writes them to opts.OutputPath, merged with whatever that
// file already had (see fetchRegion for exactly which fields get
// overwritten vs. carried over). It's the implementation behind the
// internal "generate-prices" command — needs no AWS account/credentials of
// its own, unlike its old Query API-based implementation.
//
// This never mutates opts.OutputPath until every region has been fetched
// and the new file is fully assembled (WriteCatalogFile writes to a temp
// file and renames it into place) — a failed or interrupted run leaves the
// previous catalog exactly as it was, consistent with this tool's
// offline-first design.
func UpdateCatalog(ctx context.Context, opts UpdateOptions) (UpdateResult, error) {
	if opts.OutputPath == "" {
		return UpdateResult{}, fmt.Errorf("OutputPath is required")
	}
	regions := opts.Regions
	if len(regions) == 0 {
		regions = DefaultRegions
	}
	ec2Types := opts.EC2InstanceTypes
	if len(ec2Types) == 0 {
		ec2Types = DefaultEC2InstanceTypes
	}
	rdsClasses := opts.RDSInstanceClasses
	if len(rdsClasses) == 0 {
		rdsClasses = DefaultRDSInstanceClasses
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}

	// bulkIndexes is shared across every region's *bulkClient below (see
	// bulkIndexCache's doc comment) — each of the 63 services' region_index.json
	// only needs fetching once per run, not once per region. ec2Gate is
	// likewise run-wide/shared (see ec2BulkGate's doc comment) — it's the
	// one service whose bulk file is large enough to need serializing
	// across regions rather than fetching all DefaultConcurrency regions'
	// copies at once.
	bulkIndexes := newBulkIndexCache()
	ec2Gate := newEC2BulkGate()

	existing, err := cost.LoadCatalogFile(opts.OutputPath)
	if err != nil {
		// No usable existing catalog (missing or corrupt): start from an
		// empty one rather than failing — this run's whole point is to
		// (re)create data/prices.json.
		existing = cost.PriceCatalogFile{}
	}
	if existing.Regions == nil {
		existing.Regions = map[string]cost.RegionalPrices{}
	}

	// Only regions AWS actually publishes prices for. me-central-2 was in
	// DefaultRegions with no AmazonEC2 price list (404), so every run wrote
	// a near-empty region whose defaults were $0: "(free)" for anything
	// deployed there. A region dropped here is removed from the catalog
	// (the tool then reports it as not in the catalog); a region AWS
	// publishes that DefaultRegions lacks is reported so it gets added.
	var regionWarnings []string
	if len(opts.Regions) == 0 {
		var dropped []string
		regions, dropped, regionWarnings = filterPublishedRegions(ctx, bulkIndexes, regions)
		for _, r := range dropped {
			delete(existing.Regions, r)
		}
	}

	fOpts := fetchOptions{EC2InstanceTypes: ec2Types, RDSInstanceClasses: rdsClasses}
	l := &limiter{sem: make(chan struct{}, concurrency)}

	// Heartbeat: OnProgress otherwise only fires once a whole region
	// finishes (fetchRegion covers ~60 dimensions per region, dominated by
	// the serialized, memory-heavy EC2 bulk fetch -- see ec2BulkGate's doc
	// comment), which can leave a long real stretch with zero output even
	// on a healthy run. Added after two 2026-08-21 CI runs of
	// update-prices.yml sat completely silent for 18-20 minutes before
	// being killed, with no equivalent slowness locally -- this doesn't fix
	// that, but the next occurrence will show real elapsed-time/memory
	// numbers building up to it instead of nothing at all.
	if opts.OnProgress != nil {
		heartbeatStart := time.Now()
		heartbeatDone := make(chan struct{})
		defer close(heartbeatDone)
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-heartbeatDone:
					return
				case <-ticker.C:
					var m runtime.MemStats
					runtime.ReadMemStats(&m)
					opts.OnProgress(fmt.Sprintf("... still running (%s elapsed, heap=%dMB, sys=%dMB)",
						time.Since(heartbeatStart).Round(time.Second), m.HeapAlloc>>20, m.Sys>>20))
				}
			}
		}()
	}

	// A region with any warnings had at least one dimension come back
	// unrefreshed (still whatever base already had — the old value, on a
	// from-scratch run). Rather than accept that, re-fetch just the
	// still-failing regions up to maxPasses times, pausing first to let
	// whatever triggered the failures (a transient network error or non-200
	// response fetching a bulk file — see bulkGet, bulk.go) subside. Each
	// pass starts from the previous pass's result, so a field that already
	// succeeded is never re-fetched or lost — only what's still missing
	// gets retried.
	const maxPasses = 3

	regionsToFetch := regions
	var finalWarnings []string

	for pass := 1; pass <= maxPasses; pass++ {
		if pass > 1 {
			backoff := time.Duration(pass-1) * 20 * time.Second
			if opts.OnProgress != nil {
				opts.OnProgress(fmt.Sprintf("retrying %d region(s) with errors in %s (attempt %d/%d)...", len(regionsToFetch), backoff, pass, maxPasses))
			}
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return UpdateResult{}, ctx.Err()
			}
		}

		type regionResult struct {
			region   string
			prices   cost.RegionalPrices
			warnings []string
		}

		results := make(chan regionResult, len(regionsToFetch))
		var wg sync.WaitGroup
		for _, region := range regionsToFetch {
			wg.Add(1)
			go func(region string) {
				defer wg.Done()
				base := newRegionDefaults(existing.Regions[region])
				// One *bulkClient per region: its file cache (unlike
				// bulkIndexes/ec2Gate) is only ever useful within a single
				// region's fetch, so there's no reason to share it across
				// goroutines (see bulkClient's doc comment).
				bc := newBulkClient(defaultBulkHTTPClient, bulkIndexes, ec2Gate)
				prices, warnings := fetchRegion(ctx, bc, l, region, base, fOpts)
				results <- regionResult{region: region, prices: prices, warnings: warnings}
			}(region)
		}
		go func() {
			wg.Wait()
			close(results)
		}()

		var stillFailing []string
		for r := range results {
			// Merge immediately (not just at the very end): whatever
			// succeeded this pass is kept as-is even if a later pass or a
			// different region still fails, and becomes the new base for
			// this region if it needs another retry pass.
			existing.Regions[r.region] = r.prices
			if opts.OnProgress != nil {
				if len(r.warnings) > 0 {
					opts.OnProgress(fmt.Sprintf("%s: done (%d warnings)", r.region, len(r.warnings)))
				} else {
					opts.OnProgress(fmt.Sprintf("%s: done", r.region))
				}
			}
			if len(r.warnings) == 0 {
				continue
			}
			// A region whose only warnings are "this SKU genuinely doesn't
			// exist here" (a small region not selling some instance
			// type/class) will never succeed no matter how many times it's
			// retried — only queue it for another pass if at least one
			// warning looks like it could have been transient (throttling,
			// a dropped connection, ...), and only while passes remain.
			if pass < maxPasses && hasRetriableWarning(r.warnings) {
				stillFailing = append(stillFailing, r.region)
				continue
			}
			finalWarnings = append(finalWarnings, r.warnings...)
		}

		if len(stillFailing) == 0 {
			break
		}
		regionsToFetch = stillFailing
	}
	allWarnings := append(regionWarnings, finalWarnings...)
	allWarnings = append(allWarnings, takeAmbiguityWarnings()...)

	now := time.Now().UTC()
	baseline, hasBaseline := existing.Regions["us-east-1"]
	if hasBaseline {
		existing.EC2Hourly = baseline.EC2Hourly
		existing.EBSMonthlyPerGB = baseline.EBSMonthlyPerGB
		existing.S3MonthlyPerGB = baseline.S3MonthlyPerGB
		existing.EFSMonthlyPerGB = baseline.EFSMonthlyPerGB
		existing.ResourceHourly = baseline.ResourceHourly
	}
	// RegionsIncluded reflects every region now present in the file (which,
	// for a scoped "-regions ..." run, includes ones untouched by this run)
	// — not just the set this run fetched.
	regionsIncluded := make([]string, 0, len(existing.Regions))
	for region := range existing.Regions {
		regionsIncluded = append(regionsIncluded, region)
	}
	sort.Strings(regionsIncluded)

	existing.Metadata = cost.PriceCatalogMetadata{
		Region:                 "us-east-1",
		Currency:               "USD",
		PricingModel:           "on-demand-linux",
		Updated:                now.Format("2006-01-02"),
		LastUpdated:            now.Format(time.RFC3339),
		Source:                 "aws-price-list-api",
		RegionsIncluded:        regionsIncluded,
		SpecialRegionsExcluded: SpecialRegionsExcluded,
	}

	if err := cost.WriteCatalogFile(opts.OutputPath, existing); err != nil {
		return UpdateResult{}, err
	}

	return UpdateResult{
		RegionCount:          len(regions),
		EC2InstanceTypeCount: len(ec2Types),
		LastUpdated:          now,
		Warnings:             allWarnings,
	}, nil
}

// hasRetriableWarning reports whether at least one of warnings looks like
// it could have been transient (throttling, a dropped connection, a
// context timeout) rather than "this SKU genuinely doesn't exist in this
// region" — every not-found error in this package's fetchers phrases it as
// "... not found ..." (see e.g. ec2LinuxPrice, findProduct's callers), so
// a warning missing that phrase is assumed retriable.
func hasRetriableWarning(warnings []string) bool {
	for _, w := range warnings {
		if !strings.Contains(w, "not found") {
			return true
		}
	}
	return false
}

// newRegionDefaults returns existing as a fetch base, or a RegionalPrices
// with initialized (non-nil) maps if this region has no prior entry.
func newRegionDefaults(existing cost.RegionalPrices) cost.RegionalPrices {
	if existing.EC2Hourly == nil {
		existing.EC2Hourly = map[string]float64{}
	}
	if existing.EC2DedicatedHourly == nil {
		existing.EC2DedicatedHourly = map[string]float64{}
	}
	if existing.EBSMonthlyPerGB == nil {
		existing.EBSMonthlyPerGB = map[string]float64{}
	}
	if existing.S3MonthlyPerGB == nil {
		existing.S3MonthlyPerGB = map[string]float64{}
	}
	if existing.EFSMonthlyPerGB == nil {
		existing.EFSMonthlyPerGB = map[string]float64{}
	}
	if existing.ResourceHourly == nil {
		existing.ResourceHourly = map[string]float64{}
	}
	if existing.RDSInstanceHourly == nil {
		existing.RDSInstanceHourly = map[string]float64{}
	}
	if existing.LightsailBundleMonthly == nil {
		existing.LightsailBundleMonthly = map[string]float64{}
	}
	if existing.LightsailWindowsBundleMonthly == nil {
		existing.LightsailWindowsBundleMonthly = map[string]float64{}
	}
	if existing.BackupVaultWarmStorageGBMonthly == nil {
		existing.BackupVaultWarmStorageGBMonthly = map[string]float64{}
	}
	if existing.BackupVaultColdStorageGBMonthly == nil {
		existing.BackupVaultColdStorageGBMonthly = map[string]float64{}
	}
	if existing.LightsailDatabaseBundleMonthly == nil {
		existing.LightsailDatabaseBundleMonthly = map[string]float64{}
	}
	if existing.WorkspacesAlwaysOnMonthly == nil {
		existing.WorkspacesAlwaysOnMonthly = map[string]float64{}
	}
	if existing.WorkspacesAutoStopBaseMonthly == nil {
		existing.WorkspacesAutoStopBaseMonthly = map[string]float64{}
	}
	if existing.CodeBuildFleetGeneralHourly == nil {
		existing.CodeBuildFleetGeneralHourly = map[string]float64{}
	}
	if existing.CodeBuildFleetCustomInstanceHourly == nil {
		existing.CodeBuildFleetCustomInstanceHourly = map[string]float64{}
	}
	if existing.CodeBuildFleetAttributeBasedHourly == nil {
		existing.CodeBuildFleetAttributeBasedHourly = map[string]float64{}
	}
	if existing.SageMakerAppInstanceHourly == nil {
		existing.SageMakerAppInstanceHourly = map[string]float64{}
	}
	if existing.MediaLiveInputHourly == nil {
		existing.MediaLiveInputHourly = map[string]float64{}
	}
	if existing.MediaLiveOutputHourly == nil {
		existing.MediaLiveOutputHourly = map[string]float64{}
	}
	if existing.DAXNodeHourly == nil {
		existing.DAXNodeHourly = map[string]float64{}
	}
	if existing.MQBrokerHourlyByEngine == nil {
		existing.MQBrokerHourlyByEngine = map[string]map[string]float64{}
	}
	if existing.DirectoryServiceHourly == nil {
		existing.DirectoryServiceHourly = map[string]float64{}
	}
	if existing.SageMakerNotebookHourly == nil {
		existing.SageMakerNotebookHourly = map[string]float64{}
	}
	if existing.SageMakerEndpointHourly == nil {
		existing.SageMakerEndpointHourly = map[string]float64{}
	}
	if existing.CloudSearchInstanceHourly == nil {
		existing.CloudSearchInstanceHourly = map[string]float64{}
	}
	if existing.FinSpaceKxNodeHourly == nil {
		existing.FinSpaceKxNodeHourly = map[string]float64{}
	}
	if existing.LightsailContainerServicePowerHourly == nil {
		existing.LightsailContainerServicePowerHourly = map[string]float64{}
	}
	if existing.AppStreamImageBuilderInstanceHourly == nil {
		existing.AppStreamImageBuilderInstanceHourly = map[string]float64{}
	}
	if existing.APIGatewayStageCacheHourly == nil {
		existing.APIGatewayStageCacheHourly = map[string]float64{}
	}
	if existing.DirectConnectPortHourly == nil {
		existing.DirectConnectPortHourly = map[string]float64{}
	}
	if existing.MWAAComponentHourly == nil {
		existing.MWAAComponentHourly = map[string]float64{}
	}
	if existing.TimestreamInfluxDBInstanceHourly == nil {
		existing.TimestreamInfluxDBInstanceHourly = map[string]float64{}
	}
	if existing.TimestreamInfluxDBInstanceMultiAZHourly == nil {
		existing.TimestreamInfluxDBInstanceMultiAZHourly = map[string]float64{}
	}
	if existing.KendraIndexEditionHourly == nil {
		existing.KendraIndexEditionHourly = map[string]float64{}
	}
	if existing.KendraCapacityUnitHourly == nil {
		existing.KendraCapacityUnitHourly = map[string]float64{}
	}
	if existing.TimestreamInfluxDBStorageGBMonthly == nil {
		existing.TimestreamInfluxDBStorageGBMonthly = map[string]float64{}
	}
	if existing.EMRInstanceTypeHourly == nil {
		existing.EMRInstanceTypeHourly = map[string]float64{}
	}
	if existing.MemoryDBNodeEngineHourly == nil {
		existing.MemoryDBNodeEngineHourly = map[string]float64{}
	}
	if existing.MemoryDBNodeEngineReservedHourly == nil {
		existing.MemoryDBNodeEngineReservedHourly = map[string]float64{}
	}
	if existing.ManagedBlockchainNodeHourly == nil {
		existing.ManagedBlockchainNodeHourly = map[string]float64{}
	}
	if existing.GameLiftInstanceHourly == nil {
		existing.GameLiftInstanceHourly = map[string]float64{}
	}
	if existing.DMSInstanceHourly == nil {
		existing.DMSInstanceHourly = map[string]float64{}
	}
	if existing.DMSInstanceMultiAZHourly == nil {
		existing.DMSInstanceMultiAZHourly = map[string]float64{}
	}
	if existing.AppStreamFleetInstanceHourly == nil {
		existing.AppStreamFleetInstanceHourly = map[string]float64{}
	}
	if existing.EC2DedicatedHostFamilyHourly == nil {
		existing.EC2DedicatedHostFamilyHourly = map[string]float64{}
	}
	if existing.QBusinessIndexEditionHourly == nil {
		existing.QBusinessIndexEditionHourly = map[string]float64{}
	}
	if existing.DynamoTableClassMultiplier == nil {
		existing.DynamoTableClassMultiplier = map[string]float64{
			"standard": 1.0,
			// Standard-IA trades cheaper storage for pricier throughput: the
			// real AmazonDynamoDB bulk rates are IA-WriteCapacityUnit-Hrs
			// $0.00081 vs WriteCapacityUnit-Hrs $0.00065 (1.246x) and
			// IA-ReadCapacityUnit-Hrs $0.00016 vs $0.00013 (1.231x). This
			// multiplier scales provisioned RCU/WCU/GSI/replica throughput
			// (pkg/cost.HourlyRate's dynamodb_table case), so 1.25 tracks the
			// write dimension (the dominant term — WCU is 5x RCU per unit)
			// and is within ~2% on reads. The old 0.6 was a ~2x undercharge,
			// most likely a storage ratio (IA storage $0.10 vs $0.25 =
			// 0.4x-ish) mistakenly applied to throughput.
			"standard-infrequent-access": 1.25,
		}
	}
	if existing.OSHourlyMultiplier == nil {
		existing.OSHourlyMultiplier = map[string]float64{"linux": 1}
	}
	if existing.LCUHourlyRate == nil {
		existing.LCUHourlyRate = map[string]float64{}
	}
	return existing
}

// limiter bounds how many goroutines can be inside do's fn concurrently —
// the mechanism DefaultConcurrency/UpdateOptions.Concurrency controls.
type limiter struct {
	sem chan struct{}
}

func (l *limiter) do(ctx context.Context, fn func() error) error {
	select {
	case l.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-l.sem }()
	return fn()
}

// filterPublishedRegions keeps the regions AmazonEC2's region_index.json
// lists (every priced resource here needs at least that service), returns
// the ones it doesn't as dropped, and warns about published commercial
// regions missing from the list. If the index can't be read, nothing is
// dropped (a network problem must not delete regions).
func filterPublishedRegions(ctx context.Context, indexes *bulkIndexCache, regions []string) (kept, dropped, warnings []string) {
	idx, err := indexes.get(ctx, defaultBulkHTTPClient, "AmazonEC2")
	if err != nil {
		return regions, nil, []string{fmt.Sprintf("region list not checked against AWS: %v", err)}
	}
	listed := map[string]bool{}
	for _, r := range regions {
		listed[r] = true
		if _, ok := idx.Regions[r]; ok {
			kept = append(kept, r)
			continue
		}
		dropped = append(dropped, r)
		warnings = append(warnings, fmt.Sprintf("%s: AWS publishes no AmazonEC2 price list for this region; skipped and removed from the catalog", r))
	}
	excluded := map[string]bool{}
	for _, r := range SpecialRegionsExcluded {
		excluded[r] = true
	}
	var extra []string
	for r := range idx.Regions {
		if !listed[r] && !excluded[r] && commercialRegionCode(r) {
			extra = append(extra, r)
		}
	}
	sort.Strings(extra)
	for _, r := range extra {
		warnings = append(warnings, fmt.Sprintf("%s: AWS publishes prices for this region but it isn't in DefaultRegions (pkg/pricing/regions.go)", r))
	}
	return kept, dropped, warnings
}

// commercialRegionCode reports whether r looks like a commercial region
// code ("eu-west-1"), not a pseudo-region such as "aws-other", a Local
// Zone ("us-east-1-bos-1") or a GovCloud/China one.
func commercialRegionCode(r string) bool {
	parts := strings.Split(r, "-")
	if len(parts) != 3 || strings.HasPrefix(r, "us-gov-") || strings.HasPrefix(r, "cn-") {
		return false
	}
	for _, c := range parts[2] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
