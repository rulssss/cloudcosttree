package cost

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// RDS / Aurora / ElastiCache Extended Support.
//
// Rates come from the AWS Price List API (catalog keys
// rds_extended_support_hourly and elasticache_extended_support_hourly).
// The calendar below is copied from AWS's documentation, read 2026-12-02:
//
//   - RDS for MySQL: docs.aws.amazon.com/AmazonRDS/latest/UserGuide/MySQL.Concepts.VersionMgmt.html
//   - RDS for PostgreSQL: .../PostgreSQLReleaseNotes/postgresql-release-calendar.html
//   - Aurora MySQL: .../AuroraMySQLReleaseNotes/AuroraMySQL.release-calendars.html
//   - Aurora PostgreSQL: .../AuroraPostgreSQLReleaseNotes/aurorapostgresql-release-calendar.html
//   - ElastiCache: docs.aws.amazon.com/AmazonElastiCache/latest/dg/extended-support-versions.html
//
// Formula (RDS pricing pages): "#vCPUs x year 1 and 2 pricing per hour",
// every instance of a Multi-AZ deployment and every read replica billed;
// Aurora Serverless v2 per ACU-hour; ElastiCache per node-hour.

type esWindow struct {
	year1, year3 time.Time // year3 zero = no year-3 pricing published
	end          time.Time // last day of Extended Support
}

func esDate(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// dbExtendedSupportCalendar is keyed by the AWS Price List engine name
// (the part after "Yr1-Yr2:" in the usagetype), or "Redis<major>".
var dbExtendedSupportCalendar = map[string]esWindow{
	"MySQL5.7":     {esDate(2024, 3, 1), esDate(2026, 3, 1), esDate(2029, 6, 30)},
	"MySQL8.0":     {esDate(2026, 8, 1), esDate(2028, 8, 1), esDate(2029, 7, 31)},
	"MySQL8.4":     {esDate(2029, 8, 1), esDate(2031, 8, 1), esDate(2032, 7, 31)},
	"MySQL9.7":     {esDate(2031, 8, 1), esDate(2033, 8, 1), esDate(2034, 7, 31)},
	"PostgreSQL11": {esDate(2024, 4, 1), esDate(2026, 4, 1), esDate(2027, 3, 31)},
	"PostgreSQL12": {esDate(2025, 3, 1), esDate(2027, 3, 1), esDate(2028, 2, 29)},
	"PostgreSQL13": {esDate(2026, 3, 1), esDate(2028, 3, 1), esDate(2029, 2, 28)},
	"PostgreSQL14": {esDate(2027, 3, 1), esDate(2029, 3, 1), esDate(2030, 2, 28)},
	"PostgreSQL15": {esDate(2028, 3, 1), esDate(2030, 3, 1), esDate(2031, 2, 28)},
	"PostgreSQL16": {esDate(2029, 3, 1), esDate(2031, 3, 1), esDate(2032, 2, 29)},
	"PostgreSQL17": {esDate(2030, 3, 1), esDate(2032, 3, 1), esDate(2033, 2, 28)},
	"PostgreSQL18": {esDate(2031, 3, 1), esDate(2033, 3, 1), esDate(2034, 2, 28)},
	"AuroraMySQL2": {esDate(2024, 12, 1), esDate(2026, 12, 1), esDate(2029, 6, 30)},
	"AuroraMySQL3": {esDate(2028, 5, 1), time.Time{}, esDate(2029, 7, 31)},
	// Aurora PostgreSQL N: the same dates as RDS for PostgreSQL N in both
	// calendars (filled in init).
	"Redis4": {esDate(2026, 2, 1), esDate(2028, 2, 1), esDate(2029, 1, 31)},
	"Redis5": {esDate(2026, 2, 1), esDate(2028, 2, 1), esDate(2029, 1, 31)},
	"Redis6": {esDate(2027, 2, 1), esDate(2029, 2, 1), esDate(2030, 1, 31)},
}

func init() {
	for n := 11; n <= 18; n++ {
		w := dbExtendedSupportCalendar["PostgreSQL"+strconv.Itoa(n)]
		dbExtendedSupportCalendar["AuroraPostgreSQL"+strconv.Itoa(n)] = w
	}
}

type esPhase int

const (
	esNone   esPhase = iota // standard support (or no Extended Support at all)
	esYear12                // years 1-2 pricing
	esYear3                 // year 3 pricing
	esEnded                 // past the end of Extended Support
)

func dbExtendedSupportPhase(family string, now time.Time) esPhase {
	w, ok := dbExtendedSupportCalendar[family]
	if !ok || now.Before(w.year1) {
		return esNone
	}
	if !now.Before(w.end.AddDate(0, 0, 1)) {
		return esEnded
	}
	if !w.year3.IsZero() && !now.Before(w.year3) {
		return esYear3
	}
	return esYear12
}

// versionMajorMinor reads "5.7.44" / "13.9" / "5.7.mysql_aurora.2.11.2".
func versionMajorMinor(v string) (major, minor int, hasMinor, ok bool) {
	parts := strings.Split(strings.TrimSpace(v), ".")
	var err error
	if major, err = strconv.Atoi(parts[0]); err != nil {
		return 0, 0, false, false
	}
	if len(parts) > 1 {
		if minor, err = strconv.Atoi(parts[1]); err == nil {
			hasMinor = true
		}
	}
	return major, minor, hasMinor, true
}

// dbExtendedSupportFamily maps an engine + declared version to its AWS
// Price List engine name ("MySQL5.7", "AuroraPostgreSQL13", "Redis5"), or
// "" when the version is undeclared (AWS's default is a supported one) or
// the engine has no Extended Support.
func dbExtendedSupportFamily(engine, version string) string {
	engine = strings.ToLower(strings.TrimSpace(engine))
	version = strings.ToLower(strings.TrimSpace(version))
	if version == "" {
		return ""
	}
	major, minor, hasMinor, ok := versionMajorMinor(version)
	if !ok {
		return ""
	}
	switch engine {
	case "mysql":
		if !hasMinor {
			return ""
		}
		return fmt.Sprintf("MySQL%d.%d", major, minor)
	case "postgres", "postgresql":
		return fmt.Sprintf("PostgreSQL%d", major)
	case "aurora-mysql":
		switch {
		case strings.Contains(version, "mysql_aurora.2.") || (major == 5 && hasMinor && minor == 7):
			return "AuroraMySQL2"
		case strings.Contains(version, "mysql_aurora.3.") || (major == 8 && hasMinor && minor == 0):
			return "AuroraMySQL3"
		}
		return ""
	case "aurora-postgresql":
		return fmt.Sprintf("AuroraPostgreSQL%d", major)
	case "redis":
		return fmt.Sprintf("Redis%d", major)
	}
	return ""
}

// dbExtendedSupportTarget resolves the engine family of a priced database
// resource; ok is false for resources Extended Support never applies to.
func dbExtendedSupportTarget(resource model.Resource, multiAZDBCluster bool) (family string, ok bool) {
	switch resource.Type {
	case "rds", "rds_cluster_instance":
	case "rds_cluster":
		if !multiAZDBCluster {
			return "", false // Aurora clusters bill on their instances
		}
	case "elasticache_cluster":
	default:
		return "", false
	}
	if resource.DBExtendedSupportDisabled {
		return "", false
	}
	family = dbExtendedSupportFamily(resource.Engine, resource.DBEngineVersion)
	return family, family != ""
}

// dbExtendedSupportHourly is the Extended Support surcharge per hour for
// one resource (before the generic Count multiplier, like the rest of its
// hourly rate): vCPUs x rate per instance (x2 Multi-AZ, x3 Multi-AZ DB
// cluster), ACUs x rate on Aurora Serverless v2, the node-type rate on
// ElastiCache. A version inside its window with no published rate, or an
// instance class with no vCPU count, is unpriced rather than $0.
func (p *PriceCatalog) dbExtendedSupportHourly(resource model.Resource, multiAZDBCluster bool) (float64, error) {
	family, ok := dbExtendedSupportTarget(resource, multiAZDBCluster)
	if !ok {
		return 0, nil
	}
	phase := dbExtendedSupportPhase(family, nowFunc())
	if phase != esYear12 && phase != esYear3 {
		return 0, nil
	}
	label := i18n.N("year 1-2")
	if phase == esYear3 {
		label = i18n.N("year 3")
	}

	if resource.Type == "elasticache_cluster" {
		years := "Yr1_Yr2"
		if phase == esYear3 {
			years = "Yr3"
		}
		nodeType := strings.ToLower(resource.InstanceType)
		if i := strings.LastIndex(nodeType, "_"); i > 0 {
			nodeType = nodeType[:i]
		}
		rate, ok := p.elastiCacheExtendedSupportHourly[strings.ToLower(years+":"+nodeType)]
		if !ok {
			return 0, unpricedf("%s is in ElastiCache Extended Support (%s), but there is no Extended Support price for %q", family, label, nodeType)
		}
		return rate, nil
	}

	years := "Yr1-Yr2"
	if phase == esYear3 {
		years = "Yr3"
	}
	class := strings.ToLower(resource.InstanceType)
	if class == "db.serverless" {
		rate, ok := p.rdsExtendedSupportHourly[strings.ToLower(years+":ASv2:"+family)]
		if !ok {
			return 0, unpricedf("%s on Aurora Serverless v2 is in RDS Extended Support (%s), but AWS publishes no per-ACU Extended Support price for it", family, label)
		}
		acu := resource.MinCapacity
		if acu <= 0 {
			acu = 0.5 // the same assumed floor HourlyRate prices the instance at
		}
		return acu * rate, nil
	}
	rate, ok := p.rdsExtendedSupportHourly[strings.ToLower(years+":"+family)]
	if !ok {
		return 0, unpricedf("%s is in RDS Extended Support (%s), but there is no Extended Support price for it in this region", family, label)
	}
	vcpu, ok := p.rdsInstanceVCPU[class]
	if !ok || vcpu <= 0 {
		return 0, unpricedf("%s is in RDS Extended Support (%s, billed per vCPU), but the vCPU count of %q is unknown", family, label, resource.InstanceType)
	}
	instances := 1.0
	switch {
	case multiAZDBCluster:
		instances = 3
	case resource.Type == "rds" && resource.MultiAZ:
		instances = 2
	}
	return instances * vcpu * rate, nil
}

// dbExtendedSupportNote discloses what the surcharge can't show: Aurora
// MySQL 2's year-3 rate (AWS lists it equal to years 1-2, while every
// other engine doubles), and a version past the end of Extended Support.
func dbExtendedSupportNote(resource model.Resource) string {
	family := dbExtendedSupportFamily(resource.Engine, resource.DBEngineVersion)
	if family == "" {
		return ""
	}
	phase := dbExtendedSupportPhase(family, nowFunc())
	switch {
	case phase == esEnded:
		return i18n.N("no Extended Support charge for %s: its Extended Support ended on %s and AWS upgrades it to a supported version", family, dbExtendedSupportCalendar[family].end.Format("2006-01-02"))
	case resource.DBExtendedSupportDisabled && phase != esNone:
		return i18n.N("no Extended Support charge: it is disabled, so AWS upgrades this %s database to a supported major version", family)
	case family == "AuroraMySQL2" && phase == esYear3 && !resource.DBExtendedSupportDisabled:
		return i18n.N("the Extended Support year-3 rate AWS's Price List API publishes for Aurora MySQL 2, the same as its years 1-2 rate (every other engine doubles in year 3)")
	}
	return ""
}
