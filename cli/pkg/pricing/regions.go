package pricing

import (
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// DefaultRegions lists the AWS commercial regions update-prices refreshes by
// default (every public partition region except the isolated ones AWS
// itself excludes from the Price List API: China and GovCloud, which use
// separate accounts/credentials and aren't reachable from here anyway).
var DefaultRegions = []string{
	"us-east-1", "us-east-2", "us-west-1", "us-west-2",
	"ca-central-1", "ca-west-1",
	"mx-central-1",
	"sa-east-1", "sa-west-1",
	"eu-west-1", "eu-west-2", "eu-west-3",
	"eu-central-1", "eu-central-2",
	"eu-south-1", "eu-south-2",
	"eu-north-1",
	"ap-northeast-1", "ap-northeast-2", "ap-northeast-3",
	"ap-southeast-1", "ap-southeast-2", "ap-southeast-3", "ap-southeast-4", "ap-southeast-5",
	"ap-southeast-6", "ap-southeast-7",
	"ap-south-1", "ap-south-2",
	"ap-east-1", "ap-east-2",
	// me-central-2 is not here: AWS publishes no AmazonEC2 price list for
	// it (2026-12-01). Added by the generator's region check
	// (filterPublishedRegions): ap-southeast-6, ap-southeast-7, il-central-1;
	// sa-west-1 (Chile) on 2026-12-23.
	"me-south-1", "me-central-1", "il-central-1",
	"af-south-1",
}

// SpecialRegionsExcluded documents, for metadata purposes only, which real
// AWS partitions update-prices intentionally never touches.
var SpecialRegionsExcluded = []string{
	"cn-north-1", "cn-northwest-1",
	"us-gov-east-1", "us-gov-west-1",
}

// DefaultEC2InstanceTypes is the set of instance types update-prices keeps
// priced per region. It matches what pkg/cost's HourlyRate can already look
// up; adding a type here is enough to start tracking it (no code changes
// elsewhere), since the catalog file just carries whatever ec2_hourly keys
// exist.
//
// Previous-generation families (t2, m4, c4, r4) are priced across the same
// size range as their current-gen replacements below — this isn't just
// coverage for its own sake, it's required for ruleOldGenerationInstance
// (pkg/finops/rules.go's oldGenToNewGen) to compute a real dollar saving at
// all: HourlyRate returns an "unpriced" error for any instance_type missing
// from this list, so before this a declared m4/c4/r4/most-t2 resource wasn't
// just missing a FinOps tip, it rendered unpriced outright. Current-gen
// sizes are widened to match (adding e.g. m5.2xlarge/m6g.2xlarge alongside
// m4.2xlarge) so the old-gen -> current-gen -> Graviton repricing chain
// (ruleOldGenerationInstance -> ruleGravitonMigration) stays unbroken at
// every size this list covers, not just .large/.xlarge. m6i/c6i/r6i
// (current-gen Intel/Nitro) aren't yet a target of any repricing rule, so
// their size range is driven by real-Terraform-frequency and the EMR
// widening below, not a repricing chain.
//
// m5/m6g/c5/c6g/r5/r6g/m6i/c6i/r6i are widened through .4xlarge/.8xlarge
// (previously stopped at .2xlarge, m6i/c6i/r6i at .xlarge) so that
// DefaultEMRInstanceTypes below — mechanically derived from this list, not
// hand-maintained separately — has real EC2Hourly coverage to price against
// at EMR's actual minimum node size (.xlarge and up): pkg/cost's
// "emr_cluster" case requires both ec2HourlyUSD and emrInstanceTypeHourly to
// have the same instance type, so before this widening, EMR's own dozens of
// real per-region instance types (740 confirmed in us-east-1 alone against
// the real bulk offer file) had no matching EC2 rate to sum with at any size
// this list didn't already cover — the number of *usable* EMR types was
// really bounded by this list, not EMR's own catalog.
var DefaultEC2InstanceTypes = []string{
	"t2.micro", "t2.small", "t2.medium", "t2.large", "t2.xlarge", "t2.2xlarge",
	"t3.micro", "t3.small", "t3.medium", "t3.large", "t3.xlarge", "t3.2xlarge",
	"t3a.small", "t3a.medium",
	"t4g.small", "t4g.medium", "t4g.large", "t4g.xlarge", "t4g.2xlarge",
	"m4.large", "m4.xlarge", "m4.2xlarge",
	"m5.large", "m5.xlarge", "m5.2xlarge", "m5.4xlarge", "m5.8xlarge",
	"m6g.large", "m6g.xlarge", "m6g.2xlarge", "m6g.4xlarge", "m6g.8xlarge",
	"m6i.large", "m6i.xlarge", "m6i.2xlarge", "m6i.4xlarge", "m6i.8xlarge",
	"c4.large", "c4.xlarge", "c4.2xlarge",
	"c5.large", "c5.xlarge", "c5.2xlarge", "c5.4xlarge", "c5.8xlarge",
	"c6g.large", "c6g.xlarge", "c6g.2xlarge", "c6g.4xlarge", "c6g.8xlarge",
	"c6i.large", "c6i.xlarge", "c6i.2xlarge", "c6i.4xlarge", "c6i.8xlarge",
	"r4.large", "r4.xlarge", "r4.2xlarge",
	"r5.large", "r5.xlarge", "r5.2xlarge", "r5.4xlarge", "r5.8xlarge",
	"r6g.large", "r6g.xlarge", "r6g.2xlarge", "r6g.4xlarge", "r6g.8xlarge",
	"r6i.large", "r6i.xlarge", "r6i.2xlarge", "r6i.4xlarge", "r6i.8xlarge",
}

// DefaultEMRInstanceTypes is the set of instance types update-prices keeps
// priced for EMR's per-instance-type markup fee (on top of the matching
// EC2Hourly rate — see pkg/cost.HourlyRate's "emr_cluster" case), mechanically
// derived from DefaultEC2InstanceTypes rather than a second hand-maintained
// list, so the two can never drift out of sync: emrEligibleInstanceTypes
// drops every t2/t3/t3a/t4g (burstable) type and every size below .xlarge,
// since EMR supports neither at all (confirmed against the real bulk offer
// file: e.g. "m5.large" and any "t3.*" simply have no EMR product) — every
// type this list keeps is guaranteed to also have a real EC2Hourly rate to
// sum with, unlike a wider, independently-sourced list would be.
var DefaultEMRInstanceTypes = emrEligibleInstanceTypes(DefaultEC2InstanceTypes)

func emrEligibleInstanceTypes(ec2Types []string) []string {
	burstable := map[string]bool{"t2": true, "t3": true, "t3a": true, "t4g": true}
	tooSmall := map[string]bool{"micro": true, "small": true, "medium": true, "large": true}

	var out []string
	for _, t := range ec2Types {
		family, size, ok := strings.Cut(t, ".")
		if !ok || burstable[family] || tooSmall[size] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// DefaultRDSInstanceClasses is the set of RDS instance classes update-prices
// keeps priced per region (MySQL engine, Single-AZ — see fetchRDS).
//
// db.t2/db.m4/db.r4 (previous-gen) are added for the same reason as their EC2
// counterparts above: ruleOldGenerationInstance needs the old-gen class
// actually priced to compute a real dollar saving, not just the new-gen
// target. No db.c4/db.c5 equivalent exists here since this project doesn't
// price a compute-optimized RDS class at all yet — kept out of scope rather
// than added speculatively.
var DefaultRDSInstanceClasses = []string{
	"db.t2.micro", "db.t2.small", "db.t2.medium", "db.t2.large",
	"db.t3.micro", "db.t3.small", "db.t3.medium", "db.t3.large",
	"db.m4.large", "db.m4.xlarge",
	"db.m5.large", "db.m5.xlarge",
	"db.m6g.large",
	"db.r4.large", "db.r4.xlarge",
	"db.r5.large", "db.r5.xlarge",
	"db.r6g.large",
	"db.t4g.micro", "db.t4g.small", "db.t4g.medium",
}

// ec2OSBenchmarkInstanceType is the instance type used to derive
// os_hourly_multiplier: the ratio between this type's Windows/RHEL/SUSE
// price and its Linux price, per region. A single benchmark type is used
// because the catalog models the OS multiplier as one flat scalar per
// region rather than per instance type.
const ec2OSBenchmarkInstanceType = "m5.large"

// rdsMultiAZBenchmarkClass/Engine derive multi_az_multiplier: the ratio
// between Multi-AZ and Single-AZ hourly price for this class+engine, per
// region.
const (
	rdsMultiAZBenchmarkClass  = "db.t3.medium"
	rdsMultiAZBenchmarkEngine = "MySQL"
)

// rdsEditionCombo is one real (databaseEngine, databaseEdition,
// licenseModel) triple from the bulk AmazonRDS catalog -- see
// rdsEditionMultiAZCombos below.
type rdsEditionCombo struct {
	dbEngine     string
	dbEdition    string
	licenseModel string
}

// rdsEditionMultiAZCombos maps a Terraform-declared (engine, license_model)
// pair -- normalized via model.RDSEngineLicenseKey, the same key
// pkg/cost.PriceCatalog.HourlyRate looks up at price time -- to the real
// bulk AmazonRDS (databaseEngine, databaseEdition, licenseModel) triple that
// prices it. Confirmed against the real bulk offer file (this session,
// us-east-1): only these six combinations have a confirmed Multi-AZ
// premium that differs from the MySQL-benchmarked global scalar
// (rdsMultiAZBenchmarkClass/Engine above) -- MySQL/PostgreSQL/MariaDB/
// Oracle Standard Two/SQL Server Standard are all already ~2.000x uniform,
// matching that benchmark, so they're deliberately left out rather than
// fetched redundantly.
var rdsEditionMultiAZCombos = map[string]rdsEditionCombo{
	model.RDSEngineLicenseKey("oracle-se2", "bring-your-own-license"): {"Oracle", "Standard Two", "Bring your own license"},
	model.RDSEngineLicenseKey("oracle-se2", "license-included"):       {"Oracle", "Standard Two", "License included"},
	model.RDSEngineLicenseKey("oracle-ee", "bring-your-own-license"):  {"Oracle", "Enterprise", "Bring your own license"},
	model.RDSEngineLicenseKey("sqlserver-se", "license-included"):     {"SQL Server", "Standard", "License included"},
	model.RDSEngineLicenseKey("sqlserver-web", "license-included"):    {"SQL Server", "Web", "License included"},
	model.RDSEngineLicenseKey("sqlserver-ee", "license-included"):     {"SQL Server", "Enterprise", "License included"},
}

// rdsBaseRateEngineCombos maps a Terraform-declared (engine, license_model)
// pair to the real bulk AmazonRDS (databaseEngine, databaseEdition,
// licenseModel) triple used to fetch that engine's own real BASE compute
// rate -- fixing a bigger, more fundamental bug than rdsEditionMultiAZCombos
// above: this project's RDSInstanceHourly table was, before this map
// existed, fetched ONLY against MySQL (rdsMultiAZBenchmarkEngine) and then
// applied to every "rds" resource's instance class regardless of its real
// declared engine (found during round 15, fixed round 16). Confirmed
// against the real bulk offer file (db.t3.medium, us-east-1, Single-AZ):
// MySQL $0.068/hr, PostgreSQL $0.072/hr (~6% higher), MariaDB $0.068/hr
// (identical to MySQL -- included anyway so the fetch/lookup path is
// uniform rather than a special-cased omission), Oracle Standard Two
// License Included $0.150/hr (~2.2x MySQL), SQL Server Web License
// Included $0.166/hr (~2.4x MySQL) -- non-MySQL engines were silently
// mispriced by as much as ~140%, not just the Multi-AZ premium on top.
// MySQL itself has no entry here: RDSInstanceHourly already is MySQL's own
// real rate, so it stays the fallback default for MySQL and for any
// engine/license combo this table doesn't cover (e.g. Oracle's Multitenant
// CDB engine variants -- not confirmed against a real deployment this
// round, deliberately left as a known gap rather than guessed at).
var rdsBaseRateEngineCombos = map[string]rdsEditionCombo{
	model.RDSEngineLicenseKey("postgres", ""):                         {"PostgreSQL", "", "No license required"},
	model.RDSEngineLicenseKey("mariadb", ""):                          {"MariaDB", "", "No license required"},
	model.RDSEngineLicenseKey("oracle-se2", "bring-your-own-license"): {"Oracle", "Standard Two", "Bring your own license"},
	model.RDSEngineLicenseKey("oracle-se2", "license-included"):       {"Oracle", "Standard Two", "License included"},
	model.RDSEngineLicenseKey("oracle-ee", "bring-your-own-license"):  {"Oracle", "Enterprise", "Bring your own license"},
	model.RDSEngineLicenseKey("sqlserver-ex", "license-included"):     {"SQL Server", "Express", "License included"},
	model.RDSEngineLicenseKey("sqlserver-web", "license-included"):    {"SQL Server", "Web", "License included"},
	model.RDSEngineLicenseKey("sqlserver-se", "license-included"):     {"SQL Server", "Standard", "License included"},
	model.RDSEngineLicenseKey("sqlserver-ee", "license-included"):     {"SQL Server", "Enterprise", "License included"},
}

// rdsCustomEditionCombo is rdsEditionCombo's RDS Custom counterpart.
// engineMediaType is a real bulk attribute that, uniquely among RDS Custom's
// dimensions, distinguishes two genuinely different rates for the identical
// (engine, edition, licenseModel) triple: SQL Server Custom sells both
// "AWS-provided" (AWS supplies the SQL Server license -- the closest analog
// to a normal license-included instance) and "Customer-provided"/BYOM
// (bring-your-own-media, no AWS license fee) at different real prices --
// confirmed against the real bulk offer file (db.m5.2xlarge SQL Server SE
// Custom: $1.20/hr Customer-provided vs a genuinely different AWS-provided
// rate). Oracle Custom only ever sells "Customer-provided" (BYOL is Oracle
// Custom's only real option -- confirmed: no ("Oracle", ..., "AWS-provided")
// combination exists in the real bulk data at all), so this field is set
// there too, just never ambiguous.
type rdsCustomEditionCombo struct {
	dbEngine        string
	dbEdition       string
	licenseModel    string
	engineMediaType string
}

// rdsCustomBaseRateEngineCombos maps a Terraform-declared "custom-*" engine
// string (aws_db_instance's engine, e.g. "custom-oracle-ee") directly to the
// real bulk AmazonRDS (databaseEngine, databaseEdition, licenseModel,
// engineMediaType) quadruple that prices RDS Custom's real, separate
// deploymentModel=="Custom" SKU for that engine -- confirmed against the
// real bulk offer file this session: db.r5.16xlarge Oracle EE (BYOL) Custom
// is $8.947/hr vs the identical standard (non-Custom) Oracle EE BYOL
// instance's $7.456/hr (~20% higher, at the same instance class). Before
// this map existed, every "custom-*" engine string never matched
// rdsBaseRateEngineCombos at all (that map's keys are
// model.RDSEngineLicenseKey(engine, licenseModel), and none of its entries
// start with "custom-"), so HourlyRate's rdsInstanceHourlyFor fell all the
// way through to the flat, MySQL-only rdsInstanceHourly table -- silently
// undercharging every RDS Custom instance, not reporting it unpriced.
//
// Keyed by engine string alone (not model.RDSEngineLicenseKey(engine,
// licenseModel), the convention every other combo table above uses):
// unlike a normal aws_db_instance, a "custom-*" engine string already fully
// determines its one real supported license model (RDS Custom for Oracle
// requires BYOL; RDS Custom for SQL Server requires license-included/
// AWS-provided) -- there's no second real license_model value to
// disambiguate, and Terraform's own license_model attribute is
// Optional+Computed (often left empty/unresolved in a plan JSON
// pre-apply), which would make a license-keyed lookup unreliable exactly
// where it matters most.
//
// "-cdb" (CDB/multitenant engine mode) variants price identically to their
// non-CDB counterpart -- confirmed against the real bulk offer file: no
// separate "CDB" databaseEdition exists at all, only "Enterprise"/
// "Standard Two", so CDB mode is a real AWS billing no-op, not a guess.
var rdsCustomBaseRateEngineCombos = map[string]rdsCustomEditionCombo{
	"custom-oracle-ee":      {"Oracle", "Enterprise", "Bring your own license", "Customer-provided"},
	"custom-oracle-ee-cdb":  {"Oracle", "Enterprise", "Bring your own license", "Customer-provided"},
	"custom-oracle-se2":     {"Oracle", "Standard Two", "Bring your own license", "Customer-provided"},
	"custom-oracle-se2-cdb": {"Oracle", "Standard Two", "Bring your own license", "Customer-provided"},
	"custom-sqlserver-se":   {"SQL Server", "Standard", "NA", "AWS-provided"},
	"custom-sqlserver-ee":   {"SQL Server", "Enterprise", "NA", "AWS-provided"},
	"custom-sqlserver-web":  {"SQL Server", "Web", "NA", "AWS-provided"},
}
