package cost

import (
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"strconv"
	"strings"
	"time"
)

// OpenSearch Extended Support, as published on the OpenSearch Service
// pricing page (https://aws.amazon.com/opensearch-service/pricing/, section
// "Extended support costs", read 2026-12-02):
//
//   - Elasticsearch 1.5, 2.3, 5.1-5.5, 6.0-6.7, 7.1-7.8, OpenSearch 1.0-1.2
//     and 2.3-2.9, "From November 7, 2026 through November 7, 2027": "the
//     Extended Support charges are equal to your instance pricing for the
//     extension period" — the per-type EnhancedOSExtendedSupport:<type> rows.
//   - Elasticsearch 6.8, 7.9, 7.10, OpenSearch 1.3, 2.11-2.17 and 2.19,
//     "From November 7, 2027 onwards", and Elasticsearch 5.6 "till November
//     7, 2028": a flat fee per Normalized Instance Hour. AWS doesn't publish
//     OpenSearch's normalization factors (only "medium" = 2 in an example),
//     so these stay unpriced and are disclosed.

// osSupportKind is how a domain's engine version is billed on a given date.
type osSupportKind int

const (
	osSupportStandard osSupportKind = iota // no surcharge
	osSupportInstance                      // surcharge = the instance rate
	osSupportNIH                           // per-NIH fee, not priced
	osSupportEnded                         // the published window has ended
)

var (
	osInstanceWindowStart = time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	osInstanceWindowEnd   = time.Date(2027, 11, 7, 0, 0, 0, 0, time.UTC)
	osNIHGroupStart       = time.Date(2027, 11, 7, 0, 0, 0, 0, time.UTC)
	osES56NIHEnd          = time.Date(2028, 11, 7, 0, 0, 0, 0, time.UTC)

	// nowFunc is the clock the Extended Support calendar reads; tests pin it.
	nowFunc = time.Now
)

type engineVersion struct {
	opensearch   bool
	major, minor int
}

// parseEngineVersion reads "OpenSearch_X.Y" / "Elasticsearch_X.Y" (the
// parser normalizes the legacy bare "X.Y"). ok is false for anything else,
// including "" (the latest OpenSearch).
func parseEngineVersion(v string) (engineVersion, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	var ev engineVersion
	switch {
	case strings.HasPrefix(v, "opensearch_"):
		ev.opensearch = true
		v = strings.TrimPrefix(v, "opensearch_")
	case strings.HasPrefix(v, "elasticsearch_"):
		v = strings.TrimPrefix(v, "elasticsearch_")
	default:
		return ev, false
	}
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return ev, false
	}
	var err1, err2 error
	ev.major, err1 = strconv.Atoi(parts[0])
	ev.minor, err2 = strconv.Atoi(parts[1])
	return ev, err1 == nil && err2 == nil
}

func (ev engineVersion) in(opensearch bool, major, minFrom, minTo int) bool {
	return ev.opensearch == opensearch && ev.major == major && ev.minor >= minFrom && ev.minor <= minTo
}

// openSearchSupportKind is how version is billed at now.
func openSearchSupportKind(version string, now time.Time) osSupportKind {
	ev, ok := parseEngineVersion(version)
	if !ok {
		return osSupportStandard
	}
	instanceGroup := ev.in(false, 1, 5, 5) || ev.in(false, 2, 3, 3) || ev.in(false, 5, 1, 5) ||
		ev.in(false, 6, 0, 7) || ev.in(false, 7, 1, 8) || ev.in(true, 1, 0, 2) || ev.in(true, 2, 3, 9)
	nihGroup := ev.in(false, 6, 8, 8) || ev.in(false, 7, 9, 10) || ev.in(true, 1, 3, 3) ||
		ev.in(true, 2, 11, 17) || ev.in(true, 2, 19, 19)
	switch {
	case instanceGroup:
		switch {
		case now.Before(osInstanceWindowStart):
			return osSupportStandard
		case now.Before(osInstanceWindowEnd):
			return osSupportInstance
		default:
			return osSupportEnded
		}
	case ev.in(false, 5, 6, 6):
		if now.Before(osES56NIHEnd) {
			return osSupportNIH
		}
		return osSupportEnded
	case nihGroup:
		if now.Before(osNIHGroupStart) {
			return osSupportStandard
		}
		return osSupportNIH
	}
	return osSupportStandard
}

// openSearchExtendedSupportSurcharge is the per-instance-hour surcharge for
// one node of instanceType running version, or an unpriced error when the
// version is instance-priced but the catalog has no rate for the type.
// NIH-billed and past-window versions return 0 here; assumedSizeInfo
// discloses them.
func (p *PriceCatalog) openSearchExtendedSupportSurcharge(version, instanceType string) (float64, error) {
	if openSearchSupportKind(version, nowFunc()) != osSupportInstance {
		return 0, nil
	}
	rate, ok := p.openSearchExtendedSupportHourly[strings.ToLower(instanceType)]
	if !ok {
		return 0, unpricedf("%s is in OpenSearch Extended Support (billed at the instance rate), but there is no Extended Support price for %q", version, instanceType)
	}
	return rate, nil
}

// openSearchExtendedSupportNote describes an Extended Support charge this
// catalog can't price, or "" when there is none.
func openSearchExtendedSupportNote(version string) string {
	switch openSearchSupportKind(version, nowFunc()) {
	case osSupportNIH:
		return i18n.N("no Extended Support charge for %s: AWS bills it per Normalized Instance Hour and doesn't publish OpenSearch's normalization factors", version)
	case osSupportEnded:
		return i18n.N("no Extended Support charge for %s: the Extended Support period AWS published for it has ended, check its current terms", version)
	}
	return ""
}
