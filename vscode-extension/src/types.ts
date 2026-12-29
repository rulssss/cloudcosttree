// Hand-mirrored from the Go JSON export shapes. Keep in sync with:
//   pkg/tree/export_json.go     (treeJSON, resourceCostNode, costDistributionEntry,
//                                 comparisonJSON, resourceDiffNode)
//   pkg/tree/export_finops.go   (finopsJSON, finopsRecommendationJSON)
//   pkg/tree/export_policy.go   (policyViolationJSON)
//   pkg/model/infra.go          (Resource — embedded verbatim in resourceCostNode)
//
// This is the *entire* data contract between the extension and the CLI: the
// extension never re-implements pricing/parsing, it just shells out to
// `cloudcosttree analyze --export json:-` and parses this shape.

// What a CLI from v0.2.51 on adds to its JSON when asked to: the document's
// own texts, English -> the language it runs in. See l10n.ts's cliText.
export interface WithTranslations {
  translations?: Record<string, string>;
}

export interface ResourceCostNode {
  type: string;
  name: string;
  // address is the resource's full Terraform address (e.g.
  // "aws_instance.web") — always globally unique, unlike name, which two
  // resources can share (a security group and an EC2 instance both named
  // "web", say). Empty for non-Terraform input (CloudFormation, Pulumi,
  // this tool's own YAML/JSON schema) — see pkg/model/infra.go's own
  // Address doc comment.
  address?: string;
  instance_type?: string;
  os?: string;
  size_gb?: number;
  volume_type?: string;
  iops?: number;
  throughput_mbps?: number;
  count?: number;
  module_path?: string;
  stack_path?: string;
  tags?: Record<string, string>;
  // ecs_ec2_launch_type: an ECS service/task definition that runs on an
  // EC2/external capacity pool (its cost is the instances'); the Fargate
  // task-size What-If fields don't apply to it.
  ecs_ec2_launch_type?: boolean;

  hourly_usd: number;
  weekly_usd: number;
  monthly_usd: number;
  free: boolean;
  // not_available is true when the price catalog has no rate for this
  // resource's exact configuration (see pkg/tree/export_json.go's
  // resourceCostNode) — hourly/weekly/monthly are placeholder zeros, not a
  // real $0 price, and free is already false in that case, but a renderer
  // that only checks "monthly_usd <= 0" to decide between a price and
  // "(free)" will still show this as free unless it checks this field too.
  not_available?: boolean;
  // assumed_volume is true when this resource's price came from a flat,
  // assumed-usage-volume catalog fallback rather than its own real
  // declared/measured usage (see pkg/tree/export_json.go's resourceCostNode
  // AssumedVolume doc comment) -- hourly/weekly/monthly_usd are still a
  // real dollar figure, just not one grounded in this resource's actual
  // traffic. Pair with AnalysisResult.tier/with_usage to word the right
  // nudge (see main.ts's assumedVolumeTrailer, which mirrors the CLI
  // console renderer's Go function of the same name).
  assumed_volume?: boolean;
  // assumed_volume_reason is a short human description of the assumed
  // baseline (e.g. "1M requests/month"), present only alongside
  // assumed_volume. Deliberately tier/flag-agnostic.
  assumed_volume_reason?: string;
  // assumed_not_measurable: --with-usage can't replace this baseline (a
  // size no IaC attribute declares, e.g. an S3 bucket's GB or an ECS task
  // size), so no --with-usage nudge is shown for it.
  assumed_not_measurable?: boolean;
  // monthly_range_low_usd/high_usd are a confidence range around
  // monthly_usd, present only when the CLI measured real day-to-day usage
  // variance for this resource via --with-usage (CloudWatch daily
  // datapoints, see pkg/cost/prices.go's UsageBasedMonthlyRange) — never an
  // invented +/-X% band, and omitted entirely (not 0/0) when nothing real
  // was measured (a --usage file value or the assumed default both leave
  // this unset, same as CloudWatch having too few daily datapoints).
  monthly_range_low_usd?: number;
  monthly_range_high_usd?: number;
  merged_count?: number;
  children?: ResourceCostNode[];
}

export interface CostDistributionEntry {
  rank: number;
  resource: string;
  /** The resource's own type (e.g. "ecs_service"). Absent from older CLI builds. */
  type?: string;
  pct_of_total: number;
  monthly_usd: number;
}

export type FinOpsSeverity = "high" | "medium" | "low" | "info";
export type FinOpsCategory = "cost" | "governance" | "info";

export interface FinOpsRecommendation {
  resource?: string;
  recommendation: string;
  estimated_savings_usd: number;
  /** How many resources estimated_savings_usd is the sum of, when more than one. Absent from older CLI builds. */
  resource_count?: number;
  category: FinOpsCategory;
  severity: FinOpsSeverity;
  // target/flags/remove/needs_review mirror pkg/finops.Fix (pkg/tree/
  // export_finops.go's finopsRecommendationJSON) — present only when this
  // recommendation has a machine-actionable fix. target+flags describe a
  // same-resource attribute change (the same shape a ScenarioEntry below
  // uses); remove describes a confirmed-orphan deletion instead. Absent
  // entirely (not just falsy) for most recommendations — this project
  // deliberately can't express every recommendation as a single what-if
  // change (a Reserved Instance purchase, a resource-type swap, ...), see
  // finops.Recommendation.Fix's own doc comment. needs_review is true for a
  // well-defined fix that still requires human confirmation first
  // (Graviton's architecture change, removing RDS Multi-AZ) — the
  // "Optimize" checklist (main.ts) offers these unchecked rather than
  // pre-checked.
  target?: string;
  /** The fix's target on each of the line's resources after the first. */
  more_targets?: string[];
  /** The ones of target/more_targets that several resources share and no "#N" tells apart. Absent from older CLI builds. */
  unresolved_targets?: string[];
  flags?: Record<string, string>;
  remove?: boolean;
  needs_review?: boolean;
}

export interface FinOpsSection {
  potential_savings_usd: number;
  recommendations: FinOpsRecommendation[];
}

export interface PolicyViolation {
  policy: string;
  severity: string;
  action: "warn" | "error" | "deny";
  resource: string;
  module_path?: string;
  detail: string;
}

// CostScore is pkg/tree/export_json.go's scoreJSON: a 0-100 health grade
// rolling up FinOps + policy findings (see pkg/score) — present on every
// report shape below, on every plan (not Roots-gated).
export interface CostScoreBreakdownEntry {
  label: string;
  points: number;
  count: number;
}

export interface CostScore {
  numeric: number;
  grade: string;
  // Real subtotals of the same penalty math behind numeric (FinOps cost
  // findings, FinOps governance findings, policy violations) -- never an
  // invented category. Absent/empty for a clean infrastructure.
  breakdown?: CostScoreBreakdownEntry[];
}

// AnalysisResult is the FormatJSON shape for `cloudcosttree analyze`/the
// default tree command (pkg/tree/export_json.go's treeJSON).
export interface AnalysisResult extends WithTranslations {
  title: string;
  generated_at: string;
  provider: string;
  environment: string;
  source_file: string;
  total_resources: number;
  billable_resources: number;
  monthly_usd: number;
  daily_usd: number;
  hourly_usd: number;
  // total_monthly_range_low/high_usd span ±1 combined standard deviation
  // around monthly_usd — present only when --with-usage measured real
  // day-to-day usage variance (see pkg/cost/sumBreakdownStdDev). Omitted
  // when there's nothing measured, so "no range" is distinguishable from a
  // zero-width one.
  total_monthly_range_low_usd?: number;
  total_monthly_range_high_usd?: number;
  // pricing_basis names what every dollar figure is measured against:
  // "list_on_demand" (default) or "list_and_effective" once account-level
  // Savings Plan / RI coverage is shown alongside list price.
  pricing_basis?: "list_on_demand" | "list_and_effective";
  commitment_coverage?: CommitmentCoverage;
  reconciliation?: Reconciliation;
  measured_data_transfer?: MeasuredDataTransfer;
  resources: ResourceCostNode[];
  cost_distribution: CostDistributionEntry[];
  score: CostScore;
  // tier is pkg/tree/export_json.go's real, license-derived "free"/"pro"
  // signal (see tierString) — the authoritative source for the Free/Roots
  // pill in main.ts, replacing the old text-sniffing looksLikeFreeTier
  // heuristic that could misread a Free run with no Free-tier-flavored
  // finding as Roots.
  tier: "free" | "pro";
  // with_usage is true when this run passed --with-usage. Read together
  // with each resource's assumed_volume and this run's tier to word the
  // right nudge for a resource still priced from an assumed baseline (see
  // ResourceCostNode.assumed_volume's doc comment).
  with_usage: boolean;
  finops?: FinOpsSection;
  policy_violations?: PolicyViolation[];
}

// WhatIfFlag is one --whatif key=value pair. Keys come straight from
// cli.go's whatIfValueFlags/whatIfBooleanFlags — see whatIf.ts.
export interface WhatIfFlag {
  key: string;
  value: string;
}

// ScenarioEntry is one --scenario file entry (a "target" + the flags for
// it) — see cmd/cloudcosttree/scenario.go's scenarioEntry, which this
// mirrors exactly so cliRunner.ts can JSON.stringify one straight into a
// temp file `--scenario` accepts (loadScenarioFile just yaml.Unmarshals
// the raw bytes, and JSON is valid YAML — no YAML library needed here).
export interface ScenarioEntry {
  target: string;
  flags: WhatIfFlag[];
  // remove marks this entry as a deletion instead of a re-flag — mutually
  // exclusive with flags having any entries, mirroring cmd/cloudcosttree/
  // scenario.go's scenarioEntry.Remove. Only ever set by the "Optimize"
  // flow (main.ts), built from a FinOpsRecommendation.remove fix — the
  // manual what-if/"Add to Scenario" flow never produces one.
  remove?: boolean;
}

export interface ResourceWhatIfNode extends Omit<ResourceCostNode, "monthly_usd" | "hourly_usd" | "weekly_usd" | "children"> {
  monthly_usd: number;
  not_available?: boolean;
  delta_monthly_usd?: number;
  children?: ResourceWhatIfNode[];
}

export interface WhatIfChange {
  flag: string;
  value?: string;
  target: string;
  delta_monthly_usd: number;
}

// WhatIfResult is the FormatJSON shape for `cloudcosttree analyze --whatif
// ...` (pkg/tree/export_json.go's whatIfJSON).
export interface WhatIfResult extends WithTranslations {
  title: string;
  generated_at: string;
  provider: string;
  environment: string;
  source_file: string;
  original_total_usd: number;
  new_total_usd: number;
  delta_total_usd: number;
  delta_pct: number;
  some_not_available?: boolean;
  changes_applied: WhatIfChange[];
  resources: ResourceWhatIfNode[];
  score: CostScore;
  tier: "free" | "pro";
  finops?: FinOpsSection;
  policy_violations?: PolicyViolation[];
}

export interface ComparisonDelta {
  resource: string;
  delta_monthly_usd: number;
}

export interface ResourceDiffNode {
  type: string;
  name: string;
  address?: string;
  instance_type?: string;
  os?: string;
  size_gb?: number;
  volume_type?: string;
  iops?: number;
  throughput_mbps?: number;
  count?: number;
  module_path?: string;
  stack_path?: string;
  tags?: Record<string, string>;
  monthly_usd: number;
  free: boolean;
  changed: boolean;
  delta_monthly_usd?: number;
  // assumed_volume/assumed_volume_reason/assumed_not_measurable — see
  // ResourceCostNode's own fields above.
  assumed_volume?: boolean;
  assumed_volume_reason?: string;
  assumed_not_measurable?: boolean;
  // monthly_range_low_usd/high_usd — see ResourceCostNode's own doc comment
  // above. "diff" only populates these when -with-usage was passed (Roots),
  // applied separately to the baseline and current file (see runDiff in
  // cmd/cloudcosttree/main.go) — current_tree only ever carries the
  // current file's own range.
  monthly_range_low_usd?: number;
  monthly_range_high_usd?: number;
  children?: ResourceDiffNode[];
}

export interface ComparisonResult extends WithTranslations {
  title: string;
  generated_at: string;
  provider: string;
  environment: string;
  baseline_file: string;
  current_file: string;
  baseline_monthly_usd: number;
  current_monthly_usd: number;
  delta_monthly_usd: number;
  delta_pct: number;
  added: ComparisonDelta[];
  modified: ComparisonDelta[];
  removed: ComparisonDelta[];
  current_tree: ResourceDiffNode[];
  cost_distribution: CostDistributionEntry[];
  score: CostScore;
  tier: "free" | "pro";
  // with_usage: this run passed --with-usage (Roots).
  with_usage?: boolean;
  finops?: FinOpsSection;
  policy_violations?: PolicyViolation[];
}

// Mirrors cmd/cloudcosttree/main.go's listInstanceTypesOutput — the JSON
// `cloudcosttree list-instance-types` prints: the resolved price catalog's
// real, fully-discovered EC2 instance types and RDS instance classes (not
// the small curated Go seed list generate-prices starts discovery from).
export interface InstanceTypesResult {
  ec2_instance_types: string[];
  rds_instance_classes: string[];
}

// Everything below mirrors `cloudcosttree history list`/`history compare
// --export json:-` — see pkg/history/history.go (Snapshot, ResourceCost),
// pkg/history/compare.go (CompareResult et al.), pkg/history/
// compare_by_tag.go (TagGroupCompareResult et al.), and pkg/tree/
// export_history.go (historyCompareJSON, the {before,after,result,by_tag}
// envelope `history compare` actually prints). Deliberately independent of
// ComparisonResult above: that's `diff`'s full tree-shaped report (added/
// modified/removed ResourceDiffNode plus finops/policy/score sections);
// this is `history compare`'s much flatter before/after aggregate — no
// tree, no finops section — since a saved Snapshot only ever retains
// aggregate numbers, not a full report.

export interface HistoryResourceCost {
  path: string;
  type: string;
  monthly: number;
  instance_type?: string;
  size_gb?: number;
  monthly_usage_quantity?: number;
  lambda_avg_duration_ms?: number;
  tags?: Record<string, string>;
}

export interface HistorySnapshot {
  name: string;
  saved_at: string;
  source_path: string;
  region?: string;
  provider?: string;
  total_monthly: number;
  resource_count: number;
  by_type?: Record<string, number>;
  by_module?: Record<string, number>;
  resources?: HistoryResourceCost[];
  potential_savings: number;
  recommendation_count: number;
  policy_violations: number;
  score_numeric: number;
  score_grade: string;
  catalog_last_updated?: string;
}

export interface HistoryTypeDelta {
  type: string;
  before: number;
  after: number;
  delta: number;
}

// Cause (only ever set on a Changed entry) is one of "config"/"price"/
// "usage"/"unknown" — see pkg/history/compare.go's ResourceDelta doc
// comment for what each means.
export interface HistoryResourceDelta {
  path: string;
  type: string;
  before: number;
  after: number;
  delta: number;
  cause?: string;
}

// by_type/added/removed/changed are `| null`, not just possibly-empty
// arrays. pkg/history/compare.go's Compare used to build these as a `var x
// []T` only ever assigned via append, so a genuinely empty result
// serialized as JSON `null` (Go's zero-value nil slice), not `[]` — unlike
// ComparisonResult's equivalent fields above, whose Go builder
// (buildComparisonChangeJSON) explicitly makes([]T, 0, ...) to guarantee
// `[]`. That's now fixed CLI-side (Compare/diffByType/diffResources all
// make([]T, 0, ...) up front), but the `| null` stays here: an older
// cloudcosttree binary already on some user's PATH (see cliRunner.ts's
// binaryPath/assertHasScore comments on version skew) can still send
// `null` indefinitely. Every consumer must null-coalesce (?? []) before
// iterating.
export interface HistoryCompareResultData {
  total_before: number;
  total_after: number;
  total_delta: number;
  total_delta_pct: number;
  by_type: HistoryTypeDelta[] | null;
  added: HistoryResourceDelta[] | null;
  removed: HistoryResourceDelta[] | null;
  changed: HistoryResourceDelta[] | null;
  score_before: number;
  score_after: number;
  score_delta: number;
  grade_before: string;
  grade_after: string;
  catalog_changed: boolean;
}

export interface TagGroupTotal {
  group: string;
  before: number;
  after: number;
  delta: number;
}

export interface TagGroupMove {
  path: string;
  type: string;
  from_group: string;
  to_group: string;
  before_monthly: number;
  after_monthly: number;
}

export interface TagGroupResourceDelta {
  path: string;
  type: string;
  group: string;
  before?: number;
  after?: number;
  delta: number;
  cause?: string;
}

// groups/moved/added/removed/changed are `| null` for the same reason as
// HistoryCompareResultData's fields above, and the same "fixed CLI-side,
// kept nullable here for older-binary version skew" status — pkg/history/
// compare_by_tag.go's CompareByTag used to build them the same
// nil-until-appended way; confirmed live before the fix, comparing two
// real snapshots with `--group-by-tag team` came back with "changed":
// null (no resource both kept the same tag group AND had its own cost
// move independently).
export interface TagGroupCompareResultData {
  tag_key: string;
  groups: TagGroupTotal[] | null;
  moved: TagGroupMove[] | null;
  added: TagGroupResourceDelta[] | null;
  removed: TagGroupResourceDelta[] | null;
  changed: TagGroupResourceDelta[] | null;
}

// The exact JSON shape `history compare a b --export json:-` prints —
// by_tag is only present (json:"by_tag,omitempty") when --group-by-tag was
// passed, so its absence and "grouped but nothing to report" are
// distinguishable.
export interface HistoryCompareResult extends WithTranslations {
  before: HistorySnapshot;
  after: HistorySnapshot;
  result: HistoryCompareResultData;
  by_tag?: TagGroupCompareResultData;
}

// CommitmentCoverage mirrors pkg/tree/export_json.go's commitmentCoverageJSON:
// present on AnalysisResult under --with-usage (Roots) when the CLI read the
// account's Savings Plan / Reserved Instance inventory. List price and
// effective rate stay as separate figures — never blended into monthly_usd.
export interface CommitmentCoverage {
  steady_state_list_monthly_usd: number;
  steady_state_effective_monthly_usd: number;
  commitment_savings_monthly_usd: number;
  // whole_stack_*: the full tree's list total minus only the real commitment
  // savings (covered EC2/RDS at their effective rate, everything else still
  // at list) — labelled as such, not a full effective bill.
  whole_stack_list_monthly_usd?: number;
  whole_stack_effective_monthly_usd?: number;
  covered?: CoveredResource[];
  savings_plans?: SavingsPlanInfo[];
}

export interface CoveredResource {
  resource: string;
  units_covered: number;
  units_declared: number;
  list_monthly_usd: number;
  effective_monthly_usd: number;
  source: "Reserved Instance" | "Savings Plan";
}

export interface SavingsPlanInfo {
  type: string;
  commitment_monthly_usd: number;
  ec2_instance_family?: string;
  expires?: string;
}

// Reconciliation mirrors pkg/tree/reconcile.go's reconcileJSON: present on
// AnalysisResult under --reconcile (Roots), the backward-looking
// estimate-vs-actual delta from Cost Explorer.
export interface Reconciliation {
  window_days: number;
  window_start: string;
  window_end: string;
  from_cache: boolean;
  resource_level_available: boolean;
  resource_level_skipped?: boolean;
  iac_estimate_monthly_usd: number;
  actual_monthly_usd: number;
  delta_monthly_usd: number;
  per_resource?: ReconNode[];
  by_service?: ReconService[];
  billed_not_in_iac?: ReconService[];
  tag_key?: string;
  by_tag?: ReconTag[];
  drift?: ReconDrift;
}

// ReconDrift mirrors pkg/tree/reconcile.go's driftJSON — the estimate-vs-
// actual delta decomposed into where it comes from, biggest first. The
// per-service deltas sum to total_drift_monthly_usd (no guessed
// percentages); each is classified only by the arithmetic relationship.
export interface ReconDrift {
  total_drift_monthly_usd: number;
  drift_pct_of_estimate: number;
  direction: "over" | "under" | "on_track";
  by_service?: ReconServiceDrift[];
  on_track_service_count: number;
  on_track_net_monthly_usd: number;
  top_resources?: ReconNode[];
}

export type ReconDriftClass =
  | "unmodeled-service"
  | "under-estimate"
  | "over-estimate"
  | "on-track";

export interface ReconServiceDrift extends ReconService {
  abs_delta_monthly_usd: number;
  class: ReconDriftClass;
  // signed contribution to the net drift; absent when net drift is below
  // the noise floor (the ratio would be meaningless there).
  share_of_drift_pct?: number;
}

// MeasuredDataTransfer mirrors pkg/tree/measured_datatransfer.go's
// measuredDataTransferJSON: present on AnalysisResult under --flow-logs (Roots),
// the measured data transfer recovered from VPC Flow Logs — the dimensions
// CloudWatch metrics can't isolate. Each bucket total is already folded into
// monthly_usd (the "cross_az_data_transfer" / "igw_internet_egress"
// resources) and the ±1σ range; this payload is the transparency behind it.
export interface MeasuredDataTransfer {
  window_days: number;
  flow_logs_read?: string[];
  caveats?: string[];
  cross_az?: DTBucket;
  igw_egress?: DTBucket;
  inter_region?: DTBucket;
}

export interface DTBucket {
  total_gb: number;
  total_monthly_usd: number;
  monthly_stddev_usd?: number;
  per_resource?: DTNode[];
  by_destination?: DTDestNode[];
  unattributed_gb?: number;
  unattributed_monthly_usd?: number;
}

export interface DTNode {
  resource: string;
  resource_id?: string;
  gb: number;
  monthly_usd: number;
}

export interface DTDestNode {
  region: string;
  gb: number;
  monthly_usd: number;
}

export interface ReconTag {
  value: string;
  in_iac: boolean;
  estimate_monthly_usd: number;
  actual_monthly_usd: number;
  delta_monthly_usd: number;
}

export interface ReconNode {
  resource: string;
  resource_id: string;
  service?: string;
  estimate_monthly_usd: number;
  actual_monthly_usd: number;
  delta_monthly_usd: number;
}

export interface ReconService {
  service: string;
  in_iac: boolean;
  estimate_monthly_usd: number;
  actual_monthly_usd: number;
  delta_monthly_usd: number;
}

// ---- Organization report (`cloudcosttree org report --export json:-`) ----
// Hand-mirrored from the official edition's org report JSON (schema_version
// 2: v1 plus the optional trend and drift). Money is USD/month. A failed stack has status "error", an error
// message and NO monthly figure (it is never counted as $0); totals only sum
// the stacks that produced numbers.

export interface OrgReportTotals {
  monthly: number;
  potential_savings: number;
  stacks: number;
  stacks_ok: number;
  stacks_failed: number;
  stacks_stale: number;
  stacks_credential_free: number;
  stacks_assumed_volume: number;
  // Absent when 0, and from older CLI builds.
  stacks_stand_in_data?: number;
  stacks_sam_not_priced?: number;
  stacks_loops_not_priced?: number;
  stacks_with_notes?: number;
  unpriced_resources: number;
  unpriced_unknown_stacks: number;
  lower_bound: boolean;
  over_budget_teams: number;
  over_budget_stacks: number;
  savings_detail_missing: number;
}

export type OrgBudgetStatus = "" | "under" | "over" | "incomplete";

export interface OrgReportGroup {
  key: string;
  monthly: number;
  potential_savings: number;
  stacks: number;
  stacks_failed: number;
  lower_bound: boolean;
  budget?: number;
  budget_status?: OrgBudgetStatus;
  budget_pct?: number;
}

export interface OrgReportStack {
  name: string;
  team: string;
  account: string;
  env: string;
  source: "live" | "snapshot";
  source_path?: string;
  saved_at?: string;
  age_days?: number;
  stale?: boolean;
  credential_free?: boolean;
  assumed_volume?: boolean;
  /** The note naming the data lookups answered with stand-in values. */
  stand_in_data?: string;
  /** The note naming the template's SAM resources, left out of the total. */
  sam_not_priced?: string;
  /** The same for the template's Fn::ForEach loops. */
  loops_not_priced?: string;
  /** What in the stack's usage and params files changed nothing. */
  notes?: string[];
  status: "ok" | "error";
  error?: string;
  error_summary?: string;
  monthly?: number;
  resource_count?: number;
  unpriced_count?: number;
  potential_savings?: number;
  recommendation_count?: number;
  savings_detail: boolean;
  budget?: number;
  budget_status?: OrgBudgetStatus;
  budget_pct?: number;
  region?: string;
  catalog_last_updated?: string;
}

export interface OrgReportSaving {
  stack: string;
  team: string;
  resource: string;
  message: string;
  monthly_savings: number;
  severity?: string;
  /** How many resources monthly_savings is the sum of, when more than one. */
  resource_count?: number;
}

export interface OrgReport extends WithTranslations {
  schema_version: number;
  name: string;
  generated_at: string;
  cli_version?: string;
  org_file: string;
  totals: OrgReportTotals;
  by_team: OrgReportGroup[];
  by_account: OrgReportGroup[];
  by_env: OrgReportGroup[];
  by_tag?: { key: string; groups: { value: string; monthly: number; resources: number; stacks: number }[] };
  stacks: OrgReportStack[];
  top_savings: OrgReportSaving[];
  unassigned_snapshots?: string[];
  catalog_dates?: string[];
  notes?: string[];
  // Set when the report was built with --store / --reconcile.
  trend?: OrgTrend;
  drift?: OrgDrift;
}

// A change between two reports. delta_pct is absent when previous was 0;
// incomplete when either side left costs out.
export interface OrgChange {
  from: string;
  from_month: string;
  previous: number;
  current: number;
  delta: number;
  delta_pct?: number;
  incomplete?: boolean;
}

export interface OrgTrendMonth {
  month: string; // "2026-12"
  report_at: string;
  monthly: number;
  lower_bound: boolean;
  stacks_failed: number;
  change?: OrgChange;
}

export interface OrgTeamChange {
  team: string;
  current?: number;
  previous?: number;
  delta?: number;
  delta_pct?: number;
  incomplete?: boolean;
  removed?: boolean;
  new?: boolean;
}

export interface OrgTrend {
  store: string;
  reports_read: number;
  skipped?: string[];
  months: OrgTrendMonth[]; // oldest first; the last is this report's month
  since_last?: OrgChange;
  since_prev_month?: OrgChange;
  teams: OrgTeamChange[];
}

export type OrgDriftStatus =
  | "on-track"
  | "under-estimate"
  | "over-estimate"
  | "no-estimate"
  | "no-tagged-spend"
  | "not-visible"
  | "unmodeled";

export interface OrgDriftRow {
  key: string;
  tag_value?: string;
  estimate?: number;
  incomplete?: boolean;
  billed?: number;
  delta?: number; // billed - estimate
  delta_pct?: number;
  status: OrgDriftStatus | string;
}

export interface OrgDrift {
  start: string;
  end: string; // exclusive
  days: number;
  tag_key?: string;
  cost_explorer_requests: number;
  aws_estimated_days?: boolean;
  teams?: OrgDriftRow[];
  other_tag_values?: OrgDriftRow[];
  untagged_billed?: number;
  tag_not_on_bill?: boolean;
  accounts: OrgDriftRow[];
  only_account?: string;
  not_account_ids?: string[];
}

// What a Free plan gets on stdout instead of a report (exit status 3).
export interface OrgReportRootsRequired extends WithTranslations {
  error: "roots_required";
  message: string;
}
