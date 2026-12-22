package pricing

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
)

// regionFetcher fetches one region's prices starting from base (fetchRegion
// in production; a stub in tests). It returns the prices, the warnings, and
// the JSON names of the per-key tables it couldn't fetch and copied from
// base instead (restoreEmptyMaps).
type regionFetcher func(ctx context.Context, region string, base cost.RegionalPrices) (cost.RegionalPrices, []string, []string)

// maxFetchPasses is how many times a region with a transient-looking
// failure is fetched in one run.
const maxFetchPasses = 3

// retryBackoffUnit is the pause before retry pass n: (n-1) units. A
// variable so tests can shorten it.
var retryBackoffUnit = 20 * time.Second

// fetchRegionsWithRetry fetches every region into catalog, then re-fetches
// the regions whose warnings look transient (hasRetriableWarning), up to
// maxFetchPasses passes in all, pausing before each retry to let whatever
// caused the failures (a dropped connection, a non-200 bulk download)
// subside. It returns the warnings left at the end.
//
// A retry never loses what an earlier pass of this run fetched. fetchRegion
// rebuilds every per-key table from scratch (so a price AWS stopped
// publishing doesn't survive from an old catalog), which on a retry pass
// would also throw away the previous pass's fresh rows; keepEarlierPassKeys
// puts back any key the retry didn't get, from tables an earlier pass of
// this run really fetched. A table that was only carried over from the old
// catalog (its download failed) is never merged that way: its old rows are
// exactly what the rebuild exists to drop. Found 2026-12-20: the generate
// time limit expired during pass 3 while us-east-1, us-east-2, us-west-2 and
// ap-northeast-1 were being re-fetched, and the complete results of passes
// 1 and 2 were replaced by pass 3's partial ones — c7i.large and ~130 other
// types disappeared from us-east-1 and the catalog was published.
//
// Running out of time (ctx done) at any point is an error, and nothing is
// written: a region cut in the middle of a pass, or one left with a
// transient failure the retry didn't get to fix, has gaps nobody would see.
// The previous catalog stays live instead. The warnings are still returned
// with the error (each region's latest), so the run can be diagnosed.
// Keeping a cut retry pass was considered (passes are merged, so it holds
// at least what the earlier passes got) and rejected: the regions it was
// re-fetching still have the gap it was meant to fill, small enough to pass
// catalog-shrink-check.py, and nothing would point at it. With permanent
// failures no longer retried, a run is one ~50-minute pass plus short
// retries of the few regions with a transient error; reaching the 150-minute
// limit means something is wrong, and a failed run is the signal for it.
func fetchRegionsWithRetry(ctx context.Context, regions []string, catalog map[string]cost.RegionalPrices, fetch regionFetcher, onProgress func(string)) ([]string, error) {
	progress := func(line string) {
		if onProgress != nil {
			onProgress(line)
		}
	}
	lastWarnings := map[string][]string{}
	outOfTime := func(pass int) ([]string, error) {
		names := make([]string, 0, len(lastWarnings))
		for region := range lastWarnings {
			names = append(names, region)
		}
		sort.Strings(names)
		var all []string
		for _, region := range names {
			all = append(all, lastWarnings[region]...)
		}
		return all, fmt.Errorf("ran out of time during pass %d of %d (%w); a partial catalog is never written", pass, maxFetchPasses, ctx.Err())
	}
	// oldTables[region] = the per-key tables catalog[region] still holds
	// from the catalog file this run started from (never fetched this run).
	// Before pass 1 that is every table, so nothing is merged in pass 1.
	oldTables := map[string]map[string]bool{}
	regionsToFetch := regions
	var finalWarnings []string

	for pass := 1; pass <= maxFetchPasses; pass++ {
		if pass > 1 {
			backoff := time.Duration(pass-1) * retryBackoffUnit
			progress(fmt.Sprintf("retrying %d region(s) with errors in %s (attempt %d/%d)...", len(regionsToFetch), backoff, pass, maxFetchPasses))
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return outOfTime(pass)
			}
		}

		type regionResult struct {
			region   string
			prices   cost.RegionalPrices
			warnings []string
			old      map[string]bool
		}
		results := make(chan regionResult, len(regionsToFetch))
		var wg sync.WaitGroup
		for _, region := range regionsToFetch {
			// Read here, not in the goroutine: the loop below writes
			// catalog and oldTables as regions finish, and a map read
			// concurrent with a write is a data race (a fatal "concurrent
			// map read and map write" at worst). The pass loop had it since
			// it was written; the race detector found it in retry_test.go.
			base := newRegionDefaults(catalog[region])
			wasOld := oldTables[region]
			wg.Add(1)
			go func(region string, base cost.RegionalPrices, wasOld map[string]bool) {
				defer wg.Done()
				prices, warnings, restored := fetch(ctx, region, base)
				old := map[string]bool{}
				for _, table := range restored {
					// Restored from base: old only if base's copy was old.
					if pass == 1 || wasOld[table] {
						old[table] = true
					}
				}
				if pass > 1 {
					keepEarlierPassKeys(&prices, base, wasOld)
					// fetchRegion derived the fallback rates (resource_hourly
					// "rds" from the smallest RDS class, s3_bucket, ...) from
					// this pass's tables alone; derive them again from the
					// merged ones so the two agree.
					fetchFallbackResourceHourly(&prices)
				}
				results <- regionResult{region: region, prices: prices, warnings: warnings, old: old}
			}(region, base, wasOld)
		}
		go func() {
			wg.Wait()
			close(results)
		}()

		var stillFailing []string
		for r := range results {
			// Merged as each region finishes: it is the base of this
			// region's next pass, if it needs one.
			catalog[r.region] = r.prices
			oldTables[r.region] = r.old
			lastWarnings[r.region] = r.warnings
			if len(r.warnings) > 0 {
				progress(fmt.Sprintf("%s: done (%d warnings)", r.region, len(r.warnings)))
			} else {
				progress(fmt.Sprintf("%s: done", r.region))
			}
			if len(r.warnings) == 0 {
				continue
			}
			// Only warnings that could be transient are worth another pass;
			// a type AWS doesn't sell in this region never will be.
			if pass < maxFetchPasses && hasRetriableWarning(r.warnings) {
				stillFailing = append(stillFailing, r.region)
				continue
			}
			finalWarnings = append(finalWarnings, r.warnings...)
		}

		if ctx.Err() != nil {
			return outOfTime(pass)
		}
		if len(stillFailing) == 0 {
			break
		}
		regionsToFetch = stillFailing
	}
	return finalWarnings, nil
}

// keepEarlierPassKeys adds to out every per-key table entry earlier has and
// out lacks (nested maps merged the same way), leaving out's own values as
// they are. earlier is this run's previous pass for the region; skip names
// (by JSON name) its tables that were carried over from the old catalog
// instead of fetched, which are left alone so a row AWS withdrew can't come
// back. sharedRateMaps aren't rebuilt per pass (fetchRegion carries them
// over from its base), so they're left alone too.
func keepEarlierPassKeys(out *cost.RegionalPrices, earlier cost.RegionalPrices, skip map[string]bool) {
	ov, ev := reflect.ValueOf(out).Elem(), reflect.ValueOf(earlier)
	for i := 0; i < ov.NumField(); i++ {
		f, field := ov.Field(i), ov.Type().Field(i)
		if f.Kind() != reflect.Map || sharedRateMaps[field.Name] || ev.Field(i).Len() == 0 {
			continue
		}
		if skip[strings.Split(field.Tag.Get("json"), ",")[0]] {
			continue
		}
		if f.IsNil() {
			f.Set(reflect.MakeMap(f.Type()))
		}
		mergeMissingKeys(f, ev.Field(i))
	}
}

func mergeMissingKeys(dst, src reflect.Value) {
	for _, k := range src.MapKeys() {
		sv, dv := src.MapIndex(k), dst.MapIndex(k)
		switch {
		case !dv.IsValid(), dv.Kind() == reflect.Map && dv.IsNil():
			dst.SetMapIndex(k, deepCopyValue(sv))
		case dv.Kind() == reflect.Map:
			mergeMissingKeys(dv, sv)
		}
	}
}
