package cost

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// Kinesis Data Streams bills data kept past the 24 hours included per
// GB-month, in two bands (aws.amazon.com/kinesis/data-streams/pricing and
// the Price List, read 2026-12-02): ON_DEMAND "for data stored beyond 24
// hours, up to seven days" (OnDemand-ExtendedRetention-ByteHrs) and beyond
// seven days (OnDemand-LongTermRetention-ByteHrs); PROVISIONED bills the
// first band per extended shard-hour and only the second per GB-month
// (LongTermRetention-ByteHrs).
const (
	kinesisIncludedHours = 24
	kinesisExtendedUntil = 168 // 7 days
)

// kinesisRetainedBands is the average GB a stream keeps in the 24h-7d band
// (extGB) and past 7 days (longGB). A declared monthly_retained_gb is split
// across the bands in proportion to their hours; otherwise the GB written
// (monthly_gb) gives a steady write rate, kept for each band's hours
// (derived = true, disclosed). known is false when retention exceeds 24h
// but neither figure is declared.
func kinesisRetainedBands(r model.Resource) (extGB, longGB float64, derived, known bool) {
	hours := r.KinesisRetentionHours
	if hours <= kinesisIncludedHours {
		return 0, 0, false, true
	}
	extHours := float64(min(hours, kinesisExtendedUntil) - kinesisIncludedHours)
	longHours := float64(max(hours-kinesisExtendedUntil, 0))
	switch {
	case r.KinesisRetainedGB > 0:
		total := extHours + longHours
		return r.KinesisRetainedGB * extHours / total, r.KinesisRetainedGB * longHours / total, false, true
	case r.MonthlyUsageQuantity > 0:
		perHour := r.MonthlyUsageQuantity / HoursPerMonth
		return perHour * extHours, perHour * longHours, true, true
	case r.DeclaredZeroUsage:
		return 0, 0, false, true
	}
	return 0, 0, false, false
}

// kinesisRetentionNote discloses retention storage that is derived or not
// included, or "" when there is nothing to say.
func kinesisRetentionNote(r model.Resource) string {
	onDemand := strings.EqualFold(r.KinesisStreamMode, "ON_DEMAND")
	billedFrom := kinesisIncludedHours // ON_DEMAND bills both bands per GB
	if !onDemand {
		billedFrom = kinesisExtendedUntil // PROVISIONED: only past 7 days
	}
	if r.KinesisRetentionHours <= billedFrom {
		return ""
	}
	_, _, derived, known := kinesisRetainedBands(r)
	switch {
	case !known:
		return i18n.N("no charge for data kept past %d hours (retention is %d hours): declare monthly_gb (GB written) or monthly_retained_gb in a --usage file", billedFrom, r.KinesisRetentionHours)
	case derived:
		return i18n.N("a steady write rate: the data kept past %d hours is derived from monthly_gb over the %d-hour retention (declare monthly_retained_gb for the real average)", billedFrom, r.KinesisRetentionHours)
	}
	return ""
}
